// Package gemini は、Vertex AI の Gemini を REST で呼ぶ（domain.AIClient の実装）。
package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// Options は Gemini の設定（docs/変更が効く構成.md の GEMINI_*）。
type Options struct {
	Project       string
	Location      string // global（us-central1 では使えないモデルがある）
	Model         string
	ModelLight    string // 軽い判定（一致の判定）に使うモデル。空なら Model
	ThinkingLevel string // low で応答が約3秒になる（技術検証で確認）
	Temperature   float64
	Timeout       time.Duration
	// ResearchSearch なら、出品の下調べで Google 検索を使う（グラウンディング。Gemini 3 は月5,000回まで無料、超えると従量課金）
	ResearchSearch bool
	// EmbedModel・EmbedDims は、マッチングの候補を拾うための Embedding のモデルと次元（embed.go）。空・0 なら Embedding を使わない
	EmbedModel string
	EmbedDims  int
}

// Client は Gemini の呼び出し。
type Client struct {
	opts     Options
	tokens   oauth2.TokenSource
	http     *http.Client
	endpoint string // Vertex AI の入口（テストで差し替える）
}

const defaultEndpoint = "https://aiplatform.googleapis.com"

// New は、実行環境の認証情報（Cloud Run ではサービスアカウント、ローカルでは gcloud の ADC）で Client を作る。
func New(ctx context.Context, opts Options) (*Client, error) {
	ts, err := google.DefaultTokenSource(ctx, "https://www.googleapis.com/auth/cloud-platform")
	if err != nil {
		return nil, fmt.Errorf("gemini credentials: %w", err)
	}
	return &Client{opts: opts, tokens: ts, http: &http.Client{Timeout: opts.Timeout}, endpoint: defaultEndpoint}, nil
}

type part map[string]any

func textPart(s string) part { return part{"text": s} }

func inlinePart(mime string, data []byte) part {
	return part{"inlineData": map[string]any{"mimeType": mime, "data": data}} // []byte は base64 になる
}

// generate は標準のモデルで Gemini を1回呼び、JSON Schema に沿った結果を out に読み込む。
func (c *Client) generate(ctx context.Context, system string, parts []part, schema map[string]any, out any) error {
	return c.generateWith(ctx, c.opts.Model, system, parts, schema, out)
}

// generateWith は、モデルを指定して Gemini を1回呼び、JSON Schema に沿った結果を out に読み込む。
func (c *Client) generateWith(ctx context.Context, model, system string, parts []part, schema map[string]any, out any) error {
	text, err := c.generateJSON(ctx, model, system, parts, schema)
	if err != nil {
		return err
	}
	return decodeOutput(text, out)
}

// generateJSON は、Gemini を1回呼び、JSON Schema に沿った答えの文字列を返す。
func (c *Client) generateJSON(ctx context.Context, model, system string, parts []part, schema map[string]any) (string, error) {
	return c.generateRaw(ctx, model, system, parts, map[string]any{"responseMimeType": "application/json", "responseSchema": schema})
}

// generatePlain は、Gemini を1回呼び、形を指定しないふつうの文章の答えを返す（読むのは Go の役目）。
func (c *Client) generatePlain(ctx context.Context, model, system string, parts []part) (string, error) {
	return c.generateRaw(ctx, model, system, parts, nil)
}

// generateRaw は、Gemini を1回呼ぶ。format は、出力の形の指定（generationConfig に足す項目。nil なら指定しない）。
func (c *Client) generateRaw(ctx context.Context, model, system string, parts []part, format map[string]any) (string, error) {
	gen := map[string]any{"temperature": c.opts.Temperature}
	for k, v := range format {
		gen[k] = v
	}
	if c.opts.ThinkingLevel != "" {
		gen["thinkingConfig"] = map[string]any{"thinkingLevel": c.opts.ThinkingLevel}
	}
	return c.call(ctx, model, map[string]any{
		"systemInstruction": map[string]any{"parts": []part{textPart(system)}},
		"contents":          []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig":  gen,
	})
}

