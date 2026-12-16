// Package kube reaches the operator through a port-forward, with the user's
// kubeconfig and an explicitly named context.
package kube

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
)

// Target names the operator's service.
type Target struct {
	Context, Namespace, Service string
}

// Tunnel is an open port-forward. URL is its local end.
type Tunnel struct {
	URL  string
	stop context.CancelFunc
	done chan struct{}
	errs *safeBuffer
}

// Close ends the port-forward and waits for it.
func (t *Tunnel) Close() {
	t.stop()
	<-t.done
}

// Problem is what the port-forward itself reported, if anything: a failed
// request through it only sees the connection drop.
func (t *Tunnel) Problem() string { return strings.TrimSpace(t.errs.String()) }

// Open forwards a free local port to a ready pod of the target's service.
func Open(ctx context.Context, t Target) (*Tunnel, error) {
	cfg, err := restConfig(t.Context)
	if err != nil {
		return nil, err
	}
	clients, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	pod, port, err := findPod(ctx, clients, t)
	if err != nil {
		return nil, err
	}
	return forward(ctx, cfg, clients, pod, port)
}

// restConfig loads the named context. The kubeconfig's current context is
// never used: several terminals may share it.
func restConfig(name string) (*rest.Config, error) {
	if name == "" {
		return nil, errors.New("no kube context given")
	}
	loader := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: name})
	raw, err := loader.RawConfig()
	if err != nil {
		return nil, fmt.Errorf("kubeconfig: %w", err)
	}
	if _, ok := raw.Contexts[name]; !ok {
		return nil, fmt.Errorf("no context %q in the kubeconfig", name)
	}
	cfg, err := loader.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("kubeconfig: %w", err)
	}
	return cfg, nil
}

// Contexts lists the kubeconfig's context names, sorted.
func Contexts() ([]string, error) {
	raw, err := clientcmd.NewDefaultClientConfigLoadingRules().Load()
	if err != nil {
		return nil, fmt.Errorf("kubeconfig: %w", err)
	}
	return slices.Sorted(maps.Keys(raw.Contexts)), nil
}

// The chart names its service <release>-renovate-operator, or just the release
// name when that already holds the chart's name: only fullnameOverride makes it
// something else.
const (
	chartName    = "renovate-operator"
	chartService = chartName + "-" + chartName
)

// findService returns the named service or, with no name, the operator's: the
// chart's default name if it is there, else the namespace's one service with
// the chart's name in its own and a port named http. A port named http alone is
// too common to go by.
func findService(ctx context.Context, clients kubernetes.Interface, t Target) (*corev1.Service, error) {
	if t.Service != "" {
		svc, err := clients.CoreV1().Services(t.Namespace).Get(ctx, t.Service, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("no service %s in namespace %s of %s - check service in the config, or leave it out to find the operator's",
				t.Service, t.Namespace, t.Context)
		}
		if err != nil {
			return nil, fmt.Errorf("finding the operator in %s: %w", t.Context, err)
		}
		return svc, nil
	}
	list, err := clients.CoreV1().Services(t.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("finding the operator in %s: %w", t.Context, err)
	}
	var found []*corev1.Service
	for i := range list.Items {
		svc := &list.Items[i]
		if svc.Name == chartService {
			return svc, nil
		}
		if strings.Contains(svc.Name, chartName) && len(svc.Spec.Selector) > 0 && slices.ContainsFunc(svc.Spec.Ports, isHTTP) {
			found = append(found, svc)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, fmt.Errorf("no operator in namespace %s of %s: no service there is named like the chart's (%s) with a port named http - use -n, or set them for this context in the config:\n\n  clusters:\n    %s:\n      namespace: <name>\n      service: <name>",
			t.Namespace, t.Context, chartName, t.Context)
	}
	names := make([]string, len(found))
	for i, svc := range found {
		names[i] = svc.Name
	}
	slices.Sort(names)
	return nil, fmt.Errorf("namespace %s of %s has more than one service that could be the operator's (%s) - name it for this context in the config:\n\n  clusters:\n    %s:\n      service: <name>",
		t.Namespace, t.Context, strings.Join(names, ", "), t.Context)
}

func isHTTP(p corev1.ServicePort) bool { return p.Name == "http" }

// findPod resolves the service to a ready pod and the container port behind
// the service's UI port.
func findPod(ctx context.Context, clients kubernetes.Interface, t Target) (*corev1.Pod, int32, error) {
	svc, err := findService(ctx, clients, t)
	if err != nil {
		return nil, 0, err
	}
	if len(svc.Spec.Selector) == 0 || len(svc.Spec.Ports) == 0 {
		return nil, 0, fmt.Errorf("service %s/%s selects no pods or has no ports", svc.Namespace, svc.Name)
	}
	// The chart names the UI's port http; webhook and metrics may sit beside it.
	port := svc.Spec.Ports[0]
	if i := slices.IndexFunc(svc.Spec.Ports, isHTTP); i >= 0 {
		port = svc.Spec.Ports[i]
	}
	pods, err := clients.CoreV1().Pods(t.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String(),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("finding the operator's pod: %w", err)
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if !ready(pod) {
			continue
		}
		if n := containerPort(pod, port); n > 0 {
			return pod, n, nil
		}
		return nil, 0, fmt.Errorf("pod %s has no container port %q", pod.Name, port.TargetPort.String())
	}
	return nil, 0, fmt.Errorf("the operator has no ready pod in namespace %s of %s", t.Namespace, t.Context)
}

func ready(pod *corev1.Pod) bool {
	return pod.DeletionTimestamp == nil && slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
	})
}

