package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// setupAddPhotos は、出品者（ID 1）の「充電器」（ブランド・傷・付属品・PSE マークがすべて未確認）を1つ用意する。
func setupAddPhotos(t *testing.T, ai *fakeAI) (*AnalyzeUsecase, *memItems, *memImages, func(owner uint64) uint64, uint64) {
	t.Helper()
	items, imgs, st := &memItems{rows: map[uint64]domain.ItemDetail{}}, &memImages{}, &memStorage{files: map[string][]byte{}}
	up := NewImageUsecase(imgs, st)
	upload := func(owner uint64) uint64 {
		res, err := up.Upload(context.Background(), domain.User{ID: owner}, domain.ImageLabel, pngBytes(10, 10))
		if err != nil {
			t.Fatal(err)
		}
		return res.ID
	}
	main, err := up.Upload(context.Background(), domain.User{ID: 1}, domain.ImageMain, pngBytes(10, 10))
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewItemUsecase(items, imgs, memCategories{}, 0, time.Now).Create(context.Background(), domain.User{ID: 1}, validInput(main.ID))
	if err != nil {
		t.Fatal(err)
	}
	an := NewAnalyzeUsecase(imgs, st, memCategories{}, ai).WithItems(items)
	return an, items, imgs, upload, d.ID
}

func attrOf(d domain.ItemDetail, key string) domain.Attribute {
	for _, a := range d.Attributes {
		if a.Key == key {
			return a
		}
	}
	return domain.Attribute{}
}

// 足した写真からはっきり読めた値で、未確認の項目だけが埋まる。商品名・カテゴリ・状態・金額は変わらない。
func TestAddPhotos_FillsOnlyUnknown(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	ai := &fakeAI{pse: true}
	an, items, _, upload, itemID := setupAddPhotos(t, ai)
	before := items.rows[itemID]
	if attrOf(before, "brand").Status != domain.StatusUnknown || attrOf(before, domain.PSEMarkKey).Status != domain.StatusUnknown {
		t.Fatalf("fixture = %+v", before.Attributes)
	}
	newID := upload(1)
	res, err := an.AddPhotos(ctx, owner, itemID, []uint64{newID})
	if err != nil {
		t.Fatal(err)
	}
	// ブランド（写真から読めた）と PSE マーク（ラベルに写っていた）が確認済みになる。付属品は未確認のまま、傷や汚れは出品者が答えたまま
	if !res.Analyzed || len(res.Filled) != 2 || res.Filled[0] != "brand" || res.Filled[1] != domain.PSEMarkKey || len(res.Conflicts) != 0 {
		t.Fatalf("result = filled %v conflicts %v analyzed %v", res.Filled, res.Conflicts, res.Analyzed)
	}
	if a := attrOf(res.Item, "brand"); a.Status != domain.StatusObserved || *a.Value != "Anker" || *a.Source != domain.SourcePhoto {
		t.Errorf("brand = %+v", a)
	}
	if a := attrOf(res.Item, domain.PSEMarkKey); a.Status != domain.StatusObserved || *a.Value != domain.PSEMarkPresent {
		t.Errorf("pse_mark = %+v", a)
	}
	if a := attrOf(res.Item, "accessories"); a.Status != domain.StatusUnknown {
		t.Errorf("accessories = %+v", a)
	}
	if a := attrOf(res.Item, "damage"); a.Status != domain.StatusUserConfirmed || *a.Source != domain.SourceUser {
		t.Errorf("damage = %+v", a)
	}
	// 写真が足され、商品名・カテゴリ・状態・金額は変わらない。項目が変わったので探し直す
	got := res.Item
	if len(got.Images) != 1 || got.Images[0].ID != newID || got.Name != before.Name || got.CategoryID != before.CategoryID ||
		got.Condition != before.Condition || *got.MinPrice != *before.MinPrice || items.rematch != 1 {
		t.Errorf("item = %+v rematch=%d", got.Item, items.rematch)
	}
	// 読み取りには、足した写真だけを、いまの商品名・カテゴリ・説明を文脈にして渡す（カテゴリは出品のものに固定）
	if len(ai.got.Images) != 1 || ai.got.Known == nil || ai.got.Known.Name != "充電器" || ai.got.Known.CategoryName != "充電器・モバイルバッテリー" ||
		len(ai.got.Categories) != 1 || ai.got.Categories[0].ID != 1 {
		t.Errorf("analyze input = %+v known %+v", ai.got.Categories, ai.got.Known)
	}

	// もう一度足しても、新しく分かったことがなければ何も変わらない（探し直しもしない）
	res, err = an.AddPhotos(ctx, owner, itemID, []uint64{upload(1)})
	if err != nil || !res.Analyzed || len(res.Filled) != 0 || len(res.Conflicts) != 0 || items.rematch != 1 || len(res.Item.Images) != 2 {
		t.Errorf("second add = %+v %v rematch=%d", res.Filled, err, items.rematch)
	}
}

