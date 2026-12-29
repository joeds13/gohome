package internal

import (
	"context"
	"mime"
	"net"
	"net/http"
)

// Viewer is what Tailscale tells us about whoever is viewing the page.
// It is the zero value for requests that did not come from a tailnet user.
type Viewer struct {
	Login      string // e.g. "alice@example.com"
	Name       string
	PictureURL string
	Device     string // only known for tsnet connections
	OS         string // only known for tsnet connections
	Address    string // tailnet IP
}

// resolveViewer returns the Tailscale identity of the user viewing the page, or the
// zero Viewer if it cannot be determined.
//
// Two paths are supported simultaneously:
//  1. Tailscale Serve / k8s ingress: Tailscale terminates TLS and proxies to
//     the local HTTP port, injecting "Tailscale-User-*" headers. This is
//     checked first because it is always present on that path and requires no
//     extra round-trip.
//  2. tsnet listener: the app holds its own Tailscale node and the request
//     arrives over a raw net.Listener. No headers are injected, so we fall
//     back to a WhoIs lookup using the request's remote address.
//
// Header spoofing on path 1 is not a concern because Tailscale Serve strips
// any client-supplied Tailscale-* headers before re-adding them itself, and
// the server should only be reachable via localhost in that setup.
func (s *Server) resolveViewer(ctx context.Context, r *http.Request) Viewer {
	// Path 1: Tailscale Serve injects these headers.
	if login := tailscaleHeader(r, "Tailscale-User-Login"); login != "" {
		return Viewer{
			Login:      login,
			Name:       tailscaleHeader(r, "Tailscale-User-Name"),
			PictureURL: r.Header.Get("Tailscale-User-Profile-Pic"),
			Address:    r.Header.Get("X-Forwarded-For"),
		}
	}

	// Path 2: tsnet — resolve by remote address via the local API.
	if s.tsLocalClient == nil {
		return Viewer{}
	}
	who, err := s.tsLocalClient.WhoIs(ctx, r.RemoteAddr)
	if err != nil || who.UserProfile == nil {
		return Viewer{}
	}
	viewer := Viewer{
		Login:      who.UserProfile.LoginName,
		Name:       who.UserProfile.DisplayName,
		PictureURL: who.UserProfile.ProfilePicURL,
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		viewer.Address = host
	}
	if who.Node != nil {
		viewer.Device = who.Node.ComputedName
		if who.Node.Hostinfo.Valid() {
			viewer.OS = who.Node.Hostinfo.OS()
		}
	}
	return viewer
}

// tailscaleHeader reads a header set by Tailscale Serve, which Q-encodes non-ASCII values.
func tailscaleHeader(r *http.Request, name string) string {
	value := r.Header.Get(name)
	if decoded, err := new(mime.WordDecoder).DecodeHeader(value); err == nil {
		return decoded
	}
	return value
}
