package usecase

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ItemUsecase は出品（M2）。出品は一般には公開せず、本人しか見られない。
type ItemUsecase struct {
	items      domain.ItemRepository
	images     domain.ItemImageRepository
	categories domain.CategoryRepository
	dailyLimit int
	now        func() time.Time
}

// NewItemUsecase を作る。dailyLimit は1人が1日に出品できる数。
func NewItemUsecase(items domain.ItemRepository, images domain.ItemImageRepository, categories domain.CategoryRepository, dailyLimit int, now func() time.Time) *ItemUsecase {
	return &ItemUsecase{items: items, images: images, categories: categories, dailyLimit: dailyLimit, now: now}
}

// CreateItemInput は出品の入力。
type CreateItemInput struct {
	ImageIDs         []uint64
	CategoryID       uint32
	Name             string
	Condition        domain.Condition
	Description      string
	Attributes       []domain.Attribute
	MinPrice         *int64 // 必須（「これ以上なら売る」。この金額以上なら出品者の確認なしで売れる）
	NegotiationStyle domain.NegotiationStyle
	ShippingMethod   domain.ShippingMethod // 空なら未定
	ShippingPayer    domain.ShippingPayer  // 空なら出品者負担
}

var errShipping = domain.NewError(domain.KindBadRequest, "invalid_shipping", "配送方法と送料の負担を選んでください")

// shipping は配送方法と送料の負担を確かめる（空なら 未定・出品者負担）。
func shipping(m domain.ShippingMethod, p domain.ShippingPayer) (domain.ShippingMethod, domain.ShippingPayer, error) {
	if m == "" {
		m = "undecided"
	}
	if p == "" {
		p = domain.PayerSeller
	}
	if !m.Valid() || !p.Valid() {
		return "", "", errShipping
	}
	return m, p, nil
}

var (
	errItemNotFound = domain.NewError(domain.KindNotFound, "not_found", "商品が見つかりません")
	errItemChanged  = domain.NewError(domain.KindConflict, "conflict", "商品の状態が変わりました。画面を開き直してください")
)

func badRequest(code, msg string) error { return domain.NewError(domain.KindBadRequest, code, msg) }

func validateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", badRequest("invalid_name", "商品名を入力してください")
	}
	if utf8.RuneCountInString(name) > 100 {
		return "", badRequest("invalid_name", "商品名は100文字以内で入力してください")
	}
	return name, nil
}

var errMinPriceRequired = badRequest("min_price_required", "「これ以上なら売る」金額を入力してください")