// 出品者が確かめた値は書き換えない。写真の値と食い違ったら、conflicts に入れて返す。
func TestAddPhotos_KeepsConfirmedValuesAndReportsConflicts(t *testing.T) {
	ctx := context.Background()
	an, items, _, upload, itemID := setupAddPhotos(t, &fakeAI{})
	d := items.rows[itemID]
	belkin, src := "Belkin", domain.SourceUser
	for i := range d.Attributes {
		if d.Attributes[i].Key == "brand" {
			d.Attributes[i] = domain.Attribute{Key: "brand", Value: &belkin, Status: domain.StatusUserConfirmed, Source: &src}
		}
	}
	items.rows[itemID] = d
	res, err := an.AddPhotos(ctx, domain.User{ID: 1}, itemID, []uint64{upload(1)})
	if err != nil {
		t.Fatal(err)
	}
	if a := attrOf(res.Item, "brand"); a.Status != domain.StatusUserConfirmed || *a.Value != "Belkin" {
		t.Errorf("a confirmed value must not be overwritten: %+v", a)
	}
	if len(res.Filled) != 0 || len(res.Conflicts) != 1 || res.Conflicts[0] != (domain.AttributeConflict{Key: "brand", Current: "Belkin", Photo: "Anker"}) {
		t.Errorf("filled %v conflicts %+v", res.Filled, res.Conflicts)
	}
	if items.rematch != 0 || len(res.Item.Images) != 1 {
		t.Errorf("nothing changed, so no rematch; the photo is still added: rematch=%d images=%d", items.rematch, len(res.Item.Images))
	}
}

// 足せないとき: まとまって購入者を待っている間は 409、売れた・削除したものは 409、他人の出品は 404、枚数の上限は 400、使えない写真は 400。
func TestAddPhotos_Rejections(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	ai := &fakeAI{}
	an, items, imgs, upload, itemID := setupAddPhotos(t, ai)
	set := func(f func(*domain.ItemDetail)) {
		d := items.rows[itemID]
		f(&d)
		items.rows[itemID] = d
	}
	check := func(name string, user domain.User, ids []uint64, code string, kind domain.ErrorKind) {
		t.Helper()
		if _, err := an.AddPhotos(ctx, user, itemID, ids); codeOf(err) != code || kindOf(err) != kind {
			t.Errorf("%s: %v", name, err)
		}
	}
	id := upload(1)
	// 他人の出品・ない出品は「見つからない」
	check("他人の出品", domain.User{ID: 2}, []uint64{upload(2)}, "not_found", domain.KindNotFound)
	if _, err := an.AddPhotos(ctx, owner, 999, []uint64{id}); kindOf(err) != domain.KindNotFound {
		t.Errorf("missing item: %v", err)
	}
	// 金額がまとまって、購入を待っている人が1人でもいる（相談中の相手だけなら足せる。TestAddPhotos_WhileNegotiating）
	set(func(d *domain.ItemDetail) { d.NegotiatingCount, d.MatchedCount = 2, 1 })
	check("購入を待っている人がいる", owner, []uint64{id}, "negotiating", domain.KindConflict)
	set(func(d *domain.ItemDetail) { d.NegotiatingCount, d.MatchedCount = 0, 0 })
	// 売れた・削除した
	for _, st := range []domain.ItemStatus{domain.ItemSold, domain.ItemDeleted} {
		set(func(d *domain.ItemDetail) { d.Status = st })
		check(string(st), owner, []uint64{id}, "item_unavailable", domain.KindConflict)
	}
	set(func(d *domain.ItemDetail) { d.Status = domain.ItemActive })
	// 写真: 空・重複・他人の写真・ない写真・すでに出品に使われている写真
	check("空", owner, nil, "invalid_images", domain.KindBadRequest)
	check("重複", owner, []uint64{id, id}, "invalid_images", domain.KindBadRequest)
	check("他人の写真", owner, []uint64{upload(2)}, "invalid_images", domain.KindBadRequest)
	check("ない写真", owner, []uint64{9999}, "invalid_images", domain.KindBadRequest)
	used := upload(1)
	other := uint64(77)
	imgs.rows[used-1].ItemID = &other
	check("使われている写真", owner, []uint64{used}, "invalid_images", domain.KindBadRequest)
	// 1回に8枚まで
	var nine []uint64
	for i := 0; i < 9; i++ {
		nine = append(nine, upload(1))
	}
	check("1回に9枚", owner, nine, "too_many_images", domain.KindBadRequest)
	// 合計20枚まで（すでに19枚ある出品に2枚）
	set(func(d *domain.ItemDetail) { d.Images = make([]domain.ItemImage, 19) })
	check("合計21枚", owner, nine[:2], "too_many_images", domain.KindBadRequest)
	if _, err := an.AddPhotos(ctx, owner, itemID, nine[:1]); err != nil {
		t.Errorf("the 20th photo is allowed: %v", err)
	}
	// 断ったときは、読み取り（Gemini）を呼んでいない
	if ai.calls != 1 {
		t.Errorf("gemini calls = %d, want 1 (only the accepted request)", ai.calls)
	}
}

