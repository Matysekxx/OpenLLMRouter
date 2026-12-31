package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboard(t *testing.T) {
	h, err := New()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		method, path, contentType string
		status                    int
		text                      string
	}{
		{http.MethodGet, "/dashboard/", "text/html", 200, "Open LLM Router"},
		{http.MethodGet, "/dashboard/assets/alpine-csp.min.js", "text/javascript", 200, "window.Alpine"},
		{http.MethodGet, "/dashboard/assets/app.js", "text/javascript", 200, "/admin/state"},
		{http.MethodGet, "/dashboard/assets/style.css", "text/css", 200, "--accent"},
		{http.MethodHead, "/dashboard/", "text/html", 200, ""},
		{http.MethodGet, "/dashboard/assets/", "text/plain", 404, "404"},
		{http.MethodGet, "/dashboard/assets/../index.html", "text/plain", 404, "404"},
		{http.MethodGet, "/dashboard/private", "text/plain", 404, "404"},
		{http.MethodPost, "/dashboard/", "text/plain", 405, "method not allowed"},
		{http.MethodGet, "/dashboard", "text/html", 308, "/dashboard/"},
	}
	for _, tt := range tests {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			r := httptest.NewRecorder()
			h.ServeHTTP(r, httptest.NewRequest(tt.method, tt.path, nil))
			if r.Code != tt.status {
				t.Errorf("status %d != %d", r.Code, tt.status)
			}
			if !strings.HasPrefix(r.Header().Get("Content-Type"), tt.contentType) {
				t.Errorf("unexpected content type %q", r.Header().Get("Content-Type"))
			}
			if !strings.Contains(r.Body.String(), tt.text) {
				t.Errorf("missing body substring %q", tt.text)
			}
			if r.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
				t.Error("security headers missing")
			}
			for _, prohibited := range []string{"unsafe-inline", "unsafe-eval", "*"} {
				if strings.Contains(r.Header().Get("Content-Security-Policy"), prohibited) {
					t.Errorf("unsafe CSP: %s", prohibited)
				}
			}
			if tt.method == http.MethodHead && r.Body.Len() != 0 {
				t.Error("HEAD wrote a body")
			}
		})
	}
}
