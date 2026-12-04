package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type countRunner struct{ runs int }

func (c *countRunner) RunFor(context.Context, time.Duration) (int, error) { c.runs++; return 0, nil }

// /internal/* は、検証の設定が抜けていたら閉じる（ローカル開発だけ、検証なしで通す）。
func TestInternalEndpoints_FailClosed(t *testing.T) {
	seeded := 0
	cases := []struct {
		name string
		cfg  TickConfig
		want int
	}{
		{"設定なし・ローカルでもない → 断る", TickConfig{}, http.StatusUnauthorized},
		{"ローカル開発 → 通す", TickConfig{AllowUnverified: true}, http.StatusOK},
		{"audience があれば、ローカルでもトークンが要る", TickConfig{AllowUnverified: true, Audience: "https://x", ServiceAccount: "s@x"}, http.StatusUnauthorized},
		{"サービスアカウントの設定が抜けていれば、トークンがあっても断る", TickConfig{Audience: "https://x"}, http.StatusUnauthorized},
	}
	for _, c := range cases {
		runner := &countRunner{}
		c.cfg.Runner = runner
		c.cfg.Seed = func(context.Context) (any, error) { seeded++; return map[string]int{}, nil }
		h := NewRouter(Deps{Tick: c.cfg})
		for _, path := range []string{"/internal/tick", "/internal/seed"} {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			req.Header.Set("Authorization", "Bearer not-a-real-token")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Errorf("%s %s: status = %d, want %d", c.name, path, rec.Code, c.want)
			}
		}
		if c.want != http.StatusOK && runner.runs != 0 {
			t.Errorf("%s: jobs must not run", c.name)
		}
	}
	if seeded != 1 {
		t.Errorf("seed ran %d times, want 1 (local only)", seeded)
	}
}
