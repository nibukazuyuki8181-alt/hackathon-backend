package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

type memItems struct {
	rows      map[uint64]domain.ItemDetail
	rematch   int
	confirmed []string // 最後に写真を足したときに確認済みになった項目
	// lastChanges は、最後の Update に渡された変更（いまと同じ値が変更に数えられていないかを確かめる）
	lastChanges domain.ItemChanges
}

func (m *memItems) Create(_ context.Context, it domain.Item, attrs []domain.Attribute, _ []uint64) (domain.Item, error) {
	it.ID = uint64(len(m.rows) + 1)
	it.Version = 1
	it.CreatedAt = time.Now()
	m.rows[it.ID] = domain.ItemDetail{Item: it, Attributes: attrs}
	return it, nil
}
func (m *memItems) FindDetail(_ context.Context, id uint64) (domain.ItemDetail, error) {
	d, ok := m.rows[id]
	if !ok {
		return d, domain.ErrNotFound
	}
	return d, nil
}
func (m *memItems) ListByOwner(context.Context, uint64) ([]domain.ItemSummary, error) {
	return nil, nil
}
func (m *memItems) Update(_ context.Context, id uint64, version uint32, ch domain.ItemChanges, rematch bool) error {
	d := m.rows[id]
	if d.Version != version {
		return domain.ErrConflict
	}
	m.lastChanges = ch
	if ch.MinPrice != nil {
		d.MinPrice = ch.MinPrice
	}
	if ch.AcceptOffers != nil {
		d.AcceptOffers = *ch.AcceptOffers
	}
	if ch.Name != nil {
		d.Name = *ch.Name
	}
	if ch.Description != nil {
		d.Description = *ch.Description
	}
	if ch.Attributes != nil {
		d.Attributes = *ch.Attributes
	}
	if ch.Restriction != nil {
		d.RestrictionCode, d.RestrictionConfirmedAt = ch.Restriction.Code, ch.Restriction.ConfirmedAt
	}
	d.Version++
	m.rows[id] = d
	if rematch {
		m.rematch++
	}
	return nil
}

// AddImages は、本物と同じ決まりで写真を足す（募集中だけ・合計20枚まで）。項目があれば置きかえて、探し直しを数える。
func (m *memItems) AddImages(_ context.Context, id, owner uint64, imageIDs []uint64, attrs *[]domain.Attribute, confirmed []string) error {
	d, ok := m.rows[id]
	if !ok || d.OwnerID != owner {
		return domain.ErrNotFound
	}
	if err := domain.CanAddPhotos(d.Status, d.MatchedCount); err != nil {
		return err
	}
	if len(d.Images)+len(imageIDs) > domain.MaxItemImageCount {
		return domain.ErrTooManyImages
	}
	m.confirmed = confirmed
	for _, imgID := range imageIDs {
		d.Images = append(d.Images, domain.ItemImage{ID: imgID, OwnerID: owner})
	}
	if attrs != nil {
		d.Attributes = *attrs
		if d.OpenNegotiations() == 0 { // 相談中の相手がいるときは探し直さない
			m.rematch++
		}
	}
	d.Version++
	m.rows[id] = d
	return nil
}
func (m *memItems) Delete(_ context.Context, id uint64) error {
	d := m.rows[id]
	d.Status = domain.ItemDeleted
	m.rows[id] = d
	return nil
}
func (m *memItems) CountCreatedSince(_ context.Context, owner uint64, _ time.Time) (int, error) {
	n := 0
	for _, d := range m.rows {
		if d.OwnerID == owner {
			n++
		}
	}
	return n, nil
}

func setupItems(t *testing.T, limit int) (*ItemUsecase, *memItems, *memImages) {
	t.Helper()
	items, imgs := &memItems{rows: map[uint64]domain.ItemDetail{}}, &memImages{}
	return NewItemUsecase(items, imgs, memCategories{}, limit, time.Now), items, imgs
}

func price(p int64) *int64 { return &p }

// damageAttr は、出品に必ず要る「傷や汚れ」を、出品者が答えた値で入れたもの。
func damageAttr() domain.Attribute {
	v, src := "目立った傷や汚れなし", domain.SourceUser
	return domain.Attribute{Key: "damage", Value: &v, Status: domain.StatusUserConfirmed, Source: &src}
}

func validInput(imgID uint64) CreateItemInput {
	return CreateItemInput{ImageIDs: []uint64{imgID}, CategoryID: 1, Name: "充電器", Condition: domain.ConditionGood, MinPrice: price(5000), Attributes: []domain.Attribute{damageAttr()}}
}