func decodeOutput(text string, out any) error {
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("gemini output is not valid json: %w", err)
	}
	return nil
}

// 対話型の呼び出し（音声の書き起こし・使い方を聞く・返信アシスト）の待ち時間。人が画面の前で待っている。
// 12/5 に計測したところ、Vertex の応答は、同じ入力でもふつうは 1〜3 秒、ときどき 10〜45 秒かかる
// （429 や 5xx は返らず、この Client のやり直しも走っていない。返事が遅いだけ）。遅い呼び出しは、
// 1回だけ単独で起きることも、1〜数分続くこともある。そこで:
//   - interactiveHedgeAfter たっても返事がなければ、1回目を止めずに、同じ呼び出しをもう1つ並べて出し、先に返ったほうを使う
//     （1回目を打ち切って出し直すより、遅いだけの1回目が先に返ることがあるぶん、失敗が少ない）
//   - 失敗（混雑）がすぐに返ったときは、待たずにもう1回だけ試す
//   - 合計で interactiveTotalTimeout たったら、あきらめて domain.ErrAIBusy を返す
//
// 読み取り（探しものの文章・出品の写真）は、下の generateReading を使う。
// 交渉の1手と一致の判定は、下の generateHedged（遅いときだけ、もう1つ並べて出す）を使う。
const interactiveAttempts = 2

// テストで短くするので、定数ではなく変数にしている（環境変数では変えない）。
var (
	interactiveHedgeAfter   = 5 * time.Second
	interactiveTotalTimeout = 20 * time.Second
)

// generateInteractivePlain は、対話型の呼び出し。形を指定しないふつうの文章の答えを返す
// （対話型の3つは、出力の形を指定しない。responseSchema を付けると、返事が遅くなることが多かった。読むのは plain.go）。
func (c *Client) generateInteractivePlain(ctx context.Context, system string, parts []part) (string, error) {
	return c.interactive(ctx, func(ctx context.Context) (string, error) {
		return c.generatePlain(ctx, c.opts.Model, system, parts)
	})
}

// interactive は、対話型の呼び出しの待ち方（上の説明のとおり）で once を呼び、先に返った答えを返す。
// 設定の誤り（domain.ErrAIConfig）のときは、やり直さない。
// 回数の上限は、呼び出し側（usecase）が1回の依頼につき1回だけ数える（ここで並べて出した分は数えない）。
func (c *Client) interactive(ctx context.Context, once func(ctx context.Context) (string, error)) (string, error) {
	return hedged(ctx, interactiveHedgeAfter, interactiveTotalTimeout, true, once)
}

// 交渉の1手・一致の判定（裏で進む job）の待ち方。
// 12/6 に、本番と同じ件数で3件並行の交渉を試したところ、429 や 5xx は1回も返らなかったが、交渉の1手の呼び出しの半分ほどが
// 20〜30 秒かかった（残りは 2 秒前後）。job は1つずつ順に進むので、遅い1手がほかの交渉も待たせ、金額がまとまるまでが数分になった。
// そこで、backgroundHedgeAfter たっても返事がなければ、1回目を止めずに同じ呼び出しをもう1つ並べて出し、先に返ったほうを使う。
// 失敗（混雑）が返ったときは、ここではやり直さない（call が2回までやり直している。job があとでやり直す）。
// 合計の上限は、もとの呼び出しと同じ Options.Timeout。
var backgroundHedgeAfter = 6 * time.Second

// generateHedged は、標準か指定のモデルで Gemini を呼び、JSON Schema に沿った結果を out に読み込む（遅いときは、もう1つ並べて出す）。
func (c *Client) generateHedged(ctx context.Context, model, system string, parts []part, schema map[string]any, out any) error {
	text, err := hedged(ctx, backgroundHedgeAfter, c.opts.Timeout, false, func(ctx context.Context) (string, error) {
		return c.generateJSON(ctx, model, system, parts, schema)
	})
	if err != nil {
		return err
	}
	return decodeOutput(text, out)
}

