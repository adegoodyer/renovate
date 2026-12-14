# Security policy

## Supported versions
- Only the latest release gets security fixes
- Upgrade with `go install github.com/adegoodyer/renovate@latest` or the [latest release](https://github.com/adegoodyer/renovate/releases/latest)

## Reporting a vulnerability
- Report privately through [GitHub security advisories](https://github.com/adegoodyer/renovate/security/advisories/new)
- Don't open a public issue for a vulnerability
- Include the version (`renovate --version`), the operator's version, your OS and steps to reproduce
- Expect a reply within 7 days

## In scope
- Reaching a cluster other than the one named, such as the kubeconfig's current context
- A command changing something it doesn't say it changes
- The port-forward listening on anything but `127.0.0.1`
- Credentials from the kubeconfig in output or error messages
- Text from pull requests or logs that controls the terminal, such as escape codes

## Out of scope
- Vulnerabilities in the operator or in Renovate - report those to [renovate-operator](https://github.com/mogenius/renovate-operator/security) or [Renovate](https://github.com/renovatebot/renovate/security)
- What someone with permission to port-forward to the operator can do: its API is as open as the operator's own settings make it
- Other users of your machine reaching the operator through the port-forward while a command runs - it has no password, like `kubectl port-forward`
