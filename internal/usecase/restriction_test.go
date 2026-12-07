package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// restrictionOf は、エラーの本文に入っている判定（restriction）を取り出す。
func restrictionOf(err error) domain.Restriction {
	var de *domain.Error
	if errors.As(err, &de) {
		r, _ := de.Fields["restriction"].(domain.Restriction)
		return r
	}
	return domain.Restriction{}
}

func setupRestriction(t *testing.T, ai *fakeAI) (*AnalyzeUsecase, *ItemUsecase, *memItems, *memImages, func() uint64) {
	t.Helper()
	items, imgs, st := &memItems{rows: map[uint64]domain.ItemDetail{}}, &memImages{}, &memStorage{files: map[string][]byte{}}
	up := NewImageUsecase(imgs, st)
	upload := func() uint64 {
		res, err := up.Upload(context.Background(), domain.User{ID: 1}, domain.ImageMain, pngBytes(10, 10))
		if err != nil {
			t.Fatal(err)
		}
		return res.ID
	}
	return NewAnalyzeUsecase(imgs, st, memCategories{}, ai), NewItemUsecase(items, imgs, memCategories{}, 0, time.Now), items, imgs, upload
}

// 写真の読み取り: AI の判定と言葉の照合を合わせて段階を決める。prohibited は block のときだけ true。
func TestAnalyze_Restriction(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	cases := []struct {
		name          string
		ai, certainty string
		description   string
		level         domain.RestrictionLevel
		code          domain.RestrictionCode
		prohibited    bool
	}{
		{"制限なし", "none", "clear", "", domain.LevelNone, "", false},
		{"AI がはっきり該当 → 出品できない", "medicine", "clear", "", domain.LevelBlock, "medicine", true},
		{"AI が「かもしれない」→ 決めつけずに、確かめてから出品", "medicine", "possible", "", domain.LevelConfirm, "medicine", false},
		{"AI が見落としても、説明の言葉で止まる", "none", "clear", "タバコ 1カートンです", domain.LevelBlock, "tobacco", true},
		{"返品に応じない記載", "none", "clear", "ノークレーム・ノーリターンでお願いします", domain.LevelBlock, domain.CodeNoReturnClause, true},
		{"ブランド品は確かめてから", "brand", "clear", "", domain.LevelConfirm, "brand", false},
	}
	for _, c := range cases {
		an, _, _, imgs, upload := setupRestriction(t, &fakeAI{restriction: c.ai, certainty: c.certainty})
		id := upload()
		res, err := an.Analyze(ctx, owner, []uint64{id}, c.description)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if res.Restriction.Level != c.level || res.Restriction.Code != c.code || res.Prohibited != c.prohibited {
			t.Errorf("%s: restriction = %+v prohibited = %v", c.name, res.Restriction, res.Prohibited)
		}
		// AI の判定は写真に残る（出品のとき、サーバー側でもう一度判定するため）
		want := c.ai
		if want == "none" {
			want = ""
		}
		if imgs.rows[id-1].RestrictionCode != want {
			t.Errorf("%s: stored ai code = %q, want %q", c.name, imgs.rows[id-1].RestrictionCode, want)
		}
	}
}

