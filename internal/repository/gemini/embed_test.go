package gemini

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// Embedding: 出品は RETRIEVAL_DOCUMENT・探しものは RETRIEVAL_QUERY、次元を指定し、長い入力は分けて送り、並びを保つ。
func TestEmbed(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !strings.HasSuffix(r.URL.Path, "/locations/global/publishers/google/models/gemini-embedding-001:predict") {
			t.Errorf("path = %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Instances []struct {
				Content  string `json:"content"`
				TaskType string `json:"task_type"`
			} `json:"instances"`
			Parameters struct {
				Dims int `json:"outputDimensionality"`
			} `json:"parameters"`
		}
		_ = json.Unmarshal(b, &req)
		if req.Parameters.Dims != 3 {
			t.Errorf("dims = %d", req.Parameters.Dims)
		}
		var preds []string
		for _, in := range req.Instances {
			want := "RETRIEVAL_DOCUMENT"
			if strings.HasPrefix(in.Content, "q") {
				want = "RETRIEVAL_QUERY"
			}
			if in.TaskType != want {
				t.Errorf("task type of %q = %s", in.Content[:1], in.TaskType)
			}
			v := float64(len([]rune(in.Content)))
			b, _ := json.Marshal(map[string]any{"embeddings": map[string]any{"values": []float64{v, 0, 1}}})
			preds = append(preds, string(b))
		}
		_, _ = w.Write([]byte(`{"predictions":[` + strings.Join(preds, ",") + `]}`))
	}, time.Second)
	c.opts.EmbedModel, c.opts.EmbedDims = "gemini-embedding-001", 3
	long := strings.Repeat("あ", embedBatchRunes-3)
	vs, err := c.Embed(context.Background(), []domain.EmbedInput{{Kind: domain.EmbedIntent, Text: "q1"}, {Kind: domain.EmbedItem, Text: long}, {Kind: domain.EmbedItem, Text: "d123"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 3 || vs[0][0] != 2 || vs[1][0] != float32(embedBatchRunes-3) || vs[2][0] != 4 {
		t.Errorf("vectors = %v", [][]float32{vs[0][:1], vs[1][:1], vs[2][:1]})
	}
	if calls.Load() != 2 { // 「q1」と長い文章で1回、残りで1回
		t.Errorf("calls = %d, want 2", calls.Load())
	}
	if c.EmbedModel() != "gemini-embedding-001@3" {
		t.Errorf("model = %s", c.EmbedModel())
	}
}
