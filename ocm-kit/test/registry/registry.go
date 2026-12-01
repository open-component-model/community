// Package testregistry runs in-process OCI registries for tests.
package testregistry

import (
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/oras-project/oras-go/v3/registry/remote/auth"
	"github.com/oras-project/oras-go/v3/registry/remote/credentials"
)

// builder configures an in-process registry before starting it.
type builder struct {
	t          testing.TB
	tls        bool
	credential credentials.Credential
	middleware []func(http.Handler) http.Handler
}

// New creates a registry builder. Call Start after configuring it.
func New(t testing.TB) *builder {
	t.Helper()
	return &builder{t: t}
}

// WithTLS enables HTTPS. The started server's Client trusts its certificate.
func (b *builder) WithTLS() *builder {
	b.tls = true
	return b
}

// WithAuthentication requires HTTP Basic authentication for registry requests.
func (b *builder) WithAuthentication(username, password string) *builder {
	b.credential = credentials.Credential{Username: username, Password: password}
	return b
}

// WithMiddleware wraps registry requests, for example to inject errors.
// Middleware runs in the order it is added for reads and writes.
func (b *builder) WithMiddleware(middleware func(http.Handler) http.Handler) *builder {
	b.middleware = append(b.middleware, middleware)
	return b
}

// Start starts the in-memory go-containerregistry handler on a local test server
// and registers cleanup with the test.
func (b *builder) Start() *Server {
	b.t.Helper()
	handler := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	if b.credential.Username != "" {
		next := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			username, password, ok := req.BasicAuth()
			if !ok || username != b.credential.Username || password != b.credential.Password {
				w.Header().Set("WWW-Authenticate", `Basic realm="registry"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, req)
		})
	}
	for _, middleware := range slices.Backward(b.middleware) {
		handler = middleware(handler)
	}
	return &Server{Server: b.start(handler), credential: b.credential}
}

func (b *builder) start(handler http.Handler) *httptest.Server {
	b.t.Helper()
	server := httptest.NewUnstartedServer(handler)
	if b.tls {
		server.StartTLS()
	} else {
		server.Start()
	}
	b.t.Cleanup(server.Close)
	return server
}

// Server owns an in-memory registry. Tests populate it through a registry client.
type Server struct {
	*httptest.Server
	credential credentials.Credential
}

// AuthClient returns a fresh OCI auth client using the configured credentials
// and an HTTP client that trusts the registry's test TLS certificate.
func (s *Server) AuthClient() *auth.Client {
	host := strings.TrimPrefix(strings.TrimPrefix(s.URL, "https://"), "http://")
	return &auth.Client{
		Client: s.Client(), Cache: auth.NewCache(),
		CredentialFunc: credentials.StaticCredentialFunc(host, s.credential),
	}
}