// requiredPrice は「これ以上なら売る」金額を確かめる。空欄（nil か 0）は受け付けない。
func requiredPrice(p *int64) (*uint32, error) {
	if p == nil || *p == 0 {
		return nil, errMinPriceRequired
	}
	v, err := validatePrice(*p)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func validatePrice(p int64) (uint32, error) {
	if p < domain.MinPrice || p > domain.MaxPrice {
		return 0, badRequest("price_out_of_range", "金額は300円から9,999,999円の間で入力してください")
	}
	return uint32(p), nil
}

func validateDescription(d string) (string, error) {
	d = strings.TrimSpace(d)
	if utf8.RuneCountInString(d) > MaxDescriptionLength {
		return "", badRequest("description_too_long", "説明は2000文字以内にしてください")
	}
	return d, nil
}

func (u *ItemUsecase) category(ctx context.Context, id uint32) (domain.Category, error) {
	cats, err := u.categories.List(ctx)
	if err != nil {
		return domain.Category{}, err
	}
	for _, c := range cats {
		if c.ID == id && c.Leaf {
			return c, nil
		}
	}
	return domain.Category{}, badRequest("invalid_category", "カテゴリをいちばん細かい分類まで選んでください")
}

// Create は出品する。写真1枚と金額だけでも出品できる（項目は未確認のまま）。金額は必須。
func (u *ItemUsecase) Create(ctx context.Context, user domain.User, in CreateItemInput) (domain.ItemDetail, error) {
	if len(in.ImageIDs) == 0 || len(in.ImageIDs) > MaxItemImages {
		return domain.ItemDetail{}, badRequest("invalid_images", "写真は1〜20枚にしてください")
	}
	name, err := validateName(in.Name)
	if err != nil {
		return domain.ItemDetail{}, err
	}
	desc, err := validateDescription(in.Description)
	if err != nil {
		return domain.ItemDetail{}, err
	}
	price, err := requiredPrice(in.MinPrice)
	if err != nil {
		return domain.ItemDetail{}, err
	}
	if !in.Condition.Valid() {
		return domain.ItemDetail{}, badRequest("invalid_condition", "商品の状態を選んでください")
	}
	style := in.NegotiationStyle
	if style == "" {
		style = domain.StyleBalanced
	}
	if !style.Valid() {
		return domain.ItemDetail{}, badRequest("invalid_style", "交渉の進め方を選んでください")
	}
	shipMethod, shipPayer, err := shipping(in.ShippingMethod, in.ShippingPayer)
	if err != nil {
		return domain.ItemDetail{}, err
	}
	cat, err := u.category(ctx, in.CategoryID)
	if err != nil {
		return domain.ItemDetail{}, err
	}
	imgs, err := u.images.FindOwned(ctx, user.ID, in.ImageIDs)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ItemDetail{}, badRequest("invalid_images", "写真が見つかりません。もう一度選んでください")
	}
	if err != nil {
		return domain.ItemDetail{}, err
	}
	hasMain := false
	for _, img := range imgs {
		hasMain = hasMain || img.Kind == domain.ImageMain
		if img.ItemID != nil {
			return domain.ItemDetail{}, badRequest("invalid_images", "この写真はすでに出品に使われています")
		}
	}
	if !hasMain {
		return domain.ItemDetail{}, badRequest("invalid_images", "本体の写真を1枚以上追加してください")
	}
	if u.dailyLimit > 0 {
		n, err := u.items.CountCreatedSince(ctx, user.ID, u.now().Add(-24*time.Hour))
		if err != nil {
			return domain.ItemDetail{}, err
		}
		if n >= u.dailyLimit {
			return domain.ItemDetail{}, domain.NewError(domain.KindConflict, "daily_limit", "1日に出品できる数の上限に達しました。明日もう一度お試しください")
		}
	}

	item, err := u.items.Create(ctx, domain.Item{
		OwnerID: user.ID, CategoryID: cat.ID, Name: name, Condition: in.Condition, Description: desc,
		MinPrice: price, NegotiationStyle: style, ShippingMethod: shipMethod, ShippingPayer: shipPayer, Status: domain.ItemActive, AcceptOffers: true,
	}, domain.NormalizeAttributes(cat, in.Attributes), in.ImageIDs)
	if errors.Is(err, domain.ErrConflict) {
		return domain.ItemDetail{}, badRequest("invalid_images", "この写真はすでに出品に使われています")
	}
	if err != nil {
		return domain.ItemDetail{}, err
	}
	return u.items.FindDetail(ctx, item.ID)
}

// Get は自分の出品の詳細。他人の出品は「見つからない」と同じにする（あるかどうかも見せない）。
func (u *ItemUsecase) Get(ctx context.Context, user domain.User, id uint64) (domain.ItemDetail, error) {
	d, err := u.items.FindDetail(ctx, id)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && (d.OwnerID != user.ID || d.Status == domain.ItemDeleted)) {
		return domain.ItemDetail{}, errItemNotFound
	}
	return d, err
}

// List は自分の出品の一覧（削除したものは除く）。
func (u *ItemUsecase) List(ctx context.Context, user domain.User) ([]domain.ItemSummary, error) {
	return u.items.ListByOwner(ctx, user.ID)
}

