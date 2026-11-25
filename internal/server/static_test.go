package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticHandlerFallsBackToIndex(t *testing.T) {
	h := staticHandler()
	for _, path := range []string{"/", "/routes", "/admin/routes", "/some/deep/path"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "<gp-routes>") && !strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("GET %s: body is not an HTML page: %q", path, rec.Body.String())
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("GET %s: content type = %q, want text/html", path, rec.Header().Get("Content-Type"))
		}
	}
}

func TestStaticHandlerServesRealAssets(t *testing.T) {
	h := staticHandler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /index.html: status = %d, want 200", rec.Code)
	}

	// After make web-build the embedded dist contains hashed assets; verify one
	// is served with the real file contents rather than the SPA fallback.
	entry, err := distFS.ReadFile("dist/index.html")
	if err != nil {
		t.Skip("no built index.html embedded; run make web-build to exercise assets")
	}
	if !strings.Contains(string(entry), "assets/") {
		t.Skip("embedded index.html has no assets; run make web-build")
	}
	assetPath := "/" + strings.Split(strings.Split(string(entry), "src=\"/")[1], "\"")[0]
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, assetPath, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", assetPath, rec.Code)
	}
	if strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("GET %s: got HTML fallback instead of asset", assetPath)
	}
	if rec.Body.Len() == 0 {
		t.Fatalf("GET %s: empty asset body", assetPath)
	}
}

func TestStaticHandlerDoesNotSwallowAPI(t *testing.T) {
	h := staticHandler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/routes", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/routes: status = %d, want 404 from static handler", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("static handler returned SPA fallback for /api/routes")
	}
}

func TestAdminMuxServesAPIAndSPA(t *testing.T) {
	h := newTestHarness(t)
	mux := http.NewServeMux()
	mux.Handle("/api/", h.server.RoutesHandler())
	mux.Handle("/", staticHandler())

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("API health: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/routes", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("SPA fallback: status = %d, content type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/unknown", nil))
	if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "<html") {
		t.Fatal("unknown /api path was swallowed by SPA fallback")
	}
}

func TestAdminMuxHandlesExactAPIPath(t *testing.T) {
	h := newTestHarness(t)
	rec := httptest.NewRecorder()
	h.server.AdminHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api", nil))
	if rec.Code != http.StatusOK && rec.Code != http.StatusMovedPermanently && rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("GET /api: status = %d, want API redirect or JSON", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "<html") {
		t.Fatalf("GET /api: got SPA fallback instead of API handling: %q", rec.Body.String())
	}
}
