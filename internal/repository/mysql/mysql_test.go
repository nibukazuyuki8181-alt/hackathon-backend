package mysql

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// testDB は、TEST_DB_HOST が設定されているときだけ本物の MySQL でテストする。
// ローカル: docker compose up -d db のあと TEST_DB_HOST=127.0.0.1:3306 go test ./...
func testDB(t *testing.T) *sql.DB {
	t.Helper()
	host := os.Getenv("TEST_DB_HOST")
	if host == "" {
		t.Skip("TEST_DB_HOST が未設定なので DB のテストを飛ばす")
	}
	o := Options{User: "root", Password: os.Getenv("TEST_DB_PASSWORD"), Name: "hackathon_test", Host: host}
	admin, err := sql.Open("mysql", Options{User: o.User, Password: o.Password, Host: host}.DSN(false))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	for _, q := range []string{"DROP DATABASE IF EXISTS hackathon_test", "CREATE DATABASE hackathon_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"} {
		if _, err := admin.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(o); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(o); err != nil { // 2回目は何もしない
		t.Fatalf("second migrate: %v", err)
	}
	db, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMigrate_SeedsCategories(t *testing.T) {
	db := testDB(t)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM categories`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 126 {
		t.Errorf("categories = %d, want 126", n)
	}
}

func TestUserRepository(t *testing.T) {
	db := testDB(t)
	r := NewUserRepository(db)
	ctx := context.Background()

	if _, err := r.FindByFirebaseUID(ctx, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	u, err := r.Create(ctx, domain.User{FirebaseUID: "u1", Email: "a@example.com", DisplayName: "たろう", Role: domain.RoleUser, IsDemo: true})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == 0 || u.DisplayName != "たろう" || !u.IsDemo || u.CreatedAt.IsZero() {
		t.Errorf("created = %+v", u)
	}
	if _, err := r.Create(ctx, domain.User{FirebaseUID: "u1", Email: "b@example.com", DisplayName: "x", Role: domain.RoleUser}); !errors.Is(err, domain.ErrDuplicate) {
		t.Errorf("duplicate err = %v", err)
	}
	got, err := r.FindByFirebaseUID(ctx, "u1")
	if err != nil || got.ID != u.ID || got.Email != "a@example.com" {
		t.Errorf("found = %+v, %v", got, err)
	}
	other, _ := r.Create(ctx, domain.User{FirebaseUID: "u2", Email: "c@example.com", DisplayName: "y", Role: domain.RoleUser})
	if err := r.SetDemo(ctx, other.ID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.FindByFirebaseUID(ctx, "u2"); !got.IsDemo {
		t.Errorf("SetDemo did not set is_demo")
	}
	if got, err := r.FindByEmail(ctx, "c@example.com"); err != nil || got.ID != other.ID {
		t.Errorf("FindByEmail = %+v, %v", got, err)
	}
}

func TestCategoryAndImageRepository(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	cats, err := NewCategoryRepository(db).List(ctx)
	if err != nil || len(cats) != 126 || cats[0].Name != "家電・スマホ・カメラ" || cats[0].Leaf {
		t.Fatalf("categories = %+v, %v", cats, err)
	}
	var charger domain.Category
	for _, c := range cats {
		if c.ID == 106 {
			charger = c
		}
	}
	if charger.Name != "家電・スマホ・カメラ > スマホ周辺機器・充電器 > 充電器" || !charger.Leaf || !charger.PromptLabelPhoto ||
		strings.Join(charger.AttributeKeys, ",") != "brand,model,max_output_w,ports" {
		t.Errorf("charger = %+v", charger)
	}
	if got := domain.SelfAndDescendants(cats, 105); len(got) != 5 {
		t.Errorf("descendants of 105 = %v", got)
	}

	users := NewUserRepository(db)
	a, _ := users.Create(ctx, domain.User{FirebaseUID: "a", Email: "a@x", DisplayName: "a", Role: domain.RoleUser})
	b, _ := users.Create(ctx, domain.User{FirebaseUID: "b", Email: "b@x", DisplayName: "b", Role: domain.RoleUser})
	r := NewItemImageRepository(db)
	i1, err := r.Create(ctx, domain.ItemImage{OwnerID: a.ID, ObjectName: "x/1.jpg", Kind: domain.ImageMain})
	if err != nil {
		t.Fatal(err)
	}
	i2, _ := r.Create(ctx, domain.ItemImage{OwnerID: a.ID, ObjectName: "x/2.jpg", Kind: domain.ImageLabel, SortOrder: 1})
	got, err := r.FindOwned(ctx, a.ID, []uint64{i2.ID, i1.ID})
	if err != nil || len(got) != 2 || got[0].ID != i2.ID || got[0].Kind != domain.ImageLabel || got[1].ItemID != nil {
		t.Errorf("FindOwned = %+v, %v", got, err)
	}
	if _, err := r.FindOwned(ctx, b.ID, []uint64{i1.ID}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("other user's image: err = %v, want ErrNotFound", err)
	}
}

func TestItemRepository(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewUserRepository(db)
	owner, _ := users.Create(ctx, domain.User{FirebaseUID: "o", Email: "o@x", DisplayName: "o", Role: domain.RoleUser})
	imgs := NewItemImageRepository(db)
	i1, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: owner.ID, ObjectName: "a.jpg", Kind: domain.ImageMain})
	i2, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: owner.ID, ObjectName: "b.jpg", Kind: domain.ImageLabel})
	r := NewItemRepository(db)
	v := "Anker"
	src := domain.SourcePhoto
	minPrice := uint32(5000)
	it, err := r.Create(ctx, domain.Item{OwnerID: owner.ID, CategoryID: 106, Name: "充電器", Condition: domain.ConditionGood,
		MinPrice: &minPrice, NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true},
		[]domain.Attribute{{Key: "brand", Value: &v, Status: domain.StatusObserved, Source: &src}, {Key: "model", Status: domain.StatusUnknown}},
		[]uint64{i2.ID, i1.ID})
	if err != nil {
		t.Fatal(err)
	}
	// 同じ写真は2回使えない
	if _, err := r.Create(ctx, domain.Item{OwnerID: owner.ID, CategoryID: 106, Name: "x", Condition: domain.ConditionGood,
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive}, nil, []uint64{i1.ID}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("reuse image: err = %v", err)
	}

	d, err := r.FindDetail(ctx, it.ID)
	if err != nil || d.Name != "充電器" || d.MinPrice == nil || *d.MinPrice != 5000 || len(d.Attributes) != 2 || *d.Attributes[0].Value != "Anker" || d.Attributes[1].Value != nil {
		t.Fatalf("detail = %+v, %v", d, err)
	}
	if len(d.Images) != 2 || d.Images[0].ID != i2.ID || d.NegotiationID != nil {
		t.Errorf("images = %+v", d.Images)
	}
	var jobs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = 'research_item' AND ref_id = ?`, it.ID).Scan(&jobs)
	if jobs != 1 { // 出品すると、まず下調べ（終わったらマッチング）
		t.Errorf("research jobs = %d, want 1", jobs)
	}
	// 下調べの保存と、同じカテゴリ・同じ名前での使い回し
	if err := r.SetKnowledge(ctx, it.ID, "・調べたこと"); err != nil {
		t.Fatal(err)
	}
	if k, ok, _ := r.CachedKnowledge(ctx, it.CategoryID, it.Name, time.Now().Add(-time.Hour)); !ok || k != "・調べたこと" {
		t.Errorf("cached = %q %v", k, ok)
	}
	if _, ok, _ := r.CachedKnowledge(ctx, it.CategoryID, "別の名前", time.Now().Add(-time.Hour)); ok {
		t.Error("other name should not hit the cache")
	}
	if d2, _ := r.FindDetail(ctx, it.ID); d2.Knowledge != "・調べたこと" {
		t.Errorf("knowledge = %q", d2.Knowledge)
	}

	list, err := r.ListByOwner(ctx, owner.ID)
	if err != nil || len(list) != 1 || list[0].MainImage == nil || list[0].MainImage.ID != i2.ID {
		t.Errorf("list = %+v, %v", list, err)
	}

	price := uint32(6000)
	if err := r.Update(ctx, it.ID, d.Version, domain.ItemChanges{MinPrice: &price}, true); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(ctx, it.ID, d.Version, domain.ItemChanges{MinPrice: &price}, false); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("stale version: err = %v", err)
	}
	if err := r.Update(ctx, it.ID, d.Version+1, domain.ItemChanges{ClearMinPrice: true}, false); err != nil {
		t.Fatal(err)
	}
	if d2, _ := r.FindDetail(ctx, it.ID); d2.MinPrice != nil {
		t.Errorf("min_price should be cleared: %v", *d2.MinPrice)
	}
	if n, _ := r.CountCreatedSince(ctx, owner.ID, time.Now().Add(-time.Hour)); n != 1 {
		t.Errorf("count = %d", n)
	}

	if err := r.Delete(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.ListByOwner(ctx, owner.ID); len(list) != 0 {
		t.Errorf("deleted item still listed")
	}
}

func TestIntentRepository(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	u, _ := NewUserRepository(db).Create(ctx, domain.User{FirebaseUID: "b", Email: "b@x", DisplayName: "b", Role: domain.RoleUser})
	r := NewIntentRepository(db)
	in, err := r.Create(ctx, domain.Intent{UserID: u.ID, OriginalText: "65Wの充電器", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced, Status: domain.IntentActive,
		Conditions: domain.IntentConditions{CategoryID: 105, Required: []domain.Criterion{{Key: "max_output_w", Op: domain.OpGte, Value: "65"}}, DesiredCondition: domain.ConditionFair, Summary: "65W以上"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Find(ctx, in.ID)
	if err != nil || got.OriginalText != "65Wの充電器" || len(got.Conditions.Required) != 1 || got.Conditions.Required[0].Op != domain.OpGte ||
		got.Conditions.Preferred == nil || got.Conditions.Summary != "65W以上" || got.NegotiationID != nil {
		t.Fatalf("find = %+v, %v", got, err)
	}
	paused := true
	if err := r.Update(ctx, in.ID, domain.IntentChanges{Paused: &paused}, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Find(ctx, in.ID); got.Status != domain.IntentPaused {
		t.Errorf("status = %s", got.Status)
	}
	var jobs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = 'match_intent' AND ref_id = ?`, in.ID).Scan(&jobs)
	if jobs != 1 {
		t.Errorf("jobs = %d", jobs)
	}
	if list, _ := r.ListByUser(ctx, u.ID); len(list) != 1 {
		t.Errorf("list = %d", len(list))
	}
	if err := r.Delete(ctx, in.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.ListByUser(ctx, u.ID); len(list) != 0 {
		t.Errorf("deleted intent still listed")
	}
}

func TestJobsAndStartNegotiation(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewUserRepository(db)
	seller, _ := users.Create(ctx, domain.User{FirebaseUID: "s", Email: "s@x", DisplayName: "s", Role: domain.RoleUser})
	buyer, _ := users.Create(ctx, domain.User{FirebaseUID: "b", Email: "b@x", DisplayName: "b", Role: domain.RoleUser})
	imgs := NewItemImageRepository(db)
	img, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: seller.ID, ObjectName: "a.jpg", Kind: domain.ImageMain})
	it, err := NewItemRepository(db).Create(ctx, domain.Item{OwnerID: seller.ID, CategoryID: 106, Name: "充電器", Condition: domain.ConditionGood,
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	if err != nil {
		t.Fatal(err)
	}
	in, err := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: buyer.ID, OriginalText: "充電器", MaxPrice: 7000,
		NegotiationStyle: domain.StyleBalanced, Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	if err != nil {
		t.Fatal(err)
	}

	// jobs: 出品と探しもので2件積まれている。種類を絞って取り出せる。二重には取り出さない
	jobs := NewJobRepository(db)
	j1, ok, err := jobs.Claim(ctx, []domain.JobType{domain.JobResearchItem}, time.Minute)
	if err != nil || !ok || j1.Type != domain.JobResearchItem || j1.RefID != it.ID {
		t.Fatalf("claim = %+v %v %v", j1, ok, err)
	}
	if _, ok, _ := jobs.Claim(ctx, []domain.JobType{domain.JobResearchItem}, time.Minute); ok {
		t.Error("claimed the same job twice")
	}
	if err := jobs.Postpone(ctx, j1.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := jobs.Claim(ctx, []domain.JobType{domain.JobMatchItem}, time.Minute); ok {
		t.Error("postponed job should wait")
	}

	m := NewMatchRepository(db)
	cands, err := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: seller.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10)
	if err != nil || len(cands) != 1 || cands[0].ID != in.ID {
		t.Fatalf("candidates = %+v, %v", cands, err)
	}
	if own, _ := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: buyer.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10); len(own) != 0 {
		t.Error("own intent should not be a candidate")
	}
	items, err := m.CandidateItems(ctx, in, []uint32{105, 106, 107, 108, 109}, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("candidate items = %d, %v", len(items), err)
	}
	matchID, err := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchYes, UnconfirmedKeys: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}}); again != matchID {
		t.Error("duplicate match should return the same id")
	}
	if c, _ := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: seller.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10); len(c) != 0 {
		t.Error("judged pair should not be a candidate again")
	}

	negID, ok, err := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4)
	if err != nil || !ok || negID == 0 {
		t.Fatalf("start = %d %v %v", negID, ok, err)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, it.ID); d.Status != domain.ItemNegotiating || d.NegotiationID == nil {
		t.Errorf("item = %s %v", d.Status, d.NegotiationID)
	}
	if got, _ := NewIntentRepository(db).Find(ctx, in.ID); got.Status != domain.IntentNegotiating || got.NegotiationID == nil {
		t.Errorf("intent = %s", got.Status)
	}
	if _, ok, _ := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4); ok {
		t.Error("should not start twice")
	}
	if n, _ := m.CountRunningNegotiations(ctx); n != 1 {
		t.Errorf("running = %d", n)
	}
	if j, ok, _ := jobs.Claim(ctx, []domain.JobType{domain.JobNegotiateTurn}, time.Minute); !ok || j.RefID != negID {
		t.Errorf("negotiate job = %+v %v", j, ok)
	}
}

func TestNegotiationRecordAndRelease(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewUserRepository(db)
	seller, _ := users.Create(ctx, domain.User{FirebaseUID: "s2", Email: "s@x", DisplayName: "s", Role: domain.RoleUser})
	buyer, _ := users.Create(ctx, domain.User{FirebaseUID: "b2", Email: "b@x", DisplayName: "b", Role: domain.RoleUser})
	img, _ := NewItemImageRepository(db).Create(ctx, domain.ItemImage{OwnerID: seller.ID, ObjectName: "a.jpg", Kind: domain.ImageMain})
	it, _ := NewItemRepository(db).Create(ctx, domain.Item{OwnerID: seller.ID, CategoryID: 106, Name: "x", Condition: domain.ConditionGood,
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	in, _ := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: buyer.ID, OriginalText: "x", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	m := NewMatchRepository(db)
	matchID, _ := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchYes, UnconfirmedKeys: []string{}})
	negID, ok, err := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4)
	if err != nil || !ok {
		t.Fatal(err)
	}
	r := NewNegotiationRepository(db)
	mv := domain.Move{Action: domain.ActOffer, Price: 4500, Message: "よろしく", Reason: "秘密"}
	if err := r.Record(ctx, negID, domain.SideBuyer, mv, "b.v1", domain.Outcome{Status: domain.NegRunning, NextTurn: domain.SideSeller}, nil); err != nil {
		t.Fatal(err)
	}
	// 手番が違う記録は弾く（二重実行の防止）
	if err := r.Record(ctx, negID, domain.SideBuyer, mv, "b.v1", domain.Outcome{Status: domain.NegRunning, NextTurn: domain.SideSeller}, nil); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("wrong turn: %v", err)
	}
	n, err := r.Find(ctx, negID)
	if err != nil || len(n.Messages) != 1 || n.Messages[0].Move.Price != 4500 || n.NextTurn != domain.SideSeller || n.IntentID != in.ID {
		t.Fatalf("find = %+v, %v", n, err)
	}
	if err := r.Fail(ctx, negID, "test"); err != nil {
		t.Fatal(err)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, it.ID); d.Status != domain.ItemActive {
		t.Errorf("item should be active again: %s", d.Status)
	}
	if got, _ := NewIntentRepository(db).Find(ctx, in.ID); got.Status != domain.IntentActive {
		t.Errorf("intent should be active again: %s", got.Status)
	}
	var closed string
	_ = db.QueryRow(`SELECT status FROM matches WHERE id = ?`, matchID).Scan(&closed)
	if closed != "closed" {
		t.Errorf("match = %s", closed)
	}
	if list, _ := r.ListByUser(ctx, buyer.ID, 10); len(list) != 1 || list[0].Status != domain.NegFailed {
		t.Errorf("list = %+v", list)
	}
}

// agreedNegotiation は、まとまった（agreed）交渉を1つ作る。
func agreedNegotiation(t *testing.T, db *sql.DB, suffix string) (negID, itemID, intentID, sellerID, buyerID uint64) {
	t.Helper()
	ctx := context.Background()
	users := NewUserRepository(db)
	seller, _ := users.Create(ctx, domain.User{FirebaseUID: "s" + suffix, Email: "s@x", DisplayName: "売る人", Role: domain.RoleUser})
	buyer, _ := users.Create(ctx, domain.User{FirebaseUID: "b" + suffix, Email: "b@x", DisplayName: "買う人", Role: domain.RoleUser})
	img, _ := NewItemImageRepository(db).Create(ctx, domain.ItemImage{OwnerID: seller.ID, ObjectName: "a" + suffix + ".jpg", Kind: domain.ImageMain})
	it, _ := NewItemRepository(db).Create(ctx, domain.Item{OwnerID: seller.ID, CategoryID: 106, Name: "充電器", Condition: domain.ConditionGood,
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	in, _ := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: buyer.ID, OriginalText: "x", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	m := NewMatchRepository(db)
	matchID, _ := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchPossible, UnconfirmedKeys: []string{"大きさ"}})
	negID, _, err := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4)
	if err != nil {
		t.Fatal(err)
	}
	p := uint32(5700)
	exp := time.Now().Add(time.Hour)
	if err := NewNegotiationRepository(db).Record(ctx, negID, domain.SideBuyer, domain.Move{Action: domain.ActAccept, Price: 5700, Message: "ok"}, "v1",
		domain.Outcome{Status: domain.NegAgreed, Round: 1, Agreed: &p}, &exp); err != nil {
		t.Fatal(err)
	}
	return negID, it.ID, in.ID, seller.ID, buyer.ID
}

func TestReview_ApproveMakesOneOrder(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, itemID, intentID, sellerID, buyerID := agreedNegotiation(t, db, "1")
	r := NewReviewRepository(db)
	if res, err := r.Approve(ctx, negID, domain.SideBuyer); err != nil || res.Completed {
		t.Fatalf("buyer approve = %+v %v", res, err)
	}
	b, s, unconfirmed, _ := r.Approvals(ctx, negID)
	if !b || s || len(unconfirmed) != 1 || unconfirmed[0] != "大きさ" {
		t.Errorf("approvals = %v %v %v", b, s, unconfirmed)
	}
	res, err := r.Approve(ctx, negID, domain.SideSeller)
	if err != nil || !res.Completed || res.OrderID == 0 {
		t.Fatalf("seller approve = %+v %v", res, err)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, itemID); d.Status != domain.ItemSold || d.AcceptOffers {
		t.Errorf("item = %s %v", d.Status, d.AcceptOffers)
	}
	if in, _ := NewIntentRepository(db).Find(ctx, intentID); in.Status != domain.IntentFulfilled {
		t.Errorf("intent = %s", in.Status)
	}
	if _, err := r.Approve(ctx, negID, domain.SideSeller); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("approve after completed: %v", err)
	}
	orders, err := r.ListOrders(ctx, buyerID)
	if err != nil || len(orders) != 1 || orders[0].Price != 5700 || orders[0].ConversationID == 0 || orders[0].ItemName != "充電器" {
		t.Fatalf("orders = %+v %v", orders, err)
	}
	if err := r.Ship(ctx, orders[0].ID, buyerID); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("buyer cannot ship: %v", err)
	}
	if err := r.Ship(ctx, orders[0].ID, sellerID); err != nil {
		t.Fatal(err)
	}
	users := NewUserRepository(db)
	if n, _ := users.CompletedTrades(ctx, sellerID); n != 1 {
		t.Errorf("trades = %d", n)
	}
	bio := "ガジェット好き"
	avatar := "avatars/1/x.jpg"
	if err := users.UpdateProfile(ctx, sellerID, nil, &bio, &avatar); err != nil {
		t.Fatal(err)
	}
	if u, _ := users.FindByID(ctx, sellerID); u.Bio != bio || u.AvatarName != avatar || u.DisplayName != "売る人" {
		t.Errorf("profile = %+v", u)
	}
}

func TestReview_DeclineAndExpireRelease(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	r := NewReviewRepository(db)
	negID, itemID, intentID, _, _ := agreedNegotiation(t, db, "2")
	if err := r.Decline(ctx, negID); err != nil {
		t.Fatal(err)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, itemID); d.Status != domain.ItemActive {
		t.Errorf("item = %s", d.Status)
	}
	if in, _ := NewIntentRepository(db).Find(ctx, intentID); in.Status != domain.IntentActive {
		t.Errorf("intent = %s", in.Status)
	}
	if err := r.Decline(ctx, negID); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("decline twice: %v", err)
	}

	neg2, item2, _, _, _ := agreedNegotiation(t, db, "3")
	if ok, _ := r.Expire(ctx, neg2, time.Now()); ok {
		t.Error("should not expire before the deadline")
	}
	if ok, err := r.Expire(ctx, neg2, time.Now().Add(2*time.Hour)); err != nil || !ok {
		t.Fatalf("expire = %v %v", ok, err)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, item2); d.Status != domain.ItemActive {
		t.Errorf("item after expire = %s", d.Status)
	}
}

func TestRedoAndConversation(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, "4")
	r := NewNegotiationRepository(db)
	target := uint32(6200)
	if err := r.Redo(ctx, negID, domain.SideSeller, domain.Instruction{TargetPrice: &target, Note: "状態が良いので高めに"}); err != nil {
		t.Fatal(err)
	}
	n, _ := r.Find(ctx, negID)
	if n.Status != domain.NegRunning || n.NextTurn != domain.SideSeller || n.MaxRounds != 6 || n.AgreedPrice != nil {
		t.Errorf("after redo = %+v", n)
	}
	for _, m := range n.Messages {
		if m.Move.Action == "instruct" {
			t.Error("instruction must not appear in the shared history")
		}
	}
	in, _ := r.LatestInstruction(ctx, negID, domain.SideSeller)
	if in == nil || *in.TargetPrice != 6200 || in.Note != "状態が良いので高めに" {
		t.Errorf("instruction = %+v", in)
	}
	if other, _ := r.LatestInstruction(ctx, negID, domain.SideBuyer); other != nil {
		t.Error("buyer must not see the seller's instruction")
	}
	if b, s, _ := r.RedoUsed(ctx, negID); b || !s {
		t.Errorf("used = %v %v", b, s)
	}

	// 成立させて、会話を確かめる
	p := uint32(6000)
	exp := time.Now().Add(time.Hour)
	_ = r.Record(ctx, negID, domain.SideSeller, domain.Move{Action: domain.ActAccept, Price: 6000, Message: "ok"}, "v1", domain.Outcome{Status: domain.NegAgreed, Round: 2, Agreed: &p}, &exp)
	if err := r.Redo(ctx, negID, domain.SideSeller, domain.Instruction{}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("second redo: %v", err)
	}
	// 金額がまとまった時点で会話ができている（取引の成立前）
	cr := NewConversationRepository(db)
	before, err := cr.ListByUser(ctx, sellerID)
	if err != nil || len(before) != 1 || before[0].OrderID != 0 || before[0].NegotiationID != negID || !before[0].Open() {
		t.Fatalf("conversation before order = %+v %v", before, err)
	}
	rv := NewReviewRepository(db)
	_, _ = rv.Approve(ctx, negID, domain.SideBuyer)
	if res, err := rv.Approve(ctx, negID, domain.SideSeller); err != nil || !res.Completed {
		t.Fatalf("approve = %+v %v", res, err)
	}
	list, err := cr.ListByUser(ctx, buyerID)
	if err != nil || len(list) != 1 || list[0].ID != before[0].ID || list[0].OrderID == 0 || list[0].Last != nil || list[0].ItemName != "充電器" {
		t.Fatalf("conversations = %+v %v", list, err)
	}
	m1, _ := cr.Send(ctx, domain.Message{ConversationID: list[0].ID, SenderID: buyerID, Body: "よろしくお願いします"})
	_, _ = cr.Send(ctx, domain.Message{ConversationID: list[0].ID, SenderID: sellerID, Body: "明日発送します"})
	ms, _ := cr.Messages(ctx, list[0].ID, m1.ID, 10)
	if len(ms) != 1 || ms[0].Body != "明日発送します" {
		t.Errorf("after = %+v", ms)
	}
	if c, _ := cr.Find(ctx, list[0].ID); c.Last == nil || c.Last.Body != "明日発送します" {
		t.Errorf("last = %+v", c.Last)
	}
}

func TestNotificationsAlongTheFlow(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, "5")
	types := func(uid uint64) []string {
		rows, _ := db.Query(`SELECT type FROM notifications WHERE user_id = ? ORDER BY id`, uid)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	if got := types(sellerID); len(got) != 2 || got[0] != "buyer_found" || got[1] != "agreed" {
		t.Errorf("seller = %v", got)
	}
	if got := types(buyerID); len(got) != 2 || got[0] != "item_found" || got[1] != "agreed" {
		t.Errorf("buyer = %v", got)
	}
	r := NewReviewRepository(db)
	_, _ = r.Approve(ctx, negID, domain.SideBuyer)
	_, _ = r.Approve(ctx, negID, domain.SideSeller)
	orders, _ := r.ListOrders(ctx, buyerID)
	_ = r.Ship(ctx, orders[0].ID, sellerID)
	if got := types(buyerID); got[len(got)-2] != "completed" || got[len(got)-1] != "shipped" {
		t.Errorf("buyer after ship = %v", got)
	}
	var emailJobs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = 'send_email'`).Scan(&emailJobs)
	if emailJobs != 7 { // buyer_found, item_found, agreed×2, completed×2, shipped
		t.Errorf("email jobs = %d", emailJobs)
	}
	nr := NewNotificationRepository(db)
	if n, _ := nr.Unread(ctx, buyerID); n != 4 {
		t.Errorf("unread = %d", n)
	}
	_ = nr.MarkAllRead(ctx, buyerID)
	if n, _ := nr.Unread(ctx, buyerID); n != 0 {
		t.Errorf("unread after read = %d", n)
	}
}

func TestConversationClosesAndJudgementsAreForgotten(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, itemID, intentID, sellerID, buyerID := agreedNegotiation(t, db, "8")
	cr := NewConversationRepository(db)
	if err := NewReviewRepository(db).Decline(ctx, negID); err != nil {
		t.Fatal(err)
	}
	list, _ := cr.ListByUser(ctx, buyerID)
	if len(list) != 1 || list[0].Open() || list[0].OrderID != 0 {
		t.Fatalf("declined conversation should be read-only: %+v", list)
	}

	// 交渉に進まなかった判定（不一致）は、条件を変えると消えて、判定し直せる
	img, _ := NewItemImageRepository(db).Create(ctx, domain.ItemImage{OwnerID: sellerID, ObjectName: "z.jpg", Kind: domain.ImageMain})
	other, _ := NewItemRepository(db).Create(ctx, domain.Item{OwnerID: sellerID, CategoryID: 106, Name: "別の充電器", Condition: domain.ConditionGood,
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	m := NewMatchRepository(db)
	if _, err := m.SaveMatch(ctx, other.ID, intentID, domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}}); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM matches WHERE purchase_intent_id = ?`, intentID).Scan(&n)
		return
	}
	if count() != 2 {
		t.Fatalf("matches = %d", count())
	}
	price := uint32(8000)
	if err := NewIntentRepository(db).Update(ctx, intentID, domain.IntentChanges{MaxPrice: &price}, true); err != nil {
		t.Fatal(err)
	}
	if count() != 1 { // 交渉した組み合わせだけ残る
		t.Errorf("matches after change = %d", count())
	}
	_ = itemID
}

func TestDraftsAndTodos(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, "9")
	r := NewDraftRepository(db)
	d, err := r.Create(ctx, sellerID, []byte(`{"name":"充電器","photos":[{"image_id":"5","kind":"main"}]}`))
	if err != nil || d.Fields().Name != "充電器" || len(d.ImageIDs()) != 1 {
		t.Fatalf("create = %+v %v", d, err)
	}
	if _, err := r.Find(ctx, d.ID, buyerID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("other user's draft: %v", err)
	}
	if _, err := r.Update(ctx, d.ID, buyerID, []byte(`{}`)); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("other user's update: %v", err)
	}
	if d2, err := r.Update(ctx, d.ID, sellerID, []byte(`{"name":"65W 充電器"}`)); err != nil || d2.Fields().Name != "65W 充電器" {
		t.Errorf("update = %+v %v", d2, err)
	}

	// 売り手: 承認待ち（交渉）と下書き。買い手: 承認待ちだけ
	todos, err := r.Todos(ctx, sellerID)
	kinds := map[domain.TodoKind]uint64{}
	for _, x := range todos {
		kinds[x.Kind] = x.RefID
	}
	if err != nil || len(todos) != 2 || kinds[domain.TodoApprove] != negID || kinds[domain.TodoDraft] != d.ID {
		t.Fatalf("seller todos = %+v %v", todos, err)
	}
	if bt, _ := r.Todos(ctx, buyerID); len(bt) != 1 || bt[0].Kind != domain.TodoApprove || bt[0].Deadline == nil {
		t.Errorf("buyer todos = %+v", bt)
	}
	// 両方が承認すると、売り手のやることは「発送」になる
	rv := NewReviewRepository(db)
	_, _ = rv.Approve(ctx, negID, domain.SideBuyer)
	if bt, _ := r.Todos(ctx, buyerID); len(bt) != 0 {
		t.Errorf("buyer after approve = %+v", bt)
	}
	_, _ = rv.Approve(ctx, negID, domain.SideSeller)
	// 売り手: 発送・下書き（評価は受け取りのあと）
	st, _ := r.Todos(ctx, sellerID)
	got := map[domain.TodoKind]bool{}
	for _, x := range st {
		got[x.Kind] = true
	}
	if len(st) != 2 || !got[domain.TodoShip] || !got[domain.TodoDraft] {
		t.Errorf("seller after order = %+v", st)
	}
	o, err := rv.FindOrderByNegotiation(ctx, negID)
	if err != nil {
		t.Fatal(err)
	}
	if err := rv.Rate(ctx, o.ID, buyerID, 4, ""); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("rate before delivery: %v", err)
	}
	// 発送して、購入者が受け取ると、評価できる
	tr := NewTradeRepository(db)
	if err := rv.Ship(ctx, o.ID, sellerID); err != nil {
		t.Fatal(err)
	}
	if err := tr.Receive(ctx, o.ID, buyerID); err != nil {
		t.Fatal(err)
	}

	// 評価: 当事者だけ、1回だけ。平均と数がプロフィールに出る
	if err := rv.Rate(ctx, o.ID, 999999, 5, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("outsider rate: %v", err)
	}
	if err := rv.Rate(ctx, o.ID, buyerID, 4, "丁寧でした"); err != nil {
		t.Fatal(err)
	}
	if err := rv.Rate(ctx, o.ID, buyerID, 5, ""); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("second rate: %v", err)
	}
	if avg, n, _ := NewUserRepository(db).RatingSummary(ctx, sellerID); avg != 4 || n != 1 {
		t.Errorf("seller rating = %v %d", avg, n)
	}
	if orders, _ := rv.ListOrders(ctx, buyerID); len(orders) != 1 || orders[0].MyStars == nil || *orders[0].MyStars != 4 {
		t.Errorf("buyer orders = %+v", orders)
	}
	if bt, _ := r.Todos(ctx, buyerID); len(bt) != 0 {
		t.Errorf("buyer todos after rating = %+v", bt)
	}
	if err := r.Delete(ctx, d.ID, sellerID); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(ctx, d.ID, sellerID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestSellerChangesAgreedPrice(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, _, _, buyerID := agreedNegotiation(t, db, "10")
	rv := NewReviewRepository(db)
	if changed, _ := rv.PriceChanged(ctx, negID); changed {
		t.Error("not changed yet")
	}
	_, _ = rv.Approve(ctx, negID, domain.SideBuyer)
	if err := rv.ChangePrice(ctx, negID, 6200); err != nil {
		t.Fatal(err)
	}
	// 出品者は承認済み、購入者の承認は取り消し。金額は 6200
	b, s, _, _ := rv.Approvals(ctx, negID)
	n, _ := NewNegotiationRepository(db).Find(ctx, negID)
	if b || !s || n.AgreedPrice == nil || *n.AgreedPrice != 6200 {
		t.Fatalf("after change: buyer=%v seller=%v price=%v", b, s, n.AgreedPrice)
	}
	if changed, _ := rv.PriceChanged(ctx, negID); !changed {
		t.Error("should be changed")
	}
	// 交渉係の経過と、交渉し直しの指示には入らない
	for _, m := range n.Messages {
		if m.Move.Price == 6200 {
			t.Error("price change must not appear in the agents' history")
		}
	}
	if in, _ := NewNegotiationRepository(db).LatestInstruction(ctx, negID, domain.SideSeller); in != nil {
		t.Errorf("price change must not be an instruction: %+v", in)
	}
	var notes int
	_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = 'price_changed'`, buyerID).Scan(&notes)
	if notes != 1 {
		t.Errorf("buyer notifications = %d", notes)
	}
	// 購入者が承認すると、変えた金額で取引が成立する
	res, err := rv.Approve(ctx, negID, domain.SideBuyer)
	if err != nil || !res.Completed {
		t.Fatalf("approve = %+v %v", res, err)
	}
	var price uint32
	_ = db.QueryRow(`SELECT price FROM orders WHERE id = ?`, res.OrderID).Scan(&price)
	if price != 6200 {
		t.Errorf("order price = %d", price)
	}
	if err := rv.ChangePrice(ctx, negID, 5000); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("change after order: %v", err)
	}
}

func TestStreetEventsAndDemand(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, intentID, _, _ := agreedNegotiation(t, db, "11")
	r := NewStreetRepository(db)
	evs, err := r.Events(ctx, time.Now().Add(-time.Hour), 50)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[domain.StreetEventKind]int{}
	for _, e := range evs {
		kinds[e.Kind]++
		if e.CategoryID == 0 {
			t.Errorf("event without category: %+v", e)
		}
	}
	if kinds[domain.StreetItemListed] != 1 || kinds[domain.StreetIntentListed] != 1 || kinds[domain.StreetMet] != 1 || kinds[domain.StreetAgreed] != 1 {
		t.Errorf("kinds = %v", kinds)
	}
	// 相手役（テスト用アカウント）の出品は流さない
	demo, _ := NewUserRepository(db).Create(ctx, domain.User{FirebaseUID: "d11", Email: "d@x", DisplayName: "d", Role: domain.RoleUser, IsDemo: true})
	img, _ := NewItemImageRepository(db).Create(ctx, domain.ItemImage{OwnerID: demo.ID, ObjectName: "d11.jpg", Kind: domain.ImageMain})
	_, _ = NewItemRepository(db).Create(ctx, domain.Item{OwnerID: demo.ID, CategoryID: 106, Name: "相手役の充電器", Condition: domain.ConditionGood,
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	if evs2, _ := r.Events(ctx, time.Now().Add(-time.Hour), 50); len(evs2) != len(evs) {
		t.Errorf("demo listing should not appear: %d -> %d", len(evs), len(evs2))
	}
	// 交渉中の探しものは募集中ではないので数えない。見送ると数える
	if d, _ := r.DemandByCategory(ctx); d[105] != 0 {
		t.Errorf("negotiating intent counted: %v", d)
	}
	_ = NewReviewRepository(db).Decline(ctx, negID)
	if d, _ := r.DemandByCategory(ctx); d[105] != 1 {
		t.Errorf("demand after decline = %v (intent %d)", d, intentID)
	}
}

func TestTradeOrderAndCancel(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, itemID, intentID, sellerID, buyerID := agreedNegotiation(t, db, "12")
	tr := NewTradeRepository(db)
	// 購入者の住所と支払い方法を登録しておく → 購入が確定したときに取引へ写し取る
	addr := domain.Address{RecipientName: "山田 花子", PostalCode: "100-0001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1", Phone: "090-1234-5678"}
	if err := tr.SetAddress(ctx, buyerID, addr); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetPayment(ctx, buyerID, domain.PayCard, "VISA ・・・・1234"); err != nil {
		t.Fatal(err)
	}
	if a, _ := tr.Address(ctx, buyerID); a == nil || a.City != "千代田区" {
		t.Fatalf("address = %+v", a)
	}
	rv := NewReviewRepository(db)
	_, _ = rv.Approve(ctx, negID, domain.SideBuyer)
	res, err := rv.Approve(ctx, negID, domain.SideSeller)
	if err != nil || !res.Completed {
		t.Fatalf("approve = %+v %v", res, err)
	}
	o, err := tr.FindOrder(ctx, res.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	if o.Price != 5700 || o.Fee != 285 || o.Profit != 5415 || o.ShippingPayer != domain.PayerSeller || o.PaymentLabel != "VISA ・・・・1234" ||
		o.ShipTo == nil || o.ShipTo.Street != "千代田1-1" || o.ConversationID == 0 || o.ItemName != "充電器" {
		t.Errorf("order = %+v", o)
	}

	// キャンセル: 申請 → 二重の申請はできない → 申請した側は答えられない → 相手が同意すると取り消し、商品と探しものは募集中に戻る
	if err := tr.RequestCancel(ctx, o.ID, domain.SideBuyer, "間違えて購入しました"); err != nil {
		t.Fatal(err)
	}
	if err := tr.RequestCancel(ctx, o.ID, domain.SideSeller, "x"); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("second request: %v", err)
	}
	if err := tr.RespondCancel(ctx, o.ID, domain.SideBuyer, true); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("requester cannot respond: %v", err)
	}
	if err := tr.RespondCancel(ctx, o.ID, domain.SideSeller, true); err != nil {
		t.Fatal(err)
	}
	o, _ = tr.FindOrder(ctx, o.ID)
	var itemStatus, intentStatus string
	_ = db.QueryRow(`SELECT status FROM items WHERE id = ?`, itemID).Scan(&itemStatus)
	_ = db.QueryRow(`SELECT status FROM purchase_intents WHERE id = ?`, intentID).Scan(&intentStatus)
	if o.Status != domain.OrderCancelled || o.CancelledAt == nil || itemStatus != "active" || intentStatus != "active" {
		t.Errorf("after cancel: order=%s item=%s intent=%s", o.Status, itemStatus, intentStatus)
	}
	// 取り消した商品は、もう一度売れる（取り消した取引は「1つの商品に取引は1件」から外れる）
	if _, err := db.Exec(`INSERT INTO orders (item_id, buyer_id, seller_id, price, negotiation_id) VALUES (?, ?, ?, 1000, ?)`, itemID, buyerID, sellerID, negID); err != nil {
		t.Errorf("relist and sell again: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO orders (item_id, buyer_id, seller_id, price, negotiation_id) VALUES (?, ?, ?, 1000, ?)`, itemID, buyerID, sellerID, negID); err == nil {
		t.Error("two live orders for one item must fail")
	}
	var notes int
	_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE type IN ('cancel_requested','cancelled')`).Scan(&notes)
	if notes != 2 {
		t.Errorf("cancel notifications = %d", notes)
	}
}

func TestMessageNotifiesPartnerOnce(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	_, _, _, sellerID, buyerID := agreedNegotiation(t, db, "13")
	cr := NewConversationRepository(db)
	list, _ := cr.ListByUser(ctx, buyerID)
	if len(list) != 1 {
		t.Fatalf("conversations = %+v", list)
	}
	count := func(uid uint64) (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = 'message'`, uid).Scan(&n)
		return
	}
	for _, body := range []string{"こんにちは", "付属品はありますか", "よろしくお願いします"} {
		if _, err := cr.Send(ctx, domain.Message{ConversationID: list[0].ID, SenderID: buyerID, Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	// 読んでいない間は1件にまとめる。送った本人には出ない
	if count(sellerID) != 1 || count(buyerID) != 0 {
		t.Errorf("seller=%d buyer=%d", count(sellerID), count(buyerID))
	}
	_, _ = db.Exec(`UPDATE notifications SET read_at = UTC_TIMESTAMP(3) WHERE user_id = ?`, sellerID)
	_, _ = cr.Send(ctx, domain.Message{ConversationID: list[0].ID, SenderID: buyerID, Body: "もう一つ"})
	if count(sellerID) != 2 {
		t.Errorf("after read, a new message should notify again: %d", count(sellerID))
	}
}