// 読み取り（探しものの文章・出品の写真）の待ち方。人が画面の前で待っている。
// 12/6 の計測で、探しものの文章の読み取りは、ふつうは 1〜3 秒だが、20回中3回が 45 秒の時間切れ（503 parse_failed）になった。
// 写真の読み取りも 3〜38 秒とばらついた。どちらも 429 や 5xx ではなく、返事が遅いだけ。
// そこで、返事が来なければ1回目を止めずに同じ呼び出しをもう1つ並べて出し、先に返ったほうを使う。
// 失敗（混雑）がすぐに返ったときも、もう1回だけ試す。合計の上限は、もとの呼び出しと同じ Options.Timeout。
// 写真は送る量が多く、ふつうでも数秒かかるので、文章より少し長く待ってから並べる。
var (
	parseHedgeAfter   = 6 * time.Second
	analyzeHedgeAfter = 10 * time.Second
)

// generateReading は、読み取りの呼び出し。JSON Schema に沿った結果を out に読み込む（遅いときは、もう1つ並べて出す）。
func (c *Client) generateReading(ctx context.Context, hedgeAfter time.Duration, system string, parts []part, schema map[string]any, out any) error {
	text, err := hedged(ctx, hedgeAfter, c.opts.Timeout, true, func(ctx context.Context) (string, error) {
		return c.generateJSON(ctx, c.opts.Model, system, parts, schema)
	})
	if err != nil {
		return err
	}
	return decodeOutput(text, out)
}

// hedged は、once を呼び、hedgeAfter たっても返事がなければ、もう1つ並べて出して、先に返った答えを返す。合計で total たったらあきらめる。
// retryFailure なら、失敗（混雑）がすぐに返ったときも、もう1回だけ試す。
func hedged(ctx context.Context, hedgeAfter, total time.Duration, retryFailure bool, once func(ctx context.Context) (string, error)) (string, error) {
	start := time.Now()
	if total > 0 {
		var cancelTotal context.CancelFunc
		ctx, cancelTotal = context.WithTimeout(ctx, total)
		defer cancelTotal()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // 先に返ったほうを使ったら、残りの呼び出しを止める
	type result struct {
		text string
		err  error
	}
	results := make(chan result, interactiveAttempts) // 止めたあとに返ってくる分も受け取れる大きさ
	launch := func() {
		go func() {
			text, err := once(ctx)
			results <- result{text, err}
		}()
	}
	launch()
	launched, pending := 1, 1
	hedge := time.NewTimer(hedgeAfter)
	defer hedge.Stop()
	var last error
	for pending > 0 {
		select {
		case r := <-results:
			pending--
			if r.err == nil {
				return r.text, nil
			}
			last = r.err
			if !errors.Is(r.err, domain.ErrAIBusy) || ctx.Err() != nil {
				return "", r.err
			}
			if pending > 0 {
				continue // もう1つが返るのを待つ
			}
			if retryFailure && launched < interactiveAttempts {
				// 本文は出さない（何秒で、なぜ失敗したかだけ）
				slog.WarnContext(ctx, "gemini: retry after failure", "seconds", time.Since(start).Seconds(), "error", r.err)
				launch()
				launched, pending = launched+1, pending+1
			}
		case <-hedge.C:
			if launched < interactiveAttempts {
				slog.WarnContext(ctx, "gemini: slow, sending a second request", "seconds", time.Since(start).Seconds())
				launch()
				launched, pending = launched+1, pending+1
			}
		}
	}
	return "", last
}

// minimalThinkingModels は、thinkingLevel に minimal を指定できると確かめたモデル（12/5 に Vertex の global で確認）。
// minimal を使えないモデル（Pro など）に指定すると 400 になるので、確かめたものだけに使う。
var minimalThinkingModels = map[string]bool{"gemini-3.5-flash": true, "gemini-3.1-flash-lite": true}

// withMinimalThinking は、考える量をいちばん少なくした Client の写しを返す（短い文を作るだけの、対話型の呼び出しに使う）。
// 標準のモデルが minimal を使えると確かめてあるときだけ下げる。そうでなければ、設定のまま。
func (c *Client) withMinimalThinking() *Client {
	if !minimalThinkingModels[c.opts.Model] {
		return c
	}
	cp := *c
	cp.opts.ThinkingLevel = "minimal"
	return &cp
}

// generateText は、文章で答えさせる。search なら Google 検索で調べさせる（グラウンディング。構造化出力とは併用しない）。
func (c *Client) generateText(ctx context.Context, model, system, user string, search bool) (string, error) {
	gen := map[string]any{"temperature": c.opts.Temperature}
	if c.opts.ThinkingLevel != "" {
		gen["thinkingConfig"] = map[string]any{"thinkingLevel": c.opts.ThinkingLevel}
	}
	body := map[string]any{
		"systemInstruction": map[string]any{"parts": []part{textPart(system)}},
		"contents":          []map[string]any{{"role": "user", "parts": []part{textPart(user)}}},
		"generationConfig":  gen,
	}
	if search {
		body["tools"] = []map[string]any{{"googleSearch": map[string]any{}}}
	}
	return c.call(ctx, model, body)
}

// call は、generateContent を1回呼んで、答えの文章を返す。
// 失敗は2種類に分ける:
//   - 待てば直る見込みのあるもの（タイムアウト・通信エラー・429・5xx）は、2回までやり直し、それでもだめなら domain.ErrAIBusy
//     （呼び出し側は「混雑」として扱い、交渉を不成立にせず、あとでやり直す）
//   - 待っても直らないもの（そのほかの 4xx・認証情報の誤り＝設定の誤り）は domain.ErrAIConfig（仕事の失敗にする）
func (c *Client) call(ctx context.Context, model string, payload map[string]any) (string, error) {
	url := fmt.Sprintf("%s/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
		c.endpoint, c.opts.Project, c.opts.Location, model)
	raw, err := c.post(ctx, url, payload)
	if err != nil {
		return "", err
	}
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("gemini response: %w", err)
	}
	if len(resp.Candidates) == 0 {
		return "", fmt.Errorf("gemini: no candidates: %.300s", raw)
	}
	var text string
	for _, p := range resp.Candidates[0].Content.Parts {
		if !p.Thought {
			text += p.Text
		}
	}
	return text, nil
}

