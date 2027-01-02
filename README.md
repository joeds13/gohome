# GoHome - Kubernetes Personal Homepage

A modern, clean personal homepage for your home cluster that displays Kubernetes ingresses and bookmarks with a sleek, monospaced design.

## Features

- 🚀 **Apps Section**: Pin frequently-used ingresses to a prominent row above Services using an annotation
- 🛠️ **Projects Section**: Group the things you are building between Apps and Services
- 🔗 **Automatic Service Discovery**: Lists all Kubernetes ingresses in alphabetical order
- 🏷️ **Flexible Annotations**: Hide ingresses, override display names, or promote them to Apps or Projects
- 📚 **Custom Bookmarks**: Configure additional bookmarks via ConfigMaps
- 🎨 **Modern Design**: Clean, techy aesthetic with monospaced fonts
- ⚡ **Lightweight**: Minimal resource usage, perfect for home clusters
- 🔒 **Secure**: Runs with minimal RBAC permissions and security contexts
- 🔳 **Two Views**: A condensed, names-only grid by default, or full cards with URLs; switch at the top right, remembered per browser
- 📱 **Responsive**: Works great on desktop and mobile devices

## Screenshots

The homepage features:

- A clean header with cluster status indicator
- **Apps section** (green accent) — pinned, frequently-used services shown prominently at the top
- **Projects section** (pink accent) — things you are building, shown between Apps and Services
- **Services section** (cyan/purple accent) — all other visible ingresses listed alphabetically
- Bookmarks section organized by categories
- Real-time timestamp in the footer

## Prerequisites

