package usecase

import (
	"context"
	"errors"
	"slices"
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
	// RestrictionConfirmed は、「確かめてから出品」の分類で、出品者が「当てはまらないことを確かめました」と答えたか
	RestrictionConfirmed bool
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

// errDamageRequired は、傷や汚れが分からないまま出品しようとしたとき（傷や汚れは出品に必ず要る）。
var errDamageRequired = domain.NewError(domain.KindBadRequest, "damage_required", "傷や汚れの有無を教えてください")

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

// Create は出品する。写真1枚と金額と傷や汚れだけでも出品できる（ほかの項目は未確認のまま）。金額と傷や汚れは必須。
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
	// 出品禁止物のルール: サーバー側でもう一度判定する（商品名と説明の言葉の照合 ＋ 読み取りのときの AI の判定）
	aiCode, aiCertainty := domain.ImageRestriction(imgs)
	hits := domain.CheckText(name, desc)
	record, err := checkItemRestriction(domain.Decide(aiCode, aiCertainty, hits), in.RestrictionConfirmed, domain.Item{}, u.now())
	if err != nil {
		return domain.ItemDetail{}, err
	}
	attrs := domain.NormalizeAttributes(cat, in.Attributes)
	if len(domain.MissingRequired(attrs)) > 0 {
		return domain.ItemDetail{}, errDamageRequired
	}
	if domain.HasBattery(aiCode, hits) {
		// 電池を内蔵する製品は止めない。PSE マークを「未確認の項目」として足す（商品からのお願いの対象になる）
		attrs = domain.WithPSEMark(attrs, in.Attributes)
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
		RestrictionCode: record.Code, RestrictionConfirmedAt: record.ConfirmedAt,
	}, attrs, in.ImageIDs)
	if errors.Is(err, domain.ErrConflict) {
		return domain.ItemDetail{}, badRequest("invalid_images", "この写真はすでに出品に使われています")
	}
	if err != nil {
		return domain.ItemDetail{}, err
	}
	return u.items.FindDetail(ctx, item.ID)
}

// checkItemRestriction は、出品禁止物のルールの判定を出品に当てはめる。
//   - block → 422 prohibited_item
//   - confirm（電池を除く）で、出品者がまだ確かめていない → 422 restriction_confirm_required
//     （同じ分類で前に確かめてあれば、もう一度は求めない）
//
// 通ったら、出品に記録する分類と、確かめた日時を返す。
func checkItemRestriction(r domain.Restriction, confirmed bool, current domain.Item, now time.Time) (domain.ItemRestriction, error) {
	if r.Blocked() {
		return domain.ItemRestriction{}, domain.RestrictionError(domain.ErrProhibitedItem, r)
	}
	if r.Level != domain.LevelConfirm {
		return domain.ItemRestriction{}, nil
	}
	record := domain.ItemRestriction{Code: r.Code}
	if !r.NeedsConfirmation() {
		return record, nil
	}
	if current.RestrictionCode == r.Code && current.RestrictionConfirmedAt != nil {
		record.ConfirmedAt = current.RestrictionConfirmedAt
		return record, nil
	}
	if !confirmed {
		return domain.ItemRestriction{}, domain.RestrictionError(domain.ErrRestrictionConfirm, r)
	}
	at := now.UTC()
	record.ConfirmedAt = &at
	return record, nil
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
	// RestrictionConfirmed は、「確かめてから出品」の分類で、出品者が「当てはまらないことを確かめました」と答えたか
	RestrictionConfirmed bool
}

// sameAttributes は、項目の並びが同じ中身か（変わっていない項目の送り直しを、変更に数えないため）。
func sameAttributes(a, b []domain.Attribute) bool {
	if len(a) != len(b) {
		return false
	}
	str := func(p *string) string {
		if p == nil {
			return "\x00"
		}
		return *p
	}
	for i := range a {
		src := func(x domain.Attribute) string {
			if x.Source == nil {
				return ""
			}
			return string(*x.Source)
		}
		if a[i].Key != b[i].Key || str(a[i].Value) != str(b[i].Value) || a[i].Status != b[i].Status || src(a[i]) != src(b[i]) {
			return false
		}
	}
	return true
}

