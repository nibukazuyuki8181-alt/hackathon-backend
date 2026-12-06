package domain

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"
)

// マッチングの候補選びの1段目（12/6 決定）: 出品と探しものを文章にしてベクトル（Embedding）にし、
// コサイン類似度の高い順に広く拾う。分類の木では絞らないので、「父へのプレゼント」「こんな小説」のような
// ざっくりした要望にも、分類をまたいで候補を出せる。合うかどうかの見きわめは、2段目の採点（Gemini）がする。

// EmbedKind は、何のベクトルか。
type EmbedKind string

const (
	EmbedItem   EmbedKind = "item"   // 出品（探される側の文書として作る）
	EmbedIntent EmbedKind = "intent" // 探しもの（探す側の問いとして作る）
)

// EmbedInput は、ベクトルにする文章1つ。
type EmbedInput struct {
	Kind EmbedKind
	Text string
}

// Embedder は、文章をベクトルにする（Vertex AI の Embedding）。返す並びは入力と同じ。
type Embedder interface {
	Embed(ctx context.Context, in []EmbedInput) ([][]float32, error)
	// EmbedModel は、モデルの名前と次元（保存してあるベクトルが、いまの設定で作ったものかを見分ける）。
	EmbedModel() string
}

// Embedding は、保存してあるベクトル。Hash は、もとの文章とモデルから作った印（変わっていなければ作り直さない）。
type Embedding struct {
	RefID  uint64
	Hash   string
	Vector []float32
}

// EmbeddingRepository は、ベクトルの読み書き。
type EmbeddingRepository interface {
	// Find は、ids のうち保存してあるものを返す（ないものは入らない）。
	Find(ctx context.Context, kind EmbedKind, ids []uint64) (map[uint64]Embedding, error)
	Save(ctx context.Context, kind EmbedKind, e Embedding) error
	// Missing は、募集中の出品・探しもののうち、ベクトルがまだないものを、古い順に最大 limit 件（作り置きの補い・本番に出すときの一括作成）。
	Missing(ctx context.Context, kind EmbedKind, limit int) ([]uint64, error)
}

// maxEmbedTextRunes は、ベクトルにする文章の長さの上限（モデルの入力の上限より十分に短くする）。
const maxEmbedTextRunes = 2000

// ItemEmbedText は、出品をベクトルにするための文章。相手に見せてよい情報だけで作る
// （商品名・分類・項目・説明・下調べの要約。「これ以上なら売る」金額と進め方は入れない。文中の金額は伏せる）。
// 商品の状態は入れない（状態は Go で確かめる。似ているかどうかの邪魔になる）。
func ItemEmbedText(d ItemDetail, categoryName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "商品名: %s\n分類: %s\n", cleanText(MaskMoney(d.Name)), categoryName)
	for _, a := range d.Attributes {
		if a.Value == nil || strings.TrimSpace(*a.Value) == "" {
			continue
		}
		label := AttributeLabels[a.Key]
		if label == "" {
			label = a.Key
		}
		fmt.Fprintf(&b, "%s: %s\n", label, cleanText(MaskMoney(*a.Value)))
	}
	if s := strings.TrimSpace(MaskMoney(d.Description)); s != "" {
		fmt.Fprintf(&b, "説明: %s\n", s)
	}
	if s := strings.TrimSpace(MaskMoney(d.Knowledge)); s != "" {
		fmt.Fprintf(&b, "この商品について: %s\n", s)
	}
	return truncate(b.String(), maxEmbedTextRunes)
}

// IntentEmbedText は、探しものをベクトルにするための文章（原文・まとめ・分類・条件。「これ以下なら買う」金額と進め方は入れない。文中の金額は伏せる）。
func IntentEmbedText(in Intent, categoryName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "探しているもの: %s\n", strings.TrimSpace(MaskMoney(in.OriginalText)))
	if s := cleanText(MaskMoney(in.Conditions.Summary)); s != "" {
		fmt.Fprintf(&b, "まとめ: %s\n", s)
	}
	if categoryName != "" {
		fmt.Fprintf(&b, "分類: %s\n", categoryName)
	}
	line := func(head string, cs []Criterion) {
		for _, c := range cs {
			label := AttributeLabels[c.Key]
			if c.Key == CustomKey || label == "" {
				label = c.Label
			}
			fmt.Fprintf(&b, "%s: %s %s\n", head, cleanText(label), cleanText(MaskMoney(c.Value)))
		}
	}
	line("必ずほしい", in.Conditions.Required)
	line("あればうれしい", in.Conditions.Preferred)
	return truncate(b.String(), maxEmbedTextRunes)
}