This project uses [mise](https://mise.jdx.dev/) to install required tools:

```bash
mise install
```

## Quick Start

### 1. Deploy from GitHub (Recommended)

```bash
# Deploy directly using Kustomize from GitHub
kubectl apply -k https://github.com/joeds13/gohome/k8s
```

This will:

- Create the gohome namespace
- Deploy with the pre-built image from ghcr.io
- Set up RBAC, ConfigMap, Service, and Ingress
- Support: linux/arm64

### 2. Clone and Deploy Locally

```bash
# Clone the repository
git clone https://github.com/joeds13/gohome.git
cd gohome

# Deploy using Kustomize
kubectl apply -k k8s/

# Or apply manifests individually
kubectl apply -f k8s/rbac.yaml
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/deployment.yaml
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/ingress.yaml
```

### 3. Build and Deploy Custom Image

```bash
# Clone the repository
git clone https://github.com/joeds13/gohome.git
cd gohome

# Build the Docker image
mise docker-build

# Generate custom manifests with your image
REGISTRY=your-registry.com mise manifests

# Deploy with custom image
kubectl apply -f k8s/deployment-custom.yaml
kubectl apply -f k8s/rbac.yaml
kubectl apply -f k8s/configmap.yaml
kubectl apply -f k8s/service.yaml
kubectl apply -f k8s/ingress.yaml
```

### 4. Verify Deployment

Check that everything is running correctly:

```bash
# Check deployment status
kubectl get all -n gohome

# Watch pod startup
kubectl get pods -n gohome -w

# Check logs
kubectl logs -l app=gohome -n gohome

# Test connectivity (port forward)
kubectl port-forward svc/gohome 8080:80 -n gohome
# Then visit http://localhost:8080
```

### 5. Configure Your Domain

Edit the Kustomize configuration or ingress directly:

**Option A: Using Kustomize (Recommended)**
```bash
# Edit k8s/kustomization.yaml and update the host patch
# Then redeploy
kubectl apply -k k8s/
```

**Option B: Edit ingress directly**
```bash
# Edit the ingress after deployment
kubectl edit ingress gohome -n gohome

# Or edit k8s/ingress.yaml and reapply
kubectl apply -f k8s/ingress.yaml
```

## Container Image

Releases publish `ghcr.io/joeds13/gohome` for **linux/arm64**, which is what the cluster runs. For another architecture, build it yourself with `docker build .`.

### 6. Customize Bookmarks

Edit the ConfigMap to add your own bookmarks:

```bash
kubectl edit configmap gohome-config -n gohome
```

## Configuration

### Environment Variables

- `PORT`: Server port (default: 8080)
- `METRICS_PORT`: Serve `/metrics` on this port instead of alongside the page (default: unset; `k8s/` sets 9000)
- `NAMESPACE`: Kubernetes namespace to watch (default: default)
- `CONFIG_MAP_NAME`: ConfigMap name for bookmarks (default: gohome-config)
- `TS_AUTHKEY`: Tailscale auth key, or an OAuth client secret (does not expire, but needs `TS_ADVERTISE_TAGS`)
- `TS_ADVERTISE_TAGS`: Comma-separated Tailscale tags to join with, e.g. `tag:gohome`

### Ingress Annotations

GoHome supports four annotations on `Ingress` resources:

| Annotation | Value | Effect |
|---|---|---|
| `gohome.stringer.sh/app` | `"true"` | Promotes the ingress to the **Apps** section (shown above Services) |
| `gohome.stringer.sh/project` | `"true"` | Lists the ingress in the **Projects** section (between Apps and Services); takes precedence over `app` |
| `gohome.stringer.sh/hide` | `"true"` | Hides the ingress from the homepage entirely |
| `gohome.stringer.sh/name` | any string | Overrides the display name shown on the card |

#### Promoting an ingress to the Apps section

Add `gohome.stringer.sh/app: "true"` to any ingress you click frequently (e.g. FreshRSS, Home Assistant). It will appear in the green-accented **Apps** row at the top of the page and will **not** be duplicated in the Services section below.

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: freshrss
  annotations:
    gohome.stringer.sh/app: "true"  # Promotes to the Apps section
spec:
  tls:
    - hosts:
        - rss.example.com
      secretName: freshrss-tls
  rules:
    - host: rss.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: freshrss
                port:
                  number: 80
```

#### Listing an ingress under Projects

Add `gohome.stringer.sh/project: "true"` to the ingress of anything you are building. It will appear in the pink-accented **Projects** section between Apps and Services, and nowhere else:

```yaml
metadata:
  annotations:
    gohome.stringer.sh/project: "true"  # Listed under Projects
```

#### Hiding an ingress

Add `gohome.stringer.sh/hide: "true"` to any ingress you want to hide from the homepage entirely:

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: private-service
  annotations:
    gohome.stringer.sh/hide: "true"  # Hidden from the homepage
spec:
  # ... rest of ingress spec
```

#### Overriding the display name

By default GoHome uses the ingress `name` (stripping a trailing `-ingress` suffix and replacing hyphens with spaces). Override it with:

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: my-app-ingress
  annotations:
    gohome.stringer.sh/name: "My App"  # Displayed as "My App" instead of "my app"
spec:
  # ... rest of ingress spec
```

#### Combining annotations

Annotations can be combined freely. For example, promote an ingress to Apps *and* give it a friendly display name:

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: freshrss-ingress
  annotations:
    gohome.stringer.sh/app: "true"
    gohome.stringer.sh/name: "FreshRSS"
spec:
  # ... rest of ingress spec
```

### Bookmark Configuration

Bookmarks are configured in the ConfigMap with the format:

```yaml
data:
  bookmark-<name>: "url|category"
```

Example:
```yaml
data:
  title: "Go Home"
  bookmark-grafana: "https://grafana.example.com|Infrastructure"
  bookmark-nextcloud: "https://cloud.example.com|Applications"
```

## Metrics

GoHome exposes Prometheus metrics at `/metrics`. They include the email address of each visitor, so `k8s/` serves them on a separate port (`METRICS_PORT`) that the Ingress does not forward. The following application-specific metrics are available:

| Metric | Type | Description |
|---|---|---|
| `gohome_apps_displayed` | Gauge | Number of Apps currently shown in the Apps section |
| `gohome_projects_displayed` | Gauge | Number of Projects currently shown in the Projects section |
| `gohome_services_displayed` | Gauge | Number of ingresses currently shown in the Services section |
| `gohome_unique_visitors` | Gauge (labelled `email`) | Unique Tailscale users who have loaded the homepage |
| `gohome_http_requests_total` | Counter | Total HTTP requests by `code` and `method` |
| `gohome_http_requests_in_flight` | Gauge | Current number of in-flight HTTP requests |
| `gohome_http_request_duration_seconds` | Histogram | Request duration by `code` and `method` |

A pre-built Grafana dashboard is included in `k8s/monitoring/grafana-dashboard.yaml`.

## Architecture

```
┌─────────────────┐    ┌─────────────────────────────────────────┐    ┌─────────────────┐
│   Web Browser   │────│         Kubernetes Ingresses            │────│   ConfigMap     │
│                 │    │  app=true → Apps  |  rest → Services    │    │   (Bookmarks)   │
└─────────────────┘    └─────────────────────────────────────────┘    └─────────────────┘
        │                                  │
        │                                  │
        ▼                                  ▼
┌─────────────────────────────────────────────────────────────────┐
│                        GoHome App                               │
│                                                                 │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────────────────┐ │
│  │ K8s Client  │  │   Server    │  │   Template Engine       │ │
│  │  (k8s.go)   │  │ (server.go) │  │    (index.html)         │ │
│  └─────────────┘  └─────────────┘  └─────────────────────────┘ │
└─────────────────────────────────────────────────────────────────┘
```

## Development

### Local Development

For local development outside of Kubernetes:

```bash
# Set up development environment
mise setup

# Install dependencies
mise deps

# Run with made-up ingresses, restarting as files change.
# Needs no Kubernetes, Tailscale or secrets
mise run dev

# The same with your cluster, as a node on your tailnet (needs a kubeconfig and TS_AUTHKEY)
export KUBECONFIG=/path/to/your/kubeconfig
mise run dev:live

# Or use Docker Compose for containerized development
mise dev-up

# Run Docker Compose in demo mode
mise dev-demo
```

### Building

```bash
# Build for current platform (with version info)
mise build

# Build Docker image
mise docker-build

# Cross-compile for different platforms
GOOS=linux GOARCH=amd64 mise build
GOOS=linux GOARCH=arm64 mise build
GOOS=darwin GOARCH=arm64 mise build

# Show version information
mise version
```

### Checks

```bash
mise run check
```

CI runs this and builds the image on every push to `main` and every pull request.

## Security

### RBAC Permissions

GoHome requires minimal permissions:
- `get`, `list`, `watch` on `networking.k8s.io/ingresses`
- `get` on its own ConfigMap, `gohome-config`. If you change `CONFIG_MAP_NAME`, change the Role in `k8s/rbac.yaml` too

### Security Features

- Runs as non-root user (UID 1001)
- Read-only root filesystem
- `RuntimeDefault` seccomp profile
- Drops all Linux capabilities
- Security contexts applied at pod and container level
- Minimal resource requests and limits

## Troubleshooting

### Common Issues

**App shows "Failed to load ingresses"**
- Check RBAC permissions: `kubectl auth can-i list ingresses --as=system:serviceaccount:default:gohome`
- Verify the service account exists: `kubectl get serviceaccount gohome`

**Bookmarks not appearing**
- Check ConfigMap exists: `kubectl get configmap gohome-config`
- Verify ConfigMap format matches the expected pattern
- Edit configuration: `mise config-edit`

**Page won't load**
- Check pod logs: `mise logs`
- Verify service is running: `mise status`
- Check ingress configuration: `kubectl describe ingress gohome`

### Debug Mode

Enable debug logging by setting environment variable:
```yaml
env:
- name: LOG_LEVEL
  value: "debug"
```

### Quick Debugging Commands

```bash
mise status           # Show deployment status
mise logs             # View application logs
mise port-forward     # Access app locally via port forward
mise test-demo        # Test demo mode setup locally
kubectl describe pod -l app=gohome -n gohome  # Describe pods
kubectl exec -it deployment/gohome -n gohome -- /bin/sh  # Shell access
```

## Customization

### Styling

The application uses CSS custom properties for easy theming. Main color variables:

```css
:root {
    --bg-primary: #0a0a0b;      /* Main background */
    --bg-secondary: #1a1a1e;    /* Card backgrounds */
    --text-primary: #e8e8ea;    /* Primary text */
    --accent-primary: #00d4ff;   /* Links and accents */
    --accent-secondary: #7c3aed; /* Secondary accent */
}
```

### Adding New Features

The codebase is organized for easy extension:
- `internal/k8s.go` - Kubernetes API interactions
- `internal/config.go` - Configuration and bookmark management
- `internal/server.go` - HTTP server and routing
- `templates/index.html` - HTML template
- `static/style.css` - Styling

## Contributing

1. Fork the repository
2. Create a feature branch: `git checkout -b feature/amazing-feature`
3. Make your changes
4. Run quality checks: `mise run check`
5. Test the build: `mise build && mise docker-build`
6. Submit a pull request

## Release

Versions are `<year>.<number>`, from [annover](https://github.com/joeds13/annover).
On an up-to-date `main` with nothing uncommitted:

```sh
mise run bump
```

Or run the [Bump workflow](https://github.com/joeds13/gohome/actions/workflows/bump.yml), which does the same on GitHub.

This runs the checks, points `k8s/kustomization.yaml` at the new version, then commits, tags, pushes and creates a GitHub release. The tag makes CI publish `ghcr.io/joeds13/gohome` with that version, then update the cluster repo, which deploys it. That last step needs a `GITOPS_TOKEN` secret, in the `release` environment, that can write to `turingpi_talos_cluster`. `/version` shows what is running.

### Protecting releases

This repo is public, so it has GitHub settings that its private siblings (blitz, rush and so on) do not need:

- **`release` environment**: holds `GITOPS_TOKEN`, and only jobs running from a `20*.*` tag can use it. Do not also add it as a repository secret, which a workflow on any branch could read.
- **Version tags ruleset**: only repository admins and deploy keys can create, move or delete `20*` tags.
- **`bump` environment**: holds `BUMP_DEPLOY_KEY`, the private half of the only deploy key that can write to this repo, and only jobs running from `main` can use it. The Bump workflow pushes with it.
- **Fork pull requests**: every outside contributor needs approval before CI runs.

Never use the token or the key in a workflow triggered by `pull_request_target`, `workflow_run` or `issue_comment`. The token should be a fine-grained one with Contents read and write on `turingpi_talos_cluster` only.

## License

This project is licensed under the MIT License - see the LICENSE file for details.

## Acknowledgments

- Built with Go and the official Kubernetes client library
- Uses JetBrains Mono font for the monospaced aesthetic
- Inspired by modern dashboard designs and terminal aesthetics

## Repository

- **GitHub**: https://github.com/joeds13/gohome
- **Container Images**: https://ghcr.io/joeds13/gohome
- **Issues**: https://github.com/joeds13/gohome/issues
- **Releases**: https://github.com/joeds13/gohome/releases
