package gemini

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

func testClient(t *testing.T, h http.HandlerFunc, timeout time.Duration) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	old := retryWaits
	retryWaits = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { retryWaits = old })
	return &Client{opts: Options{Project: "p", Location: "global", Model: "m"}, tokens: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "t"}),
		http: &http.Client{Timeout: timeout}, endpoint: srv.URL}
}

const okBody = `{"candidates":[{"content":{"parts":[{"text":"hello"}]}}]}`

// 待てば直る失敗（429・5xx・タイムアウト・通信エラー）は「混雑」、待っても直らない失敗（そのほかの 4xx）は「設定の誤り」。
func TestCall_ClassifiesFailures(t *testing.T) {
	for _, status := range []int{429, 500, 502, 503, 504, 408} {
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(status) }, time.Second)
		_, err := c.call(context.Background(), "m", map[string]any{})
		if !errors.Is(err, domain.ErrAIBusy) || errors.Is(err, domain.ErrAIConfig) {
			t.Errorf("status %d: err = %v, want busy", status, err)
		}
		if calls.Load() != 3 { // 最初の1回 + やり直し2回
			t.Errorf("status %d: calls = %d, want 3", status, calls.Load())
		}
	}
	for _, status := range []int{400, 401, 403, 404} {
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(status) }, time.Second)
		_, err := c.call(context.Background(), "m", map[string]any{})
		if !errors.Is(err, domain.ErrAIConfig) || errors.Is(err, domain.ErrAIBusy) {
			t.Errorf("status %d: err = %v, want config error", status, err)
		}
		if calls.Load() != 1 {
			t.Errorf("status %d: a config error must not be retried: %d calls", status, calls.Load())
		}
	}
}

func TestCall_TimeoutAndNetworkErrorAreBusy(t *testing.T) {
	slow := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}, 20*time.Millisecond)
	if _, err := slow.call(context.Background(), "m", map[string]any{}); !errors.Is(err, domain.ErrAIBusy) {
		t.Errorf("timeout: err = %v, want busy", err)
	}
	// つながらない（通信エラー）
	down := testClient(t, func(http.ResponseWriter, *http.Request) {}, time.Second)
	down.endpoint = "http://127.0.0.1:1"
	if _, err := down.call(context.Background(), "m", map[string]any{}); !errors.Is(err, domain.ErrAIBusy) {
		t.Errorf("network error: err = %v, want busy", err)
	}
	// 呼び出し側の制限時間（job の制限時間）が切れたときも、混雑として扱う
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	hang := testClient(t, func(http.ResponseWriter, *http.Request) { time.Sleep(100 * time.Millisecond) }, time.Second)
	if _, err := hang.call(ctx, "m", map[string]any{}); !errors.Is(err, domain.ErrAIBusy) {
		t.Errorf("caller deadline: err = %v, want busy", err)
	}
}

func TestCall_RecoversAfterTransientFailure(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(okBody))
	}, time.Second)
	got, err := c.call(context.Background(), "m", map[string]any{})
	if err != nil || got != "hello" {
		t.Errorf("got %q %v", got, err)
	}
}
