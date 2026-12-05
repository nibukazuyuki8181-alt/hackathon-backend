package usecase

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// seed_demo.json は、デモラウンドテーブル用の相手役データ（テスト用の売り手の出品と、テスト用の買い手の探しもの）。
//
//go:embed seed_demo.json
var demoSeedJSON []byte

type seedData struct {
	Seller  seedUser     `json:"seller"`
	Buyer   seedUser     `json:"buyer"`
	Items   []seedItem   `json:"items"`
	Intents []seedIntent `json:"intents"`
}

// seedUser は相手役のアカウント。Firebase には作らないので、誰もこのアカウントでログインできない。
type seedUser struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Bio         string `json:"bio"`
}

type seedItem struct {
	Category    string            `json:"category"`
	Name        string            `json:"name"`
	Condition   string            `json:"condition"`
	Description string            `json:"description"`
	MinPrice    *uint32           `json:"min_price"`
	Style       string            `json:"style"`
	Attributes  map[string]string `json:"attributes"`
	// Image は、用意してある商品写真の保存先の名前（seed/items/…）。なければ写真なしで出品する。
	Image string `json:"image"`
}

type seedIntent struct {
	Category  string             `json:"category"`
	Text      string             `json:"text"`
	Summary   string             `json:"summary"`
	Condition string             `json:"condition"`
	MaxPrice  uint32             `json:"max_price"`
	Style     string             `json:"style"`
	Required  []domain.Criterion `json:"required"`
	Preferred []domain.Criterion `json:"preferred"`
}

// SeedUsers は、相手役のアカウントを探し・作る。
type SeedUsers interface {
	FindByEmail(ctx context.Context, email string) (domain.User, error)
	Create(ctx context.Context, u domain.User) (domain.User, error)
	SetDemo(ctx context.Context, id uint64, demo bool) error
	UpdateProfile(ctx context.Context, id uint64, displayName, bio, avatarName *string) error
	SetAddress(ctx context.Context, userID uint64, a domain.Address) error
}

// demoAddress は、相手役の発送先（架空の住所）。来場者が相手役に売ったとき、取引の画面の発送先に出る。
var demoAddress = domain.Address{RecipientName: "テスト用の買い手", PostalCode: "100-0000", Prefecture: "東京都", City: "テスト市",
	Street: "見本町1-2-3", Building: "wanted テスト用", Phone: "03-0000-0000"}

// SeedImagePrefix は、相手役の出品の写真を置く場所。利用者がアップロードした写真（items/…）とは分けてある。
// 写真は前もって保存先に置いておく（入れ直しでは作らないし、消さない）。
const SeedImagePrefix = "seed/items/"

// SeedImages は、用意した写真が保存先にあるかを確かめる。
type SeedImages interface {
	Exists(ctx context.Context, name string) (bool, error)
}

// SeedUsecase は、テスト用アカウントの出品・探しものを入れ直す。
type SeedUsecase struct {
	users      SeedUsers
	items      domain.ItemRepository
	images     domain.ItemImageRepository
	storage    SeedImages
	intents    domain.IntentRepository
	categories domain.CategoryRepository
	data       seedData
}

// NewSeedUsecase を作る。
func NewSeedUsecase(users SeedUsers, items domain.ItemRepository, images domain.ItemImageRepository, storage SeedImages, intents domain.IntentRepository, categories domain.CategoryRepository) (*SeedUsecase, error) {
	var d seedData
	if err := json.Unmarshal(demoSeedJSON, &d); err != nil {
		return nil, fmt.Errorf("seed data: %w", err)
	}
	for _, it := range d.Items {
		if it.Image != "" && !strings.HasPrefix(it.Image, SeedImagePrefix) {
			return nil, fmt.Errorf("seed data: image of %q must be under %s", it.Name, SeedImagePrefix)
		}
	}
	return &SeedUsecase{users: users, items: items, images: images, storage: storage, intents: intents, categories: categories, data: d}, nil
}

// SeedResult は入れ直した結果。
type SeedResult struct {
	RemovedItems   int `json:"removed_items"`
	RemovedIntents int `json:"removed_intents"`
	Items          int `json:"items"`
	Intents        int `json:"intents"`
	// Images は、写真を付けた出品の数。MissingImages は、写真が保存先になかったので写真なしで作った出品の数
	Images        int `json:"images"`
	MissingImages int `json:"missing_images"`
}