// Update は出品を変える。金額を相談中でも変えられる（12/5: 「交渉中は変えられない」をやめた）。
// 進行中の交渉は、変更に合わせて取り消す（domain.ItemRepository.Update）:
//   - 商品名・状態・説明・項目を変えた／売却の打診を止めた → すべて取り消して、判定からやり直す（同じ相手とも、もう一度交渉できる）
//   - 「これ以上なら売る」を上げた → まとまっていた金額が届かないものだけ取り消す。下げたときは何も取り消さない
//   - 送料の負担を変えた → 金額がまとまっていたものを取り消す（同じ金額でも、購入者の負担が変わるため。12/8）
//   - 交渉の進め方・配送の方法 → 何も取り消さない（次の1手から効く）
//
// いまと同じ値の送り直しは、変更に数えない（画面が全部の項目を送っても、交渉を取り消さない）。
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
		// 傷や汚れは、入っていたものを消せない（必須になる前の出品で、もともと空のものはそのまま直せる）
		if !subset(domain.MissingRequired(attrs), domain.MissingRequired(d.Attributes)) {
			return domain.ItemDetail{}, errDamageRequired
		}
		ch.Attributes = &attrs
	}
	ch.AcceptOffers = in.AcceptOffers

	// 商品名・説明・項目を変えるときは、出品禁止物のルールをもう一度当てはめる（打診の停止・再開などでは見ない）
	if in.Name != nil || in.Description != nil || in.Attributes != nil {
		name, desc := d.Name, d.Description
		if ch.Name != nil {
			name = *ch.Name
		}
		if ch.Description != nil {
			desc = *ch.Description
		}
		aiCode, aiCertainty := domain.ImageRestriction(d.Images)
		hits := domain.CheckText(name, desc)
		record, err := checkItemRestriction(domain.Decide(aiCode, aiCertainty, hits), in.RestrictionConfirmed, d.Item, u.now())
		if err != nil {
			return domain.ItemDetail{}, err
		}
		if record.Code != d.RestrictionCode || (record.ConfirmedAt == nil) != (d.RestrictionConfirmedAt == nil) {
			ch.Restriction = &record
		}
		if ch.Attributes != nil && (domain.HasBattery(aiCode, hits) || hasAttribute(d.Attributes, domain.PSEMarkKey)) {
			// PSE マークの項目は、カテゴリの項目ではないので、ここで足し直す（入力があれば確認済みになる）
			attrs := domain.WithPSEMark(*ch.Attributes, *in.Attributes)
			ch.Attributes = &attrs
		}
	}

	if d.Status != domain.ItemActive {
		return domain.ItemDetail{}, domain.NewError(domain.KindConflict, "already_sold", "売れた商品は変更できません")
	}
	// いまと同じ値は、変更に数えない
	if ch.Name != nil && *ch.Name == d.Name {
		ch.Name = nil
	}
	if ch.Condition != nil && *ch.Condition == d.Condition {
		ch.Condition = nil
	}
	if ch.Description != nil && *ch.Description == d.Description {
		ch.Description = nil
	}
	if ch.Attributes != nil && sameAttributes(*ch.Attributes, d.Attributes) {
		ch.Attributes = nil
	}
	if ch.MinPrice != nil && d.MinPrice != nil && *ch.MinPrice == *d.MinPrice {
		ch.MinPrice = nil
	}
	if ch.AcceptOffers != nil && *ch.AcceptOffers == d.AcceptOffers {
		ch.AcceptOffers = nil
	}
	if ch.ShippingMethod != nil && *ch.ShippingMethod == d.ShippingMethod {
		ch.ShippingMethod = nil
	}
	if ch.ShippingPayer != nil && *ch.ShippingPayer == d.ShippingPayer {
		ch.ShippingPayer = nil
	}

	rematch := d.Status == domain.ItemActive && ch.AffectsMatching()
	if err := u.items.Update(ctx, id, d.Version, ch, rematch); errors.Is(err, domain.ErrConflict) {
		return domain.ItemDetail{}, errItemChanged
	} else if err != nil {
		return domain.ItemDetail{}, err
	}
	return u.items.FindDetail(ctx, id)
}

// subset は、xs のすべてが ys に入っているか。
func subset(xs, ys []string) bool {
	for _, x := range xs {
		if !slices.Contains(ys, x) {
			return false
		}
	}
	return true
}

func hasAttribute(attrs []domain.Attribute, key string) bool {
	for _, a := range attrs {
		if a.Key == key {
			return true
		}
	}
	return false
}

// Delete は出品を削除する。進行中の交渉は、すべて取り消す。売れた商品は削除できない。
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