// EmbedHash は、文章とモデルから作る印。同じなら、ベクトルを作り直さない。
func EmbedHash(model, text string) string {
	sum := sha256.Sum256([]byte(model + "\n" + text))
	return hex.EncodeToString(sum[:])
}

// EncodeVector / DecodeVector は、ベクトルを DB に入れる形（float32 のリトルエンディアンの並び）にする・戻す。
func EncodeVector(v []float32) []byte {
	out := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(x))
	}
	return out
}

func DecodeVector(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}

// Cosine は、コサイン類似度（-1〜1）。長さが違う・どちらかが零ベクトルなら 0。
// 次元を減らして作ったベクトルは長さが1でないので、ここで長さで割る。
func Cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot, na, nb = dot+x*y, na+x*x, nb+y*y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// Scored は、候補の ID と類似度。
type Scored struct {
	ID         uint64
	Similarity float64
}

// TopSimilar は、query に近い順に、最大 k 件を返す（同じ類似度なら ID の小さい順＝登録の早い順）。
func TopSimilar(query []float32, cands map[uint64]Embedding, k int) []Scored {
	out := make([]Scored, 0, len(cands))
	for id, e := range cands {
		out = append(out, Scored{ID: id, Similarity: Cosine(query, e.Vector)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Similarity != out[j].Similarity {
			return out[i].Similarity > out[j].Similarity
		}
		return out[i].ID < out[j].ID
	})
	if k >= 0 && len(out) > k {
		out = out[:k]
	}
	return out
}

// PoolEntry は、ふるいを通った相手1つ（登録の早い順に並べて渡す）。
type PoolEntry struct {
	ID         uint64
	InCategory bool // 自分の分類の木の中（ベクトルがないときの補いに使う）
	Judged     bool // 「一致」「一致の可能性あり」の判定が残っている
	Done       bool // もう候補にならない（基準点に届かなかった・交渉した・閉じた）。類似度の順位には数える
}

// Picked は、採点する（または、残っている判定を使う）相手。Similarity は、ベクトルで拾ったときの類似度（そうでなければ 0）。
type Picked struct {
	ID         uint64
	Similarity float64
}

// PickCandidates は、採点する相手を選ぶ（12/6 決定。マッチングの1段目）:
//   - 判定が残っている相手は、いつも入れる（Gemini は呼び直さない）
//   - query（自分のベクトル）があれば、ベクトルのある相手を類似度の高い順に並べた上位 k 件のうち、まだ判定していない相手（分類はまたいでよい）。
//     もう候補にならない相手（Done）も順位には数える。そうしないと、探し直すたびに k 件ずつ下の順位へ進み、似ていない相手まで採点してしまう
//   - ベクトルがまだない相手（作る前・作るのに失敗した）は、今までどおり、分類の木の中から登録の早い順に fallback 件まで補う
//   - query がなければ（Embedding を使わない設定・作るのに失敗した）、全部を今までどおりの選び方にする
//
// 返す順は、判定が残っている相手 → 類似度の高い順 → 補い の順（交渉を始める順は、採点のあと RankCandidates で決める）。
func PickCandidates(query []float32, pool []PoolEntry, vecs map[uint64]Embedding, k, fallback int) []Picked {
	var out []Picked
	withVec := map[uint64]Embedding{}
	fresh := map[uint64]bool{}
	var noVec []PoolEntry
	for _, p := range pool {
		if p.Judged && !p.Done {
			out = append(out, Picked{ID: p.ID})
		}
		if e, ok := vecs[p.ID]; ok && query != nil && len(e.Vector) == len(query) {
			withVec[p.ID] = e
			fresh[p.ID] = !p.Judged && !p.Done
			continue
		}
		if !p.Judged && !p.Done {
			noVec = append(noVec, p)
		}
	}
	for _, s := range TopSimilar(query, withVec, k) {
		if fresh[s.ID] {
			out = append(out, Picked{ID: s.ID, Similarity: s.Similarity})
		}
	}
	n := 0
	for _, p := range noVec {
		if n >= fallback {
			break
		}
		if p.InCategory {
			out = append(out, Picked{ID: p.ID})
			n++
		}
	}
	return out
}
