package opds

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"MyRreader/internal/models"
)

func TestCredentialsAllowedFor(t *testing.T) {
	tests := []struct {
		name    string
		catalog string
		target  string
		want    bool
	}{
		{"same host", "https://opds.example.org/opds", "https://opds.example.org/covers/1.jpg", true},
		{"same host case-insensitive", "https://OPDS.example.org/opds", "https://opds.EXAMPLE.org/c.jpg", true},
		{"subdomain of catalog host", "https://example.org/opds", "https://cdn.example.org/c.jpg", true},
		{"parent domain is not trusted", "https://opds.example.org/opds", "https://example.org/c.jpg", false},
		{"www catalog to bare domain", "https://www.example.org/opds", "https://example.org/c.jpg", true},
		{"bare catalog to www", "https://example.org/opds", "https://www.example.org/c.jpg", true},
		{"foreign host", "https://opds.example.org/opds", "https://evil.test/c.jpg", false},
		{"suffix trick without dot", "https://example.org/opds", "https://notexample.org/c.jpg", false},
		{"https to http downgrade", "https://example.org/opds", "http://example.org/c.jpg", false},
		{"http catalog to https same host", "http://example.org/opds", "https://example.org/c.jpg", true},
		{"empty catalog url", "", "https://example.org/c.jpg", false},
		{"garbage catalog url", "::not a url", "https://example.org/c.jpg", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			target, err := url.Parse(tc.target)
			if err != nil {
				t.Fatalf("bad target %q: %v", tc.target, err)
			}
			if got := credentialsAllowedFor(tc.catalog, target); got != tc.want {
				t.Fatalf("credentialsAllowedFor(%q, %q) = %v, want %v", tc.catalog, tc.target, got, tc.want)
			}
		})
	}
	if credentialsAllowedFor("https://example.org", nil) {
		t.Fatal("nil target must not receive credentials")
	}
}

// A hostile feed must not be able to harvest catalog credentials via a third-party cover URL.
func TestFetchCover_DoesNotLeakCredentialsToForeignHost(t *testing.T) {
	var authSeen atomic.Int32
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "" {
			authSeen.Add(1)
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
	}))
	defer srv.Close()

	// httptest binds to 127.0.0.1; "localhost" is a different host name for the credential policy.
	foreignURL := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/c.jpg"
	catalog := models.OPDSCatalog{ID: 7, URL: srv.URL + "/opds", Username: "archivist", Password: "secret"}

	client := NewClient()
	if _, _, err := client.FetchCover(context.Background(), catalog, foreignURL); err != nil {
		t.Fatalf("FetchCover foreign: %v", err)
	}
	if hits.Load() == 0 {
		t.Fatal("foreign cover server was not hit")
	}
	if authSeen.Load() != 0 {
		t.Fatal("catalog credentials were sent to a foreign host")
	}

	// Same host as catalog still receives credentials.
	if _, _, err := client.FetchCover(context.Background(), catalog, srv.URL+"/own.jpg"); err != nil {
		t.Fatalf("FetchCover same host: %v", err)
	}
	if authSeen.Load() != 1 {
		t.Fatalf("expected credentials for same-host cover, authSeen=%d", authSeen.Load())
	}
}

func TestClientCheckRedirect_StripsAuthAndRejectsUnsafeScheme(t *testing.T) {
	client := NewClient()
	check := client.httpClient.CheckRedirect
	if check == nil {
		t.Fatal("expected CheckRedirect policy to be configured")
	}

	// HTTPS catalog redirecting to plain HTTP same host must strip Authorization.
	downgradeURL, _ := url.Parse("http://example.org/book.fb2")
	req := &http.Request{URL: downgradeURL, Header: make(http.Header)}
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	req = req.WithContext(context.WithValue(context.Background(), catalogURLContextKey{}, "https://example.org/opds"))
	if err := check(req, []*http.Request{{URL: downgradeURL}}); err != nil {
		t.Fatalf("unexpected error on downgrade redirect: %v", err)
	}
	if req.Header.Get("Authorization") != "" {
		t.Fatal("expected Authorization header stripped on https->http downgrade redirect")
	}

	// Redirect to non-http(s) scheme must be rejected.
	fileURL, _ := url.Parse("file:///etc/passwd")
	if err := check(&http.Request{URL: fileURL, Header: make(http.Header)}, []*http.Request{{}}); err == nil {
		t.Fatal("expected file:// redirect to be rejected")
	}

	// Redirect loop >= 10 hops must be rejected.
	httpURL, _ := url.Parse("https://example.org/loop")
	if err := check(&http.Request{URL: httpURL, Header: make(http.Header)}, make([]*http.Request, 10)); err == nil {
		t.Fatal("expected >=10 redirects to be rejected")
	}
}
