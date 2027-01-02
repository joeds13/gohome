# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
mise run dev          # Run with made-up ingresses and live reload (watchexec). No cluster, tailnet or secrets
mise run dev:live     # The same with the real cluster, joining the tailnet as gohome-dev
mise run go-run       # Run locally without reload
mise run build        # Build binary to bin/gohome
mise run test         # go test -v -race ./...
mise run fmt          # go fmt ./...
mise run vet          # go vet ./...
mise run check        # Lint and test (what CI runs)
mise run bump         # Check, then cut a CalVer release via annover (pushes tag → triggers CI)
prek run -a           # Run all pre-commit hooks across all files
```

Single test: `go test -v -run TestName ./internal/...`

Tests in `internal/` use a real clientset against a fake Kubernetes API (`newTestClientset`) and fake tailscaled through `local.Client.Transport`. Nothing tests joining a tailnet.

## Architecture

GoHome is a Kubernetes homepage dashboard with a dual-server architecture: a local HTTP server (PORT, default 8080) and a Tailscale tsnet HTTPS server (TSNET_ADDR, default :443) share the same handler and metrics.

### Request flow

```
Browser/Tailscale → tsnet (:443) or local (:8080)
                  → resolveViewer (Tailscale identity via WhoIs or header)
                  → Prometheus middleware
                  → getData() → k8s.go (ingresses + configmap) + config.go (bookmarks)
                  → templates/index.html
```

### Key files

- `cmd/main.go` — entry point; reads env vars, starts both servers, initialises tsnet
- `internal/server.go` — HTTP handler, routing, cluster status, template rendering
- `internal/viewer.go` — who is viewing, from Tailscale (shown in the footer)
- `internal/k8s.go` — Kubernetes client; ingress discovery and classification
- `internal/config.go` — ConfigMap-based bookmark parsing
- `templates/index.html` — single Go template; apps/projects/services/bookmarks sections
- `static/style.css` — dark monospaced theme (JetBrains Mono, cyan/purple accents)

### Kubernetes integration

Reads ingresses across all namespaces and classifies them:
- `gohome.stringer.sh/app: "true"` → Apps section
- `gohome.stringer.sh/project: "true"` → Projects section (wins over `app`)
- `gohome.stringer.sh/hide: "true"` → Hidden
- `gohome.stringer.sh/name: "..."` → Override display name
- `ingressClassName: tailscale` → hostname read from LoadBalancer status, tsnet/Funnel badge shown

Falls back to in-cluster config, then kubeconfig, then **demo mode** (hardcoded ingresses) if neither is available.

### Tailscale/tsnet

The tsnet server creates a persistent Tailscale node. `TS_STATE_DIR` must be a persistent volume in Kubernetes — without it each restart generates a new node with a numeric suffix. The k8s manifests mount a PVC at this path.

Viewer identity is resolved two ways: via the `Tailscale-User-*` headers (when behind Tailscale Serve/proxy) or via `LocalClient.WhoIs(remoteAddr)` when connecting directly through tsnet.

### Versioning

CalVer (`YYYY.N`). `mise run bump` runs the checks, then `annover bump`, which creates the tag and GitHub release. The manually started `bump.yml` runs it on GitHub, pushing with a deploy key because the workflow token can't create version tags. The tag push triggers `.github/workflows/release.yml`, which runs `mise run check`, builds the arm64 Docker image, then uses annover deploy to update the GitOps repo (`joeds13/turingpi_talos_cluster`, `gohome/kustomization.yaml`). Version is injected at build time via `-ldflags "-X main.Version=..."`.

Public repo only: `GITOPS_TOKEN` belongs in the `release` environment (version tags only), not in repository secrets. The private sibling repos do not do this, so keep `environment: release` when copying their workflows. See "Protecting releases" in the README.

## Environment variables

| Variable | Default | Purpose |
|---|---|---|
| `PORT` | `8080` | Local HTTP listener |
| `METRICS_PORT` | — | Serve `/metrics` on this port only; unset serves it with the page. `k8s/` sets 9000, as the metrics name visitors |
| `NAMESPACE` | `default` | K8s namespace to watch |
| `CONFIG_MAP_NAME` | `gohome-config` | ConfigMap for bookmarks/title |
| `TSNET_ENABLED` | `true` | `false` serves only `PORT`, without joining a tailnet |
| `TSNET_HOSTNAME` | `gohome` | Tailscale node name |
| `TSNET_ADDR` | `:443` | tsnet listener address |
| `TS_STATE_DIR` | — | Persistent tsnet state directory |
| `TS_AUTHKEY` | — | Tailscale auth key, or OAuth client secret (then `TS_ADVERTISE_TAGS` is required), for headless operation |
| `TS_ADVERTISE_TAGS` | — | Comma-separated Tailscale tags to join with, e.g. `tag:gohome` |
| `PAGE_TITLE` | — | Override page title (highest priority) |

<!-- homelab:start. Copied from docs/app-repo-pointer.md in joeds13/turingpi_talos_cluster: edit it there -->

## Maintainer's guidance

This repo is public: never add details of anyone's own deployment, or a secret.

If you work for the maintainer, read `docs/app-repo-pointer.md` in `joeds13/turingpi_talos_cluster`
and follow the block for private repos. Everyone else can ignore this section.

<!-- homelab:end -->
