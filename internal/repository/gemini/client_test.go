package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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

// 対話型の呼び出し: 返事が遅ければ、1回目を止めずに2回目を並べて出し、先に返ったほうを使う。合計の制限時間で打ち切る。
func TestGenerateInteractive(t *testing.T) {
	// short は、並べて出すまでの時間と、合計の制限時間を短くする
	short := func(t *testing.T, hedgeAfter, total time.Duration) {
		oldHedge, oldTotal := interactiveHedgeAfter, interactiveTotalTimeout
		interactiveHedgeAfter, interactiveTotalTimeout = hedgeAfter, total
		t.Cleanup(func() { interactiveHedgeAfter, interactiveTotalTimeout = oldHedge, oldTotal })
	}
	// hang は、返事をしないサーバー（本文を読み切ってから待つ。読み切らないと、相手が切ったことに気づけない）
	hang := func(r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}
	const ok = `{"candidates":[{"content":{"parts":[{"text":"a\nb"}]}}]}`
	in := domain.ReplyInput{Role: domain.SideBuyer, Stage: domain.ReplyBeforePurchase}

	t.Run("すぐ返れば、1回だけ", func(t *testing.T) {
		short(t, 200*time.Millisecond, time.Second)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); _, _ = w.Write([]byte(ok)) }, 5*time.Second)
		got, err := c.SuggestReplies(context.Background(), in)
		time.Sleep(250 * time.Millisecond) // 返ったあとに、2回目を出していないこと
		if err != nil || len(got) != 2 || calls.Load() != 1 {
			t.Fatalf("got %q %v after %d calls", got, err, calls.Load())
		}
	})
	t.Run("1回目が返らなければ、2回目を並べて出して、その答えを使う", func(t *testing.T) {
		short(t, 50*time.Millisecond, 3*time.Second)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				hang(r)
				return
			}
			_, _ = w.Write([]byte(ok))
		}, 5*time.Second)
		start := time.Now()
		got, err := c.SuggestReplies(context.Background(), in)
		if err != nil || len(got) != 2 || calls.Load() != 2 {
			t.Fatalf("got %q %v after %d calls", got, err, calls.Load())
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("took %s: the second request was not used", d)
		}
	})
	t.Run("遅いだけの1回目は止めない（2回目より先に返れば、その答えを使う）", func(t *testing.T) {
		short(t, 50*time.Millisecond, 3*time.Second)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				_, _ = io.Copy(io.Discard, r.Body)
				time.Sleep(200 * time.Millisecond) // 並べて出す時間より遅いが、返る
				_, _ = w.Write([]byte(ok))
				return
			}
			hang(r)
		}, 5*time.Second)
		start := time.Now()
		got, err := c.SuggestReplies(context.Background(), in)
		if err != nil || len(got) != 2 || calls.Load() != 2 {
			t.Fatalf("got %q %v after %d calls", got, err, calls.Load())
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("took %s: the slow first request was not used", d)
		}
	})
	t.Run("どちらも返らなければ、合計の制限時間で混雑として返す（3回目はない）", func(t *testing.T) {
		short(t, 50*time.Millisecond, 300*time.Millisecond)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			hang(r)
		}, 5*time.Second)
		start := time.Now()
		_, err := c.SuggestReplies(context.Background(), in)
		if !errors.Is(err, domain.ErrAIBusy) || calls.Load() != interactiveAttempts {
			t.Fatalf("err = %v after %d calls", err, calls.Load())
		}
		if d := time.Since(start); d < 250*time.Millisecond || d > time.Second {
			t.Errorf("took %s, want about the total timeout", d)
		}
	})
	t.Run("混雑がすぐ返ったら、待たずにもう1回だけ試す", func(t *testing.T) {
		short(t, time.Second, 3*time.Second)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) <= 3 { // 1回目の呼び出し（その中のやり直し2回を含む）は、すべて混雑
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(ok))
		}, 5*time.Second)
		start := time.Now()
		got, err := c.SuggestReplies(context.Background(), in)
		if err != nil || len(got) != 2 || calls.Load() != 4 {
			t.Fatalf("got %q %v after %d calls", got, err, calls.Load())
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("took %s: must not wait for the hedge timer", d)
		}
	})
	t.Run("2回とも混雑なら、混雑として返す", func(t *testing.T) {
		short(t, time.Second, 3*time.Second)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(http.StatusTooManyRequests) }, 5*time.Second)
		if _, err := c.SuggestReplies(context.Background(), in); !errors.Is(err, domain.ErrAIBusy) || calls.Load() != 6 {
			t.Fatalf("err = %v after %d calls", err, calls.Load())
		}
	})
	t.Run("設定の誤りは、やり直さない", func(t *testing.T) {
		short(t, 50*time.Millisecond, time.Second)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(http.StatusForbidden) }, time.Second)
		if _, err := c.SuggestReplies(context.Background(), in); !errors.Is(err, domain.ErrAIConfig) || calls.Load() != 1 {
			t.Fatalf("err = %v after %d calls", err, calls.Load())
		}
	})
	t.Run("呼び出し側が止めたら、やり直さない", func(t *testing.T) {
		short(t, time.Second, 3*time.Second)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			hang(r)
		}, 5*time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		if _, err := c.SuggestReplies(ctx, in); !errors.Is(err, domain.ErrAIBusy) || calls.Load() != 1 {
			t.Fatalf("err = %v after %d calls", err, calls.Load())
		}
	})
	t.Run("交渉・読み取りなどの呼び出し（generate）は、並べて出さない・打ち切らない", func(t *testing.T) {
		short(t, 20*time.Millisecond, 50*time.Millisecond)
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			time.Sleep(150 * time.Millisecond) // 対話型の合計の制限時間より長い
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{}"}]}}]}`))
		}, 5*time.Second)
		var out map[string]any
		if err := c.generate(context.Background(), "s", []part{textPart("u")}, map[string]any{"type": "object"}, &out); err != nil || calls.Load() != 1 {
			t.Fatalf("err = %v after %d calls", err, calls.Load())
		}
	})
}