// Reset は、相手役の売り手・買い手（テスト用アカウント。なければ作る）の、売れていない出品と探しものを
// 取り下げ（進行中の交渉は取り消す）、用意したデータを入れ直す。
// 出品の写真は、保存先に置いてあるものを指す行（item_images）を作るだけ。写真そのものは作らないし、消さない
// （取り下げた出品の行も残るので、売れた・取り下げた出品の写真もそのまま見られる）。
func (u *SeedUsecase) Reset(ctx context.Context) (SeedResult, error) {
	var res SeedResult
	seller, err := u.partner(ctx, u.data.Seller)
	if err != nil {
		return res, err
	}
	buyer, err := u.partner(ctx, u.data.Buyer)
	if err != nil {
		return res, err
	}
	cats, err := u.categories.List(ctx)
	if err != nil {
		return res, err
	}
	byName := map[string]domain.Category{}
	for _, c := range cats {
		byName[c.Name] = c
	}

	// 写真が保存先にあるかを、取り下げる前に確かめる（確かめられなければ、何も変えずにやめる）
	hasImage := map[string]bool{}
	for _, s := range u.data.Items {
		if s.Image == "" {
			continue
		}
		ok, err := u.storage.Exists(ctx, s.Image)
		if err != nil {
			return res, fmt.Errorf("seed: image %q: %w", s.Image, err)
		}
		hasImage[s.Image] = ok
	}

	// 先に取り下げる
	for _, uid := range []uint64{seller.ID, buyer.ID} {
		items, err := u.items.ListByOwner(ctx, uid)
		if err != nil {
			return res, err
		}
		for _, it := range items {
			if it.Status == domain.ItemSold || it.Status == domain.ItemDeleted {
				continue
			}
			if err := u.items.Delete(ctx, it.ID); err != nil {
				return res, err
			}
			res.RemovedItems++
		}
		intents, err := u.intents.ListByUser(ctx, uid)
		if err != nil {
			return res, err
		}
		for _, in := range intents {
			if in.Status == domain.IntentFulfilled || in.Status == domain.IntentDeleted {
				continue
			}
			if err := u.intents.Delete(ctx, in.ID); err != nil {
				return res, err
			}
			res.RemovedIntents++
		}
	}

	for _, s := range u.data.Items {
		cat, ok := byName[s.Category]
		if !ok || !cat.Leaf {
			return res, fmt.Errorf("seed: item category must be a leaf: %q", s.Category)
		}
		src := domain.SourceUser
		attrs := make([]domain.Attribute, 0, len(s.Attributes))
		for k, v := range s.Attributes {
			v := v
			attrs = append(attrs, domain.Attribute{Key: k, Value: &v, Status: domain.StatusUserConfirmed, Source: &src})
		}
		it := domain.Item{
			OwnerID: seller.ID, CategoryID: cat.ID, Name: s.Name, Condition: domain.Condition(s.Condition),
			Description: s.Description, MinPrice: s.MinPrice, NegotiationStyle: domain.NegotiationStyle(s.Style),
			Status: domain.ItemActive, AcceptOffers: true,
		}
		if !it.Condition.Valid() || !it.NegotiationStyle.Valid() {
			return res, fmt.Errorf("seed: bad item %q", s.Name)
		}
		var imageIDs []uint64
		switch {
		case s.Image == "":
		case hasImage[s.Image]:
			img, err := u.images.Create(ctx, domain.ItemImage{OwnerID: seller.ID, ObjectName: s.Image, Kind: domain.ImageMain})
			if err != nil {
				return res, err
			}
			imageIDs = []uint64{img.ID}
			res.Images++
		default:
			res.MissingImages++
		}
		if _, err := u.items.Create(ctx, it, domain.NormalizeAttributes(cat, attrs), imageIDs); err != nil {
			return res, err
		}
		res.Items++
	}

	for _, s := range u.data.Intents {
		cat, ok := byName[s.Category]
		if !ok {
			return res, fmt.Errorf("seed: unknown category %q", s.Category)
		}
		in := domain.Intent{
			UserID: buyer.ID, OriginalText: s.Text, MaxPrice: s.MaxPrice,
			NegotiationStyle: domain.NegotiationStyle(s.Style), Status: domain.IntentActive,
			Conditions: domain.NormalizeConditions(cat, domain.IntentConditions{
				Required: s.Required, Preferred: s.Preferred,
				DesiredCondition: domain.Condition(s.Condition), Summary: s.Summary,
			}),
		}
		if !in.NegotiationStyle.Valid() {
			return res, fmt.Errorf("seed: bad intent %q", s.Text)
		}
		if _, err := u.intents.Create(ctx, in); err != nil {
			return res, err
		}
		res.Intents++
	}
	return res, nil
}

// partner は相手役のアカウントを返す。なければ作り、テスト用の印と表示名・ひとことをそろえる。
func (u *SeedUsecase) partner(ctx context.Context, p seedUser) (domain.User, error) {
	usr, err := u.users.FindByEmail(ctx, p.Email)
	if errors.Is(err, domain.ErrNotFound) {
		usr, err = u.users.Create(ctx, domain.User{
			FirebaseUID: "seed:" + p.Email, Email: p.Email, DisplayName: p.DisplayName, Role: domain.RoleUser, IsDemo: true,
		})
	}
	if err != nil {
		return domain.User{}, err
	}
	if !usr.IsDemo {
		if err := u.users.SetDemo(ctx, usr.ID, true); err != nil {
			return domain.User{}, err
		}
	}
	name, bio := p.DisplayName, p.Bio
	if err := u.users.UpdateProfile(ctx, usr.ID, &name, &bio, nil); err != nil {
		return domain.User{}, err
	}
	if err := u.users.SetAddress(ctx, usr.ID, demoAddress); err != nil {
		return domain.User{}, err
	}
	return usr, nil
}