// post は、Vertex AI に JSON を1回送って、答えの本文を返す（失敗の分け方とやり直しは call の説明のとおり）。
func (c *Client) post(ctx context.Context, url string, payload map[string]any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	tok, err := c.tokens.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: gemini token: %v", domain.ErrAIConfig, err)
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		req.Header.Set("X-Goog-User-Project", c.opts.Project)
		var failure error
		res, err := c.http.Do(req)
		if err != nil {
			// タイムアウト・通信エラー。待てば直る見込みがある
			failure = fmt.Errorf("gemini request: %v", err)
			var te interface{ Timeout() bool }
			if errors.As(err, &te) && te.Timeout() {
				// 時間切れは、ここではやり直さない（すでに長く待たせている。やり直しは呼び出し側＝job に任せる）
				return nil, fmt.Errorf("%w: %v", domain.ErrAIBusy, failure)
			}
		} else {
			raw, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return raw, nil
			}
			if !transient(res.StatusCode) {
				return nil, fmt.Errorf("%w: gemini status %d: %.300s", domain.ErrAIConfig, res.StatusCode, raw)
			}
			failure = fmt.Errorf("gemini status %d: %.300s", res.StatusCode, raw)
		}
		if ctx.Err() != nil || attempt >= len(retryWaits) {
			return nil, fmt.Errorf("%w: %v", domain.ErrAIBusy, failure)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %v", domain.ErrAIBusy, ctx.Err())
		case <-time.After(retryWaits[attempt]):
		}
	}
}

// retryWaits は、混雑・一時的な障害のときに待つ時間（この回数だけやり直す）。
var retryWaits = []time.Duration{time.Second, 2 * time.Second}

// transient は、待てば直る見込みのある応答か（混雑・時間切れ・サーバー側の障害）。
func transient(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500
}