// 考える量を minimal に下げるのは、使えると確かめたモデルだけ。もとの Client は変えない。
func TestWithMinimalThinking(t *testing.T) {
	var sent []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			GenerationConfig struct {
				ThinkingConfig struct {
					ThinkingLevel string `json:"thinkingLevel"`
				} `json:"thinkingConfig"`
			} `json:"generationConfig"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		sent = append(sent, body.GenerationConfig.ThinkingConfig.ThinkingLevel)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{}"}]}}]}`))
	}, time.Second)
	c.opts.ThinkingLevel = "low"
	var out map[string]any
	call := func(cl *Client) {
		t.Helper()
		if err := cl.generate(context.Background(), "s", []part{textPart("u")}, map[string]any{"type": "object"}, &out); err != nil {
			t.Fatal(err)
		}
	}
	c.opts.Model = "gemini-3.5-flash"
	call(c.withMinimalThinking())
	call(c) // もとの Client は low のまま
	c.opts.Model = "gemini-9-pro"
	call(c.withMinimalThinking()) // 確かめていないモデルでは下げない
	if len(sent) != 3 || sent[0] != "minimal" || sent[1] != "low" || sent[2] != "low" {
		t.Errorf("thinking levels sent = %v", sent)
	}
}

// 交渉の1手・一致の判定（裏で進む job）は、返事が遅いときだけ、同じ呼び出しをもう1つ並べて出して、先に返ったほうを使う。
// すぐ返れば1回だけ。失敗（混雑）が返ったときは、ここではやり直さない（job があとでやり直す）。
func TestGenerateHedged(t *testing.T) {
	old := backgroundHedgeAfter
	backgroundHedgeAfter = 50 * time.Millisecond
	t.Cleanup(func() { backgroundHedgeAfter = old })
	const ok = `{"candidates":[{"content":{"parts":[{"text":"{\"action\":\"offer\",\"price\":4500,\"ask_key\":\"\",\"message\":\"お願いします\",\"reason\":\"r\"}"}]}}]}`
	view := domain.BuyerView{MaxPrice: 7000, Style: domain.StyleBalanced, RoundsLeft: 4}

	t.Run("すぐ返れば、1回だけ", func(t *testing.T) {
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); _, _ = w.Write([]byte(ok)) }, 5*time.Second)
		mv, _, err := c.BuyerMove(context.Background(), view)
		time.Sleep(120 * time.Millisecond)
		if err != nil || mv.Price != 4500 || calls.Load() != 1 {
			t.Fatalf("got %+v %v after %d calls", mv, err, calls.Load())
		}
	})
	t.Run("1回目が遅ければ、2回目を並べて出して、その答えを使う", func(t *testing.T) {
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
				return
			}
			_, _ = w.Write([]byte(ok))
		}, 5*time.Second)
		start := time.Now()
		mv, _, err := c.BuyerMove(context.Background(), view)
		if err != nil || mv.Price != 4500 || calls.Load() != 2 {
			t.Fatalf("got %+v %v after %d calls", mv, err, calls.Load())
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("took %s: the second request was not used", d)
		}
	})
	t.Run("設定の誤り（400）は、やり直さずに1回で返す", func(t *testing.T) {
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(http.StatusBadRequest) }, 5*time.Second)
		_, _, err := c.BuyerMove(context.Background(), view)
		if !errors.Is(err, domain.ErrAIConfig) || calls.Load() != 1 {
			t.Fatalf("err = %v after %d calls", err, calls.Load())
		}
	})
}

// 探しものの文章の読み取りは、1回目が遅ければもう1つ並べて出し、先に返った答えを使う（12/6 に 45 秒の時間切れが出たため）。
func TestParseIntentHedged(t *testing.T) {
	old := parseHedgeAfter
	parseHedgeAfter = 50 * time.Millisecond
	t.Cleanup(func() { parseHedgeAfter = old })
	const ok = `{"candidates":[{"content":{"parts":[{"text":"{\"category\":\"充電器\",\"required\":[],\"preferred\":[],\"desired_condition\":\"\",\"summary\":\"充電器\",\"budget_yen\":0,\"restriction_code\":\"\",\"restriction_certainty\":\"\"}"}]}}]}`
	in := domain.ParseIntentInput{Text: "充電器がほしい", Categories: []domain.Category{{ID: 1, Name: "充電器", AttributeKeys: []string{"brand"}}}}

	t.Run("すぐ返れば、1回だけ", func(t *testing.T) {
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); _, _ = w.Write([]byte(ok)) }, 5*time.Second)
		got, err := c.ParseIntent(context.Background(), in)
		time.Sleep(120 * time.Millisecond)
		if err != nil || got.CategoryName != "充電器" || calls.Load() != 1 {
			t.Fatalf("got %+v %v after %d calls", got, err, calls.Load())
		}
	})
	t.Run("1回目が遅ければ、2回目を並べて出して、その答えを使う", func(t *testing.T) {
		var calls atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
				return
			}
			_, _ = w.Write([]byte(ok))
		}, 5*time.Second)
		start := time.Now()
		got, err := c.ParseIntent(context.Background(), in)
		if err != nil || got.CategoryName != "充電器" || calls.Load() != 2 {
			t.Fatalf("got %+v %v after %d calls", got, err, calls.Load())
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("took %s: the second request was not used", d)
		}
	})
}