// 電池を内蔵する製品は出品を止めない。PSE マークを「未確認の項目」として足し、型番ラベルの写真をお願いする。
func TestBattery_NeverBlocksAndAddsPSEMark(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	an, uc, items, _, upload := setupRestriction(t, &fakeAI{restriction: "battery", certainty: "clear"})
	id := upload()
	res, err := an.Analyze(ctx, owner, []uint64{id}, "")
	if err != nil {
		t.Fatal(err)
	}
	pse := func(attrs []domain.Attribute) *domain.Attribute {
		for i := range attrs {
			if attrs[i].Key == domain.PSEMarkKey {
				return &attrs[i]
			}
		}
		return nil
	}
	if res.Prohibited || res.Restriction.Code != domain.CodeBattery || res.Restriction.Level != domain.LevelConfirm || res.Restriction.Ask == "" {
		t.Fatalf("battery analyze = %+v", res.Restriction)
	}
	if a := pse(res.Attributes); a == nil || a.Status != domain.StatusUnknown || a.Value != nil {
		t.Errorf("PSE mark should be an unconfirmed attribute: %+v", res.Attributes)
	}
	if len(res.MissingKeys) == 0 || res.MissingKeys[len(res.MissingKeys)-1] != domain.PSEMarkKey || res.PhotoHint == "" {
		t.Errorf("missing = %v hint = %q", res.MissingKeys, res.PhotoHint)
	}
	// 「確かめました」がなくても出品できる（止めない）。出品に分類が残り、PSE マークは未確認のまま
	d, err := uc.Create(ctx, owner, validInput(id))
	if err != nil {
		t.Fatalf("battery must not need confirmation: %v", err)
	}
	if d.RestrictionCode != domain.CodeBattery || d.RestrictionConfirmedAt != nil {
		t.Errorf("recorded = %q %v", d.RestrictionCode, d.RestrictionConfirmedAt)
	}
	if a := pse(d.Attributes); a == nil || a.Status != domain.StatusUnknown {
		t.Errorf("PSE mark on the item: %+v", d.Attributes)
	}
	// 出品者が PSE マークを入力すると、確認済みになる（ほかの項目を送り直しても、PSE マークは消えない）
	yes, src := "あり", domain.SourceUser
	d, err = uc.Update(ctx, owner, d.ID, UpdateItemInput{Attributes: &[]domain.Attribute{damageAttr(), {Key: domain.PSEMarkKey, Value: &yes, Source: &src}}})
	if err != nil {
		t.Fatal(err)
	}
	if a := pse(d.Attributes); a == nil || a.Status != domain.StatusUserConfirmed || *a.Value != "あり" {
		t.Errorf("confirmed PSE mark: %+v", d.Attributes)
	}
	d, _ = uc.Update(ctx, owner, d.ID, UpdateItemInput{Attributes: &[]domain.Attribute{damageAttr()}})
	if a := pse(d.Attributes); a == nil {
		t.Errorf("PSE mark must stay on a battery item: %+v", d.Attributes)
	}
	_ = items
}

// POST /items: サーバー側でもう一度判定する（言葉の照合 ＋ 読み取りのときの AI の判定）。
func TestItemCreate_Restriction(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}

	// 読み取りで AI が「医薬品」と判定した写真は、商品名を書き換えても出品できない（画面から送られる値は信用しない）
	an, uc, items, _, upload := setupRestriction(t, &fakeAI{restriction: "medicine", certainty: "clear"})
	id := upload()
	if _, err := an.Analyze(ctx, owner, []uint64{id}, ""); err != nil {
		t.Fatal(err)
	}
	in := validInput(id)
	in.Name, in.RestrictionConfirmed = "ビタミンのタブレット", true
	_, err := uc.Create(ctx, owner, in)
	if codeOf(err) != "prohibited_item" || kindOf(err) != domain.KindUnprocessable || restrictionOf(err).Code != "medicine" || restrictionOf(err).Level != domain.LevelBlock {
		t.Fatalf("ai block: %v %+v", err, restrictionOf(err))
	}
	if len(items.rows) != 0 {
		t.Fatal("a prohibited item must not be saved")
	}

	// 読み取りを通さずに出品された場合は、言葉の照合だけ
	_, uc, items, _, upload = setupRestriction(t, &fakeAI{})
	text := func(name, desc string, confirmed bool) (domain.ItemDetail, error) {
		in := validInput(upload())
		in.Name, in.Description, in.RestrictionConfirmed = name, desc, confirmed
		return uc.Create(ctx, owner, in)
	}
	if _, err := text("風邪薬 未開封", "", true); codeOf(err) != "prohibited_item" || restrictionOf(err).Code != "medicine" {
		t.Errorf("text block: %v", err)
	}
	if _, err := text("充電ケーブル", "ノークレーム・ノーリターンでお願いします", true); codeOf(err) != "prohibited_item" || restrictionOf(err).Code != domain.CodeNoReturnClause {
		t.Errorf("no-return clause: %v", err)
	}
	// 確かめてから出品: 「確かめました」がなければ 422、あれば出品できて、分類と日時が残る
	_, err = text("グッチの財布", "", false)
	if r := restrictionOf(err); codeOf(err) != "restriction_confirm_required" || kindOf(err) != domain.KindUnprocessable || r.Code != "brand" || r.Level != domain.LevelConfirm || r.Ask == "" {
		t.Errorf("confirm required: %v %+v", err, r)
	}
	d, err := text("グッチの財布", "", true)
	if err != nil || d.RestrictionCode != "brand" || d.RestrictionConfirmedAt == nil {
		t.Fatalf("confirmed = %+v %v", d.Item, err)
	}
	// 関連はあるが禁止ではないものは、そのまま出品できる
	for _, name := range []string{"薬用せっけん", "酒器セット", "たばこケース", "チケットホルダー"} {
		if d, err := text(name, "", false); err != nil || d.RestrictionCode != "" {
			t.Errorf("%s: %v %q", name, err, d.RestrictionCode)
		}
	}

	// AI が「かもしれない」と答えた block の分類は、確かめれば出品できる
	an, uc, _, _, upload = setupRestriction(t, &fakeAI{restriction: "weapon", certainty: "possible"})
	id = upload()
	_, _ = an.Analyze(ctx, owner, []uint64{id}, "")
	if _, err := uc.Create(ctx, owner, validInput(id)); codeOf(err) != "restriction_confirm_required" || restrictionOf(err).Code != "weapon" {
		t.Errorf("downgraded block: %v", err)
	}
	in = validInput(id)
	in.RestrictionConfirmed = true
	if d, err := uc.Create(ctx, owner, in); err != nil || d.RestrictionCode != "weapon" || d.RestrictionConfirmedAt == nil {
		t.Errorf("downgraded block confirmed: %+v %v", d.Item, err)
	}
}