func containerPort(pod *corev1.Pod, port corev1.ServicePort) int32 {
	if name := port.TargetPort.StrVal; name != "" {
		for _, c := range pod.Spec.Containers {
			for _, p := range c.Ports {
				if p.Name == name {
					return p.ContainerPort
				}
			}
		}
		return 0
	}
	if n := port.TargetPort.IntVal; n > 0 {
		return n
	}
	return port.Port
}

func forward(ctx context.Context, cfg *rest.Config, clients kubernetes.Interface, pod *corev1.Pod, port int32) (*Tunnel, error) {
	url := clients.CoreV1().RESTClient().Post().Resource("pods").
		Namespace(pod.Namespace).Name(pod.Name).SubResource("portforward").URL()
	// As kubectl does: websockets, then SPDY for an API server or proxy that
	// doesn't take them.
	transport, upgrader, err := spdy.RoundTripperFor(cfg)
	if err != nil {
		return nil, err
	}
	ws, err := portforward.NewSPDYOverWebsocketDialer(url, cfg)
	if err != nil {
		return nil, err
	}
	dialer := portforward.NewFallbackDialer(ws,
		spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, url),
		func(err error) bool { return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err) })

	ctx, stop := context.WithCancel(ctx)
	t := &Tunnel{stop: stop, done: make(chan struct{}), errs: &safeBuffer{}}
	readyCh := make(chan struct{})
	fw, err := portforward.NewOnAddressesWithContext(ctx, dialer, []string{"127.0.0.1"},
		[]string{fmt.Sprintf("0:%d", port)}, readyCh, io.Discard, t.errs)
	if err != nil {
		stop()
		return nil, err
	}
	var failed error
	go func() {
		defer close(t.done)
		failed = fw.ForwardPorts()
	}()
	select {
	case <-readyCh:
	case <-t.done:
		stop()
		if failed == nil {
			failed = context.Cause(ctx)
		}
		return nil, fmt.Errorf("port-forward to pod %s: %w", pod.Name, failed)
	case <-ctx.Done():
		stop()
		return nil, fmt.Errorf("port-forward to pod %s: %w", pod.Name, context.Cause(ctx))
	}
	ports, err := fw.GetPorts()
	if err != nil || len(ports) == 0 {
		t.Close()
		return nil, fmt.Errorf("port-forward to pod %s opened no local port: %w", pod.Name, err)
	}
	t.URL = fmt.Sprintf("http://127.0.0.1:%d", ports[0].Local)
	return t, nil
}

// safeBuffer is a bytes.Buffer the forwarder's goroutines can share.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
