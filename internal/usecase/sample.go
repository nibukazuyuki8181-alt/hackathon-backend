package usecase

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

//go:embed sample_user.json
var sampleUserJSON []byte

type sampleItem struct {
	Category       string            `json:"category"`
	Name           string            `json:"name"`
	Condition      string            `json:"condition"`
	Style          string            `json:"style"`
	MinPrice       int64             `json:"min_price"`
	Description    string            `json:"description"`
	ShippingMethod string            `json:"shipping_method"`
	ShippingPayer  string            `json:"shipping_payer"`
	Attributes     map[string]string `json:"attributes"`
	Photo          string            `json:"photo"` // photos の名前
}

type sampleIntent struct {
	Text     string `json:"text"`
	MaxPrice int64  `json:"max_price"`
	Style    string `json:"style"`
}

type sampleData struct {
	Items   []sampleItem   `json:"items"`
	Intents []sampleIntent `json:"intents"`
}

// SampleResult は、入れたものの数。
type SampleResult struct {
	Items   int      `json:"items"`
	Intents int      `json:"intents"`
	Skipped []string `json:"skipped,omitempty"`
}

// SampleUsecase は、指定した会員のアカウントに、見本の出品と探しものを入れる（発表の準備用）。
// ふつうの出品・探しものの登録と同じ処理を通るので、相手役との交渉もそのまま始まる。
type SampleUsecase struct {
	users interface {
		FindByEmail(ctx context.Context, email string) (domain.User, error)
	}
	categories domain.CategoryRepository
	images     *ImageUsecase
	items      *ItemUsecase
	intents    *IntentUsecase
	photos     map[string]string // 写真の名前 → 取ってくる URL（フリー素材）
	client     *http.Client
	data       sampleData
}

// NewSampleUsecase を作る。
func NewSampleUsecase(users interface {
	FindByEmail(ctx context.Context, email string) (domain.User, error)
}, categories domain.CategoryRepository, images *ImageUsecase, items *ItemUsecase, intents *IntentUsecase, photos map[string]string) (*SampleUsecase, error) {
	var d sampleData
	if err := json.Unmarshal(sampleUserJSON, &d); err != nil {
		return nil, fmt.Errorf("sample: %w", err)
	}
	return &SampleUsecase{users: users, categories: categories, images: images, items: items, intents: intents, photos: photos,
		client: &http.Client{Timeout: 30 * time.Second}, data: d}, nil
}

// Fill は、email の会員に見本を入れる。同じ名前の出品・同じ文の探しものがすでにあれば入れない（何度呼んでも増えない）。
func (u *SampleUsecase) Fill(ctx context.Context, email string) (SampleResult, error) {
	var res SampleResult
	user, err := u.users.FindByEmail(ctx, email)
	if err != nil {
		return res, fmt.Errorf("sample: find user: %w", err)
	}
	cats, err := u.categories.List(ctx)
	if err != nil {
		return res, err
	}
	byName := map[string]domain.Category{}
	for _, c := range cats {
		byName[c.Name] = c
	}
	have := map[string]bool{}
	mine, err := u.items.List(ctx, user)
	if err != nil {
		return res, err
	}
	for _, it := range mine {
		have[it.Name] = true
	}
	for _, s := range u.data.Items {
		if have[s.Name] {
			res.Skipped = append(res.Skipped, s.Name)
			continue
		}
		cat, ok := byName[s.Category]
		if !ok || !cat.Leaf {
			return res, fmt.Errorf("sample: category must be a leaf: %q", s.Category)
		}
		photo, err := u.fetch(ctx, u.photos[s.Photo])
		if err != nil {
			return res, fmt.Errorf("sample: photo %s: %w", s.Photo, err)
		}
		img, err := u.images.Upload(ctx, user, domain.ImageMain, photo)
		if err != nil {
			return res, fmt.Errorf("sample: upload %s: %w", s.Photo, err)
		}
		src := domain.SourceUser
		attrs := make([]domain.Attribute, 0, len(s.Attributes))
		for k, v := range s.Attributes {
			v := v
			attrs = append(attrs, domain.Attribute{Key: k, Value: &v, Status: domain.StatusUserConfirmed, Source: &src})
		}
		price := s.MinPrice
		if _, err := u.items.Create(ctx, user, CreateItemInput{
			ImageIDs: []uint64{img.ID}, CategoryID: cat.ID, Name: s.Name, Condition: domain.Condition(s.Condition),
			Description: s.Description, Attributes: attrs, MinPrice: &price, NegotiationStyle: domain.NegotiationStyle(s.Style),
			ShippingMethod: domain.ShippingMethod(s.ShippingMethod), ShippingPayer: domain.ShippingPayer(s.ShippingPayer),
		}); err != nil {
			return res, fmt.Errorf("sample: item %q: %w", s.Name, err)
		}
		res.Items++
	}

	wants, err := u.intents.List(ctx, user)
	if err != nil {
		return res, err
	}
	for _, w := range wants {
		have[w.OriginalText] = true
	}
	for _, s := range u.data.Intents {
		if have[s.Text] {
			res.Skipped = append(res.Skipped, s.Text)
			continue
		}
		parsed, err := u.intents.Parse(ctx, user, s.Text)
		if err != nil {
			return res, fmt.Errorf("sample: parse %q: %w", s.Text, err)
		}
		if _, err := u.intents.Create(ctx, user, CreateIntentInput{
			Text: s.Text, Conditions: parsed.Conditions, MaxPrice: s.MaxPrice, NegotiationStyle: domain.NegotiationStyle(s.Style),
		}); err != nil {
			return res, fmt.Errorf("sample: intent %q: %w", s.Text, err)
		}
		res.Intents++
	}
	return res, nil
}

// fetch は、フリー素材の写真を取ってくる（10MBまで）。
func (u *SampleUsecase) fetch(ctx context.Context, url string) ([]byte, error) {
	if url == "" {
		return nil, fmt.Errorf("no url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, MaxUploadBytes))
}

// SamplePhotos は、見本の出品に使う写真（Unsplash・Pexels のフリー素材。商用利用可・クレジット不要）。
var SamplePhotos = map[string]string{
	"headphones": "https://images.unsplash.com/photo-1693895592595-9171d91a0f22?w=1400&q=85&fm=jpg",                                                               // Sudershan Kshirsagar
	"watch":      "https://images.unsplash.com/photo-1606387318469-bada9b642157?w=1400&q=85&fm=jpg",                                                               // Kurt Francois
	"sneakers":   "https://images.unsplash.com/photo-1544441892-794166f1e3be?w=1400&q=85&fm=jpg",                                                                  // Mnz
	"backpack":   "https://images.unsplash.com/photo-1541267732407-8f72c182cf11?w=1400&q=85&fm=jpg",                                                               // Andy Vult
	"camera":     "https://images.unsplash.com/photo-1502888395188-799b90b43871?w=1200&h=1200&fit=crop&crop=focalpoint&fp-x=0.665&fp-y=0.53&fp-z=1.5&q=85&fm=jpg", // Tom Pumford
	"keyboard":   "https://images.unsplash.com/photo-1589578228447-e1a4e481c6c8?w=1400&q=85&fm=jpg",                                                               // Martin Garrido
}