// PATCH /items/{id}: 商品名・説明を変えるときも判定する。打診の停止・再開だけなら見ない。
func TestItemUpdate_Restriction(t *testing.T) {
	ctx := context.Background()
	owner := domain.User{ID: 1}
	_, uc, _, _, upload := setupRestriction(t, &fakeAI{})
	d, err := uc.Create(ctx, owner, validInput(upload()))
	if err != nil {
		t.Fatal(err)
	}
	s := func(v string) *string { return &v }
	if _, err := uc.Update(ctx, owner, d.ID, UpdateItemInput{Description: s("返品不可です")}); codeOf(err) != "prohibited_item" || restrictionOf(err).Code != domain.CodeNoReturnClause {
		t.Errorf("update with no-return clause: %v", err)
	}
	if _, err := uc.Update(ctx, owner, d.ID, UpdateItemInput{Name: s("シャネルのバッグ")}); codeOf(err) != "restriction_confirm_required" {
		t.Errorf("update to a brand item: %v", err)
	}
	got, err := uc.Update(ctx, owner, d.ID, UpdateItemInput{Name: s("シャネルのバッグ"), RestrictionConfirmed: true})
	if err != nil || got.RestrictionCode != "brand" || got.RestrictionConfirmedAt == nil {
		t.Fatalf("confirmed update = %+v %v", got.Item, err)
	}
	// 同じ分類で一度確かめてあれば、説明を直すたびには求めない
	if _, err := uc.Update(ctx, owner, d.ID, UpdateItemInput{Description: s("箱と保存袋があります")}); err != nil {
		t.Errorf("already confirmed: %v", err)
	}
	off := false
	if _, err := uc.Update(ctx, owner, d.ID, UpdateItemInput{AcceptOffers: &off}); err != nil {
		t.Errorf("pausing must not be checked: %v", err)
	}
	// 制限のない名前に戻すと、記録も消える
	got, err = uc.Update(ctx, owner, d.ID, UpdateItemInput{Name: s("トートバッグ")})
	if err != nil || got.RestrictionCode != "" || got.RestrictionConfirmedAt != nil {
		t.Errorf("cleared = %+v %v", got.Item, err)
	}
}