// UpdateItemInput は出品の変更。nil の項目は変えない。
type UpdateItemInput struct {
	Name             *string
	Condition        *domain.Condition
	Description      *string
	Attributes       *[]domain.Attribute
	MinPrice         *int64 // 空欄（0）には戻せない
	NegotiationStyle *domain.NegotiationStyle
	ShippingMethod   *domain.ShippingMethod
	ShippingPayer    *domain.ShippingPayer
	AcceptOffers     *bool
}

// Update は出品を変える。交渉中は、売却の打診の停止・再開だけできる。
func (u *ItemUsecase) Update(ctx context.Context, user domain.User, id uint64, in UpdateItemInput) (domain.ItemDetail, error) {
	d, err := u.Get(ctx, user, id)
	if err != nil {
		return domain.ItemDetail{}, err
	}
	var ch domain.ItemChanges
	if in.Name != nil {
		n, err := validateName(*in.Name)
		if err != nil {
			return domain.ItemDetail{}, err
		}
		ch.Name = &n
	}
	if in.Condition != nil {
		if !in.Condition.Valid() {
			return domain.ItemDetail{}, badRequest("invalid_condition", "商品の状態を選んでください")
		}
		ch.Condition = in.Condition
	}
	if in.Description != nil {
		desc, err := validateDescription(*in.Description)
		if err != nil {
			return domain.ItemDetail{}, err
		}
		ch.Description = &desc
	}
	if in.MinPrice != nil {
		p, err := requiredPrice(in.MinPrice)
		if err != nil {
			return domain.ItemDetail{}, err
		}
		ch.MinPrice = p
	}
	if in.NegotiationStyle != nil {
		if !in.NegotiationStyle.Valid() {
			return domain.ItemDetail{}, badRequest("invalid_style", "交渉の進め方を選んでください")
		}
		ch.NegotiationStyle = in.NegotiationStyle
	}
	if in.ShippingMethod != nil {
		if !in.ShippingMethod.Valid() {
			return domain.ItemDetail{}, errShipping
		}
		ch.ShippingMethod = in.ShippingMethod
	}
	if in.ShippingPayer != nil {
		if !in.ShippingPayer.Valid() {
			return domain.ItemDetail{}, errShipping
		}
		ch.ShippingPayer = in.ShippingPayer
	}
	if in.Attributes != nil {
		cat, err := u.category(ctx, d.CategoryID)
		if err != nil {
			return domain.ItemDetail{}, err
		}
		attrs := domain.NormalizeAttributes(cat, *in.Attributes)
		ch.Attributes = &attrs
	}
	ch.AcceptOffers = in.AcceptOffers

	switch d.Status {
	case domain.ItemActive:
	case domain.ItemNegotiating:
		if !ch.OnlyAcceptOffers() {
			return domain.ItemDetail{}, domain.NewError(domain.KindConflict, "negotiating", "交渉中は変更できません。交渉が終わってから変更してください")
		}
	default:
		return domain.ItemDetail{}, domain.NewError(domain.KindConflict, "already_sold", "売れた商品は変更できません")
	}

	rematch := d.Status == domain.ItemActive && ch.AffectsMatching()
	if err := u.items.Update(ctx, id, d.Version, ch, rematch); errors.Is(err, domain.ErrConflict) {
		return domain.ItemDetail{}, errItemChanged
	} else if err != nil {
		return domain.ItemDetail{}, err
	}
	return u.items.FindDetail(ctx, id)
}

// Delete は出品を削除する。交渉中なら交渉を取り消す。売れた商品は削除できない。
func (u *ItemUsecase) Delete(ctx context.Context, user domain.User, id uint64) error {
	d, err := u.Get(ctx, user, id)
	if err != nil {
		return err
	}
	if d.Status == domain.ItemSold {
		return domain.NewError(domain.KindConflict, "already_sold", "売れた商品は削除できません")
	}
	if err := u.items.Delete(ctx, id); errors.Is(err, domain.ErrConflict) {
		return domain.NewError(domain.KindConflict, "already_sold", "売れた商品は削除できません")
	} else if err != nil {
		return err
	}
	return nil
}
