package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// Embedding（マッチングの候補を広く拾う1段目。12/6）。
// Vertex AI の gemini-embedding-001 を predict で呼ぶ（12/6 に global で確かめた）:
//   - 1回に複数の文章を送れる（30件で 2.5 秒ほど。1回の入力は合計 20,000 トークンまで、1件 2,048 トークンを超えた分は切り捨て）
//   - 次元は outputDimensionality で減らせる（既定 3072）。減らしたベクトルは長さが1でないので、類似度は domain.Cosine で長さで割る
//   - 出品は RETRIEVAL_DOCUMENT、探しものは RETRIEVAL_QUERY で作る（探される側と探す側で種類を分けるのが推奨）
//   - 料金は入力 1,000 トークンあたり $0.00015（オンライン）。出力は無料
const embedLocation = "global"

// embedBatchRunes は、1回の呼び出しに入れる文章の長さの合計の上限（日本語は1文字が1トークン前後なので、20,000 トークンより十分に少なくする）。
const embedBatchRunes = 12000

var embedTaskType = map[domain.EmbedKind]string{
	domain.EmbedItem:   "RETRIEVAL_DOCUMENT",
	domain.EmbedIntent: "RETRIEVAL_QUERY",
}

// EmbedModel は、モデルの名前と次元（保存してあるベクトルが、いまの設定で作ったものかを見分ける印に使う）。
func (c *Client) EmbedModel() string {
	return c.opts.EmbedModel + "@" + strconv.Itoa(c.opts.EmbedDims)
}

// Embed は、文章をベクトルにする。返す並びは入力と同じ。長い入力は、何回かに分けて送る。
func (c *Client) Embed(ctx context.Context, in []domain.EmbedInput) ([][]float32, error) {
	if c.opts.EmbedModel == "" {
		return nil, fmt.Errorf("%w: embedding model is not set", domain.ErrAIConfig)
	}
	out := make([][]float32, 0, len(in))
	for start := 0; start < len(in); {
		end, runes := start, 0
		for end < len(in) && (end == start || runes+utf8.RuneCountInString(in[end].Text) <= embedBatchRunes) {
			runes += utf8.RuneCountInString(in[end].Text)
			end++
		}
		vs, err := c.embedOnce(ctx, in[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vs...)
		start = end
	}
	return out, nil
}

func (c *Client) embedOnce(ctx context.Context, in []domain.EmbedInput) ([][]float32, error) {
	instances := make([]map[string]any, len(in))
	for i, x := range in {
		instances[i] = map[string]any{"content": x.Text, "task_type": embedTaskType[x.Kind]}
	}
	params := map[string]any{"autoTruncate": true}
	if c.opts.EmbedDims > 0 {
		params["outputDimensionality"] = c.opts.EmbedDims
	}
	url := fmt.Sprintf("%s/v1/projects/%s/locations/%s/publishers/google/models/%s:predict",
		c.endpoint, c.opts.Project, embedLocation, c.opts.EmbedModel)
	raw, err := c.post(ctx, url, map[string]any{"instances": instances, "parameters": params})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Predictions []struct {
			Embeddings struct {
				Values []float32 `json:"values"`
			} `json:"embeddings"`
		} `json:"predictions"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("embedding response: %w", err)
	}
	if len(resp.Predictions) != len(in) {
		return nil, fmt.Errorf("embedding: got %d vectors for %d texts", len(resp.Predictions), len(in))
	}
	out := make([][]float32, len(in))
	for i, p := range resp.Predictions {
		if len(p.Embeddings.Values) == 0 {
			return nil, fmt.Errorf("embedding: empty vector")
		}
		out[i] = p.Embeddings.Values
	}
	return out, nil
}