// 読み取りに失敗しても（Gemini の混雑・失敗、1日の回数の上限）、写真は足す。analyzed は false。
func TestAddPhotos_AnalyzeFailureStillAddsPhotos(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	for name, cause := range map[string]error{"混雑": domain.ErrAIBusy, "設定の誤り": domain.ErrAIConfig, "そのほか": errors.New("boom")} {
		an, items, _, upload, itemID := setupAddPhotos(t, &fakeAI{err: cause})
		res, err := an.AddPhotos(ctx, owner, itemID, []uint64{upload(1)})
		if err != nil || res.Analyzed || res.Filled == nil || len(res.Filled) != 0 || len(res.Conflicts) != 0 {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		if len(res.Item.Images) != 1 || attrOf(res.Item, "brand").Status != domain.StatusUnknown || items.rematch != 0 {
			t.Errorf("%s: the photo must be added, attributes untouched: %+v", name, res.Item)
		}
	}
	// 1日の回数の上限（analyze の枠）に数える。上限に達していたら、読み取らずに写真だけ足す
	ai := &fakeAI{}
	an, _, _, upload, itemID := setupAddPhotos(t, ai)
	usage := &memUsage{}
	an.WithDailyLimit(usage, 1, time.Now)
	if res, err := an.AddPhotos(ctx, owner, itemID, []uint64{upload(1)}); err != nil || !res.Analyzed {
		t.Fatalf("first add: %v", err)
	}
	res, err := an.AddPhotos(ctx, owner, itemID, []uint64{upload(1)})
	if err != nil || res.Analyzed || len(res.Item.Images) != 2 || ai.calls != 1 {
		t.Errorf("over the daily limit: analyzed=%v images=%d calls=%d err=%v", res.Analyzed, len(res.Item.Images), ai.calls, err)
	}
	// 同じ枠なので、出品の前の読み取り（/items/analyze）も上限になる
	if _, err := an.Analyze(ctx, owner, []uint64{upload(1)}, ""); codeOf(err) != "ai_daily_limit" {
		t.Errorf("the same daily budget: %v", err)
	}
}

// 足した写真で「出品できないもの」と判定されたら、写真を足さずに 422。「確かめてから出品」は止めない。
func TestAddPhotos_Restriction(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	an, items, imgs, upload, itemID := setupAddPhotos(t, &fakeAI{restriction: "medicine", certainty: "clear"})
	id := upload(1)
	_, err := an.AddPhotos(ctx, owner, itemID, []uint64{id})
	if r := restrictionOf(err); codeOf(err) != "prohibited_item" || kindOf(err) != domain.KindUnprocessable || r.Code != "medicine" || r.Level != domain.LevelBlock {
		t.Fatalf("block: %v %+v", err, r)
	}
	if len(items.rows[itemID].Images) != 0 || imgs.rows[id-1].RestrictionCode != "" {
		t.Errorf("a blocked photo must not be attached: %+v", items.rows[itemID].Images)
	}
	// possible の block（confirm に下がる）と、confirm の分類は止めない。AI の判定は写真に残す
	for _, c := range []struct{ code, certainty string }{{"medicine", "possible"}, {"brand", "clear"}} {
		an, _, imgs, upload, itemID := setupAddPhotos(t, &fakeAI{restriction: c.code, certainty: c.certainty})
		id := upload(1)
		res, err := an.AddPhotos(ctx, owner, itemID, []uint64{id})
		if err != nil || len(res.Item.Images) != 1 || imgs.rows[id-1].RestrictionCode != c.code {
			t.Errorf("%s/%s must not stop: %v stored=%q", c.code, c.certainty, err, imgs.rows[id-1].RestrictionCode)
		}
	}
}

// 金額を相談中でも写真を足せる。探し直しはしないが、確認済みになった項目は、次の1手から両方の交渉係に渡る。
func TestAddPhotos_WhileNegotiating(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	an, items, _, upload, itemID := setupAddPhotos(t, &fakeAI{pse: true})
	d := items.rows[itemID]
	d.NegotiatingCount = 2 // 2人と金額を相談中（まとまった人はいない）
	items.rows[itemID] = d

	// 交渉は、同じ出品を読む（交渉係は、毎回の1手で出品の項目を読み直す）
	agents := &viewAgents{}
	intents := &memIntents{rows: map[uint64]domain.Intent{2: {ID: 2, MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced}}}
	negs := &memNegs{n: domain.Negotiation{ID: 9, ItemID: itemID, IntentID: 2, BuyerID: 100, SellerID: 1, Status: domain.NegRunning, MaxRounds: 4, NextTurn: domain.SideBuyer}}
	neg := NewNegotiationUsecase(negs, items, intents, memCategories{}, agents, time.Now)
	brandOf := func(v domain.ItemPublicView) domain.Attribute {
		for _, a := range v.Attributes {
			if a.Key == "brand" {
				return a
			}
		}
		return domain.Attribute{}
	}
	// 足す前の1手（購入者側）: ブランドは未確認として渡っている
	if err := neg.Turn(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if a := brandOf(agents.buyer[0].Item); a.Status != domain.StatusUnknown {
		t.Fatalf("before adding photos, brand should be unknown: %+v", a)
	}

	res, err := an.AddPhotos(ctx, owner, itemID, []uint64{upload(1)})
	if err != nil {
		t.Fatalf("adding photos while negotiating must be allowed: %v", err)
	}
	if !res.Analyzed || len(res.Filled) != 2 || len(res.Item.Images) != 1 || domain.ItemDisplayStatus(res.Item.Item) != domain.ItemNegotiating {
		t.Fatalf("result = %+v", res)
	}
	// 相談中は、探し直しをしない（交渉に進まなかった判定だけを消す）。確認済みになった項目は、進行中の交渉の「確かめられなかった項目」から外すために渡す
	if items.rematch != 0 || len(items.confirmed) != 2 || items.confirmed[0] != "brand" || items.confirmed[1] != domain.PSEMarkKey {
		t.Errorf("rematch=%d confirmed=%v", items.rematch, items.confirmed)
	}

	// 次の1手（出品者側）と、その次の1手（購入者側）には、確認済みのブランドが渡る。出品者側の答えにも使える（KnownValues）
	if err := neg.Turn(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if a := brandOf(agents.seller[0].Item); a.Status != domain.StatusObserved || *a.Value != "Anker" {
		t.Errorf("seller agent must see the confirmed brand on its next turn: %+v", a)
	}
	if err := neg.Turn(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if a := brandOf(agents.buyer[1].Item); a.Status != domain.StatusObserved || *a.Value != "Anker" {
		t.Errorf("buyer agent must see the confirmed brand on its next turn: %+v", a)
	}

	// 1人でも金額がまとまったあと（その人の購入を待っている間）は足せない。写真も増えない
	d = items.rows[itemID]
	d.NegotiatingCount, d.MatchedCount = 1, 1
	items.rows[itemID] = d
	if _, err := an.AddPhotos(ctx, owner, itemID, []uint64{upload(1)}); codeOf(err) != "negotiating" || kindOf(err) != domain.KindConflict {
		t.Errorf("agreed: %v", err)
	}
	if len(items.rows[itemID].Images) != 1 {
		t.Errorf("no photo may be added after the agreement: %d", len(items.rows[itemID].Images))
	}
}

// viewAgents は、交渉係に渡された情報を覚えておく（金額は決まった手を返す）。
type viewAgents struct {
	buyer  []domain.BuyerView
	seller []domain.SellerView
}

func (v *viewAgents) BuyerMove(_ context.Context, b domain.BuyerView) (domain.Move, string, error) {
	v.buyer = append(v.buyer, b)
	if len(v.buyer) == 1 {
		return domain.Move{Action: domain.ActOffer, Price: 4000, Message: okMsg}, "b", nil
	}
	return domain.Move{Action: domain.ActCounter, Price: 4500, Message: okMsg}, "b", nil
}
func (v *viewAgents) SellerMove(_ context.Context, s domain.SellerView) (domain.Move, string, error) {
	v.seller = append(v.seller, s)
	return domain.Move{Action: domain.ActCounter, Price: 6000, Message: okMsg}, "s", nil
}
