# Build stage
# Always run on the native host architecture to avoid QEMU emulation
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

# Injected by buildx for cross-compilation
ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH}

WORKDIR /app

# Install ca-certificates (needed for HTTPS in final image)
RUN apk add --no-cache ca-certificates

# Compile the big dependencies in layers of their own, which are only rebuilt when
# go.mod, go.sum or Go changes. Anything missing from this list still builds, just
# without the cache.
COPY go.mod go.sum ./
RUN go mod download
RUN go build \
    github.com/prometheus/client_golang/prometheus/promhttp \
    k8s.io/client-go/kubernetes \
    k8s.io/client-go/tools/clientcmd \
    tailscale.com/tsnet

COPY . .

# Declared last, since a new version invalidates the layers after it
ARG VERSION=dev
ARG BUILD_TIME=unknown
RUN go build \
    -ldflags="-s -w -X main.Version=${VERSION} -X main.BuildTime=${BUILD_TIME}" \
    -o main ./cmd/main.go

# Final stage
FROM gcr.io/distroless/static:nonroot

# Build arguments for metadata
ARG VERSION=dev
ARG BUILD_TIME=unknown

# Add metadata labels
LABEL org.opencontainers.image.title="GoHome" \
    org.opencontainers.image.description="Kubernetes personal homepage for home clusters" \
    org.opencontainers.image.version="${VERSION}" \
    org.opencontainers.image.created="${BUILD_TIME}" \
    org.opencontainers.image.source="https://github.com/joeds13/gohome" \
    org.opencontainers.image.licenses="MIT" \
    org.opencontainers.image.authors="GoHome Contributors" \
    org.opencontainers.image.documentation="https://github.com/joeds13/gohome/blob/main/README.md"

WORKDIR /app

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /app/main .
COPY --from=builder /app/templates ./templates
COPY --from=builder /app/static ./static

EXPOSE 8080

CMD ["./main"]
