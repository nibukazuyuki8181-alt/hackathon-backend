package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const front = "https://front.example"

func TestCORS_AllowedOrigin(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", front)
	NewRouter(Deps{AllowedOrigins: []string{front}}).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != front {
		t.Errorf("Allow-Origin = %q, want %q", got, front)
	}
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestCORS_OtherOrigin(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	NewRouter(Deps{AllowedOrigins: []string{front}}).ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Allow-Origin = %q, want empty", got)
	}
}

func TestCORS_Preflight(t *testing.T) {
	for _, tc := range []struct {
		origin string
		want   int
	}{{front, http.StatusNoContent}, {"https://evil.example", http.StatusForbidden}} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodOptions, "/health", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		NewRouter(Deps{AllowedOrigins: []string{front}}).ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d", tc.origin, rec.Code, tc.want)
		}
	}
}