func TestItemCreate_Validation(t *testing.T) {
	uc, _, imgs := setupItems(t, 0)
	owner := domain.User{ID: 1}
	img, _ := imgs.Create(context.Background(), domain.ItemImage{OwnerID: owner.ID, Kind: domain.ImageMain})
	label, _ := imgs.Create(context.Background(), domain.ItemImage{OwnerID: owner.ID, Kind: domain.ImageLabel})
	cases := map[string]func(*CreateItemInput){
		"label only":  func(in *CreateItemInput) { in.ImageIDs = []uint64{label.ID} },
		"no images":   func(in *CreateItemInput) { in.ImageIDs = nil },
		"no name":     func(in *CreateItemInput) { in.Name = " " },
		"cheap":       func(in *CreateItemInput) { in.MinPrice = price(299) },
		"no price":    func(in *CreateItemInput) { in.MinPrice = nil },
		"zero price":  func(in *CreateItemInput) { in.MinPrice = price(0) },
		"bad cond":    func(in *CreateItemInput) { in.Condition = "mint" },
		"bad style":   func(in *CreateItemInput) { in.NegotiationStyle = "aggressive" },
		"bad cat":     func(in *CreateItemInput) { in.CategoryID = 99 },
		"other image": func(in *CreateItemInput) { in.ImageIDs = []uint64{img.ID + 99} },
	}
	for name, mod := range cases {
		in := validInput(img.ID)
		mod(&in)
		if _, err := uc.Create(context.Background(), owner, in); kindOf(err) != domain.KindBadRequest {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	d, err := uc.Create(context.Background(), owner, validInput(img.ID))
	if err != nil || d.NegotiationStyle != domain.StyleBalanced || !d.AcceptOffers || d.Status != domain.ItemActive {
		t.Fatalf("create = %+v, %v", d, err)
	}
	if len(d.Attributes) != 4 { // brand + damage + accessories ＋ 充電器なので PSE マーク（傷や汚れのほかは未確認）
		t.Errorf("attributes = %+v", d.Attributes)
	}
}

// 傷や汚れは出品に必ず要る。分からないまま・空白だけでは出品できない。写真から読んだ値（推測）でもよい。
func TestItemCreate_DamageRequired(t *testing.T) {
	uc, _, imgs := setupItems(t, 0)
	owner := domain.User{ID: 1}
	ctx := context.Background()
	upload := func() uint64 {
		img, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: owner.ID, Kind: domain.ImageMain})
		return img.ID
	}
	blank, user, photo := " ", domain.SourceUser, domain.SourcePhoto
	cases := map[string][]domain.Attribute{
		"なし":   nil,
		"未確認":  {{Key: "damage", Status: domain.StatusUnknown}},
		"空白だけ": {{Key: "damage", Value: &blank, Status: domain.StatusUserConfirmed, Source: &user}},
	}
	for name, attrs := range cases {
		in := validInput(upload())
		in.Attributes = attrs
		if _, err := uc.Create(ctx, owner, in); codeOf(err) != "damage_required" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	seen := "目立った傷や汚れなし"
	in := validInput(upload())
	in.Attributes = []domain.Attribute{{Key: "damage", Value: &seen, Status: domain.StatusInferred, Source: &photo}}
	if _, err := uc.Create(ctx, owner, in); err != nil {
		t.Errorf("photo-read damage: %v", err)
	}
}

// 直すときは、入っていた傷や汚れを消せない。必須になる前に空で出品したものは、そのまま直せる。
func TestItemUpdate_DamageCannotBeCleared(t *testing.T) {
	uc, items, imgs := setupItems(t, 0)
	owner := domain.User{ID: 1}
	ctx := context.Background()
	img, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: owner.ID, Kind: domain.ImageMain})
	d, err := uc.Create(ctx, owner, validInput(img.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Update(ctx, owner, d.ID, UpdateItemInput{Attributes: &[]domain.Attribute{}}); codeOf(err) != "damage_required" {
		t.Errorf("clear damage: err = %v", err)
	}
	// 必須になる前の出品（傷や汚れが未確認）
	legacy := items.rows[d.ID]
	for i := range legacy.Attributes {
		if legacy.Attributes[i].Key == "damage" {
			legacy.Attributes[i] = domain.Attribute{Key: "damage", Status: domain.StatusUnknown}
		}
	}
	items.rows[d.ID] = legacy
	brand, src := "Anker", domain.SourceUser
	if _, err := uc.Update(ctx, owner, d.ID, UpdateItemInput{Attributes: &[]domain.Attribute{{Key: "brand", Value: &brand, Source: &src}}}); err != nil {
		t.Errorf("legacy item without damage: %v", err)
	}
}

func TestItem_OthersCannotSee(t *testing.T) {
	uc, _, imgs := setupItems(t, 0)
	img, _ := imgs.Create(context.Background(), domain.ItemImage{OwnerID: 1, Kind: domain.ImageMain})
	d, _ := uc.Create(context.Background(), domain.User{ID: 1}, validInput(img.ID))
	other := domain.User{ID: 2}
	if _, err := uc.Get(context.Background(), other, d.ID); kindOf(err) != domain.KindNotFound {
		t.Errorf("get: %v", err)
	}
	p := int64(1000)
	if _, err := uc.Update(context.Background(), other, d.ID, UpdateItemInput{MinPrice: &p}); kindOf(err) != domain.KindNotFound {
		t.Errorf("update: %v", err)
	}
	if err := uc.Delete(context.Background(), other, d.ID); kindOf(err) != domain.KindNotFound {
		t.Errorf("delete: %v", err)
	}
}

func TestItemUpdate_StatusRules(t *testing.T) {
	uc, items, imgs := setupItems(t, 0)
	owner := domain.User{ID: 1}
	img, _ := imgs.Create(context.Background(), domain.ItemImage{OwnerID: 1, Kind: domain.ImageMain})
	d, _ := uc.Create(context.Background(), owner, validInput(img.ID))
	p := int64(6000)
	if _, err := uc.Update(context.Background(), owner, d.ID, UpdateItemInput{MinPrice: &p}); err != nil || items.rematch != 1 {
		t.Fatalf("active update: %v rematch=%d", err, items.rematch)
	}

	// 金額を相談中の相手がいても、変えられる（12/5: 「交渉中は変えられない」をやめた）
	row := items.rows[d.ID]
	row.NegotiatingCount, row.MatchedCount = 2, 1
	items.rows[d.ID] = row
	p2 := int64(7000)
	if _, err := uc.Update(context.Background(), owner, d.ID, UpdateItemInput{MinPrice: &p2}); err != nil || items.rematch != 2 {
		t.Errorf("price change while negotiating: %v rematch=%d", err, items.rematch)
	}
	// いまと同じ値の送り直しは、変更に数えない（探し直さない・交渉を取り消さない）
	name := d.Name
	if _, err := uc.Update(context.Background(), owner, d.ID, UpdateItemInput{MinPrice: &p2, Name: &name}); err != nil || items.rematch != 2 {
		t.Errorf("same values: %v rematch=%d", err, items.rematch)
	}
	if ch := items.lastChanges; ch.MinPrice != nil || ch.Name != nil || ch.ChangesContent() {
		t.Errorf("same values were passed as changes: %+v", ch)
	}
	off := false
	if _, err := uc.Update(context.Background(), owner, d.ID, UpdateItemInput{AcceptOffers: &off}); err != nil || !items.lastChanges.StopsOffers() {
		t.Errorf("stop offers while negotiating: %v %+v", err, items.lastChanges)
	}

	row = items.rows[d.ID]
	row.Status = domain.ItemSold
	items.rows[d.ID] = row
	if err := uc.Delete(context.Background(), owner, d.ID); kindOf(err) != domain.KindConflict {
		t.Errorf("delete sold: %v", err)
	}
}

func TestItemCreate_DailyLimit(t *testing.T) {
	uc, _, imgs := setupItems(t, 1)
	owner := domain.User{ID: 1}
	a, _ := imgs.Create(context.Background(), domain.ItemImage{OwnerID: 1, Kind: domain.ImageMain})
	b, _ := imgs.Create(context.Background(), domain.ItemImage{OwnerID: 1, Kind: domain.ImageMain})
	if _, err := uc.Create(context.Background(), owner, validInput(a.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Create(context.Background(), owner, validInput(b.ID)); kindOf(err) != domain.KindConflict {
		t.Errorf("second create: %v", err)
	}
}

func TestItem_PriceIsRequired(t *testing.T) {
	uc, items, imgs := setupItems(t, 0)
	owner := domain.User{ID: 1}
	img, _ := imgs.Create(context.Background(), domain.ItemImage{OwnerID: 1, Kind: domain.ImageMain})
	in := validInput(img.ID)
	in.MinPrice = nil
	if _, err := uc.Create(context.Background(), owner, in); codeOf(err) != "min_price_required" {
		t.Fatalf("create without price: %v", err)
	}
	// 必須にする前に空欄で登録された出品は、金額を決められる。空欄には戻せない
	d, _ := uc.Create(context.Background(), owner, validInput(img.ID))
	row := items.rows[d.ID]
	row.MinPrice = nil
	items.rows[d.ID] = row
	before := items.rematch
	d, err := uc.Update(context.Background(), owner, d.ID, UpdateItemInput{MinPrice: price(4000)})
	if err != nil || d.MinPrice == nil || *d.MinPrice != 4000 || items.rematch != before+1 {
		t.Fatalf("set price = %v, %v rematch=%d", d.MinPrice, err, items.rematch)
	}
	if _, err := uc.Update(context.Background(), owner, d.ID, UpdateItemInput{MinPrice: price(0)}); codeOf(err) != "min_price_required" {
		t.Errorf("clear price: %v", err)
	}
}
