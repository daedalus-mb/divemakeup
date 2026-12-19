package speech

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
)

// ErrLoopbackProxyDisabled indicates local loopback TCP proxying is disabled on sandboxed store channels (e.g. MAS without network.server).
var ErrLoopbackProxyDisabled = errors.New("secret-path proxy: disabled in store sandbox build")

// SecretPathProxy wraps a local loopback inference daemon (whisper-server / Kokoro / Piper / L2 sidecar)
// behind an ephemeral 127.0.0.1:0 reverse proxy guarded by a 16-byte in-memory random hex secret path
// and strict browser Origin rejection, preventing cross-site localhost CSRF probing (opensky/Pi P1-4).
// The secret path is NEVER written to config.json or logs.
type SecretPathProxy struct {
	server    *http.Server
	listener  net.Listener
	secretSeg string
	baseURL   string
	upstream  *url.URL
	transport *http.Transport
}

// StartSecretPathProxy launches a hardened loopback reverse proxy forwarding to upstreamLoopbackURL.
func StartSecretPathProxy(upstreamLoopbackURL string) (*SecretPathProxy, error) {
	if buildflags.DisableLocalLoopbackProxy {
		return nil, ErrLoopbackProxyDisabled
	}
	norm, err := config.VerifyCustomHTTPEndpoint(upstreamLoopbackURL)
	if err != nil {
		return nil, fmt.Errorf("secret-path proxy: %w", err)
	}
	if !config.IsLoopbackEndpoint(norm) {
		return nil, errors.New("secret-path proxy: upstream must be a loopback address (127.0.0.1/localhost/::1)")
	}
	target, err := url.Parse(norm)
	if err != nil {
		return nil, err
	}

	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("secret-path proxy: entropy error: %w", err)
	}
	secretSeg := "/dive-" + hex.EncodeToString(raw[:])

	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	rp := &httputil.ReverseProxy{
		Transport: tr,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			stripped := strings.TrimPrefix(pr.In.URL.Path, secretSeg)
			if stripped == "" {
				stripped = "/"
			}
			basePath := strings.TrimRight(target.Path, "/")
			pr.Out.URL.Path = basePath + stripped
			pr.Out.URL.RawPath = ""
			pr.Out.Host = target.Host
		},
	}

	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reject browser-originated CSRF requests immediately.
		if strings.TrimSpace(r.Header.Get("Origin")) != "" || strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")) != "" {
			http.Error(w, "forbidden cross-origin request", http.StatusForbidden)
			return
		}
		path := r.URL.Path
		if len(path) < len(secretSeg) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		prefix := path[:len(secretSeg)]
		if subtle.ConstantTimeCompare([]byte(prefix), []byte(secretSeg)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if len(path) > len(secretSeg) && path[len(secretSeg)] != '/' {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		rp.ServeHTTP(w, r)
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tr.CloseIdleConnections()
		return nil, err
	}
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	p := &SecretPathProxy{
		server:    srv,
		listener:  ln,
		secretSeg: secretSeg,
		baseURL:   "http://" + ln.Addr().String() + secretSeg,
		upstream:  target,
		transport: tr,
	}
	go func() { _ = srv.Serve(ln) }()
	return p, nil
}

// BaseURL returns the ephemeral secret-prefixed loopback base URL (treat as an in-memory secret; never log).
func (p *SecretPathProxy) BaseURL() string {
	if p == nil {
		return ""
	}
	return p.baseURL
}

// Addr returns the non-secret host:port listen address safe for diagnostics.
func (p *SecretPathProxy) Addr() string {
	if p == nil || p.listener == nil {
		return ""
	}
	return p.listener.Addr().String()
}

// Close stops the proxy server immediately and closes idle upstream connections.
func (p *SecretPathProxy) Close(ctx context.Context) error {
	if p == nil {
		return nil
	}
	if p.transport != nil {
		p.transport.CloseIdleConnections()
	}
	if p.server != nil {
		p.server.SetKeepAlivesEnabled(false)
		return p.server.Close()
	}
	return nil
}