// 探しもの: block の分類を探す登録は受け付けない。confirm の段階は使わない。
func TestIntent_Restriction(t *testing.T) {
	ctx := context.Background()
	user := domain.User{ID: 1}
	uc, intents := newIntentUC(&fakeAI{restriction: "ticket", certainty: "clear"})
	p, err := uc.Parse(ctx, user, "来月のライブに行きたい")
	if err != nil || !p.Restriction.Blocked() || p.Restriction.Code != "ticket" || p.Restriction.Label != "チケット類" {
		t.Fatalf("parse = %+v %v", p.Restriction, err)
	}
	uc, intents = newIntentUC(&fakeAI{restriction: "brand", certainty: "clear"})
	if p, _ := uc.Parse(ctx, user, "ブランドのバッグがほしい"); p.Restriction != domain.NoRestriction {
		t.Errorf("confirm level is not used for intents: %+v", p.Restriction)
	}
	in := func(text string) CreateIntentInput {
		return CreateIntentInput{Text: text, MaxPrice: 5000, Conditions: domain.IntentConditions{CategoryID: 1, DesiredCondition: domain.ConditionFair, Summary: text}}
	}
	_, err = uc.Create(ctx, user, in("ライブのチケットを2枚探しています"))
	if r := restrictionOf(err); codeOf(err) != "prohibited_intent" || kindOf(err) != domain.KindUnprocessable || r.Code != "ticket" || r.Level != domain.LevelBlock {
		t.Fatalf("ticket intent: %v %+v", err, r)
	}
	if len(intents.rows) != 0 {
		t.Fatal("a prohibited intent must not be saved")
	}
	// 関連はあるが禁止ではないもの・確かめてから出品の分類・出品だけの分類は、探せる
	var created domain.Intent
	for _, text := range []string{"チケットホルダーがほしい", "たばこケースを探しています", "シャネルの香水", "モバイルバッテリーならなんでも", "返品不可でもよいので安いイヤホン"} {
		if created, err = uc.Create(ctx, user, in(text)); err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}
	// 変更でも断る。停止・再開だけなら見ない
	bad := "日本酒を探しています"
	if _, err := uc.Update(ctx, user, created.ID, UpdateIntentInput{Text: &bad}); codeOf(err) != "prohibited_intent" || restrictionOf(err).Code != "alcohol" {
		t.Errorf("update: %v", err)
	}
	paused := true
	if _, err := uc.Update(ctx, user, created.ID, UpdateIntentInput{Paused: &paused}); err != nil {
		t.Errorf("pause: %v", err)
	}
}

// デモ用のデータ（/internal/seed、/internal/sample）は、出品禁止物のルールに引っかからない。
func TestDemoDataPassesRestrictions(t *testing.T) {
	var seed seedData
	if err := json.Unmarshal(demoSeedJSON, &seed); err != nil {
		t.Fatal(err)
	}
	for _, it := range seed.Items {
		if r := domain.Decide("", "", domain.CheckText(it.Name, it.Description)); r.Blocked() {
			t.Errorf("seed item %q is blocked: %+v", it.Name, r)
		}
	}
	for _, in := range seed.Intents {
		if err := checkIntentRestriction(in.Text, domain.IntentConditions{Summary: in.Summary, Required: in.Required, Preferred: in.Preferred}); err != nil {
			t.Errorf("seed intent %q is blocked: %v", in.Text, err)
		}
	}
	// 見本（/internal/sample）は、ふつうの出品・登録と同じ処理を通る。「確かめました」も求められないこと
	var sample sampleData
	if err := json.Unmarshal(sampleUserJSON, &sample); err != nil {
		t.Fatal(err)
	}
	for _, it := range sample.Items {
		if r := domain.Decide("", "", domain.CheckText(it.Name, it.Description)); r.Blocked() || r.NeedsConfirmation() {
			t.Errorf("sample item %q trips the rules: %+v", it.Name, r)
		}
	}
	for _, in := range sample.Intents {
		if err := checkIntentRestriction(in.Text, domain.IntentConditions{}); err != nil {
			t.Errorf("sample intent %q is blocked: %v", in.Text, err)
		}
	}
}
