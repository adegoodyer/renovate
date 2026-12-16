package kube

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

var target = Target{Context: "home", Namespace: "ops", Service: "op"}

func service(ports ...corev1.ServicePort) *corev1.Service { return named("op", ports...) }

func named(name string, ports ...corev1.ServicePort) *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ops"},
		Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "op"}, Ports: ports}}
}

func pod(name string, isReady bool) *corev1.Pod {
	status := corev1.ConditionFalse
	if isReady {
		status = corev1.ConditionTrue
	}
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ops", Labels: map[string]string{"app": "op"}},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Ports: []corev1.ContainerPort{
			{Name: "metrics", ContainerPort: 8080}, {Name: "http", ContainerPort: 8081}}}}},
		Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status}}}}
}

func TestFindPod(t *testing.T) {
	metrics := corev1.ServicePort{Name: "metrics", Port: 8080, TargetPort: intstr.FromString("metrics")}
	http := corev1.ServicePort{Name: "http", Port: 80, TargetPort: intstr.FromString("http")}
	for _, tc := range []struct {
		name    string
		objects []runtime.Object
		pod     string
		port    int32
		err     string
	}{
		{"named port, ready pod", []runtime.Object{service(metrics, http), pod("a", false), pod("b", true)}, "b", 8081, ""},
		{"numbered port", []runtime.Object{service(corev1.ServicePort{Port: 80, TargetPort: intstr.FromInt32(9000)}), pod("a", true)}, "a", 9000, ""},
		{"no target port", []runtime.Object{service(corev1.ServicePort{Port: 80}), pod("a", true)}, "a", 80, ""},
		{"no service", nil, "", 0, "no service op in namespace ops of home - check service in the config"},
		{"not ready", []runtime.Object{service(http), pod("a", false)}, "", 0, "no ready pod"},
		{"unknown port name", []runtime.Object{service(corev1.ServicePort{Port: 80, TargetPort: intstr.FromString("ui")}), pod("a", true)}, "", 0, `no container port "ui"`},
	} {
		p, port, err := findPod(context.Background(), fake.NewClientset(tc.objects...), target)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: got %v, want %q", tc.name, err, tc.err)
			}
			continue
		}
		if err != nil || p.Name != tc.pod || port != tc.port {
			t.Errorf("%s: got %v %d %v", tc.name, p, port, err)
		}
	}
}

func TestFindService(t *testing.T) {
	http := corev1.ServicePort{Name: "http", Port: 8081}
	metrics := corev1.ServicePort{Name: "metrics", Port: 8080}
	noSelector := named("renovate-operator-headless", http)
	noSelector.Spec.Selector = nil
	find := Target{Context: "home", Namespace: "ops"}
	for _, tc := range []struct {
		name    string
		objects []runtime.Object
		want    string
		err     string
	}{
		{"chart's name first", []runtime.Object{named("other", http), named(chartService, http)}, chartService, ""},
		{"release named like the chart", []runtime.Object{named("renovate-operator", metrics, http), named("cache", metrics)}, "renovate-operator", ""},
		{"another release name", []runtime.Object{named("deps-renovate-operator", http), named("web", http)}, "deps-renovate-operator", ""},
		{"selectorless ignored", []runtime.Object{noSelector, named("renovate-operator", http)}, "renovate-operator", ""},
		{"http port alone isn't enough", []runtime.Object{named("autoscaler", http)}, "", "no operator in namespace ops of home"},
		{"chart's name alone isn't enough", []runtime.Object{named("renovate-operator-metrics", metrics)}, "", "no operator"},
		{"other namespace ignored", []runtime.Object{&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: chartService, Namespace: "else"}}}, "", "no operator in namespace ops of home"},
		{"none", []runtime.Object{named("cache", metrics)}, "", "no service there is named like the chart's (renovate-operator)"},
		{"two", []runtime.Object{named("b-renovate-operator", http), named("a-renovate-operator", http)}, "", "could be the operator's (a-renovate-operator, b-renovate-operator)"},
	} {
		svc, err := findService(context.Background(), fake.NewClientset(tc.objects...), find)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: got %v, want %q", tc.name, err, tc.err)
			}
			continue
		}
		if err != nil || svc.Name != tc.want {
			t.Errorf("%s: got %v, %v", tc.name, svc, err)
		}
	}
	// A named service is never swapped for a found one.
	if _, err := findService(context.Background(), fake.NewClientset(named(chartService, http)), target); err == nil {
		t.Error("a missing named service fell back to discovery")
	}
}

func TestRestConfigNeverUsesTheCurrentContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(`apiVersion: v1
kind: Config
current-context: work
clusters:
- {name: work, cluster: {server: "https://work.example"}}
- {name: home, cluster: {server: "https://home.example"}}
contexts:
- {name: work, context: {cluster: work}}
- {name: home, context: {cluster: home}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", path)
	cfg, err := restConfig("home")
	if err != nil || cfg.Host != "https://home.example" {
		t.Errorf("got %+v, %v", cfg, err)
	}
	if names, err := Contexts(); err != nil || !slices.Equal(names, []string{"home", "work"}) {
		t.Errorf("contexts: got %v, %v", names, err)
	}
	for _, name := range []string{"", "typo"} {
		if cfg, err := restConfig(name); err == nil {
			t.Errorf("%q: got %s", name, cfg.Host)
		}
	}
}
