package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

func u32(v uint32) *uint32 { return &v }

// shipBy は発送の期限（購入の確定から7日）、autoAt は自動で完了する日時（発送から9日）。
func shipBy() time.Time { return time.Now().Add(7 * 24 * time.Hour) }
func autoAt() time.Time { return time.Now().Add(9 * 24 * time.Hour) }

// requestCancel は、理由「そのほか」で取り消しを申請する。
func requestCancel(tr *TradeRepository, orderID uint64, by domain.Side, reason string) error {
	_, err := tr.RequestCancel(context.Background(), orderID, by, domain.CancelOther, reason, time.Now())
	return err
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
		MinPrice: u32(5000), NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive}, nil, []uint64{i1.ID}); !errors.Is(err, domain.ErrConflict) {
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
	if d2, _ := r.FindDetail(ctx, it.ID); d2.MinPrice == nil || *d2.MinPrice != 6000 {
		t.Errorf("min_price = %v", d2.MinPrice)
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
		MinPrice: u32(5000), NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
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
	// 処理中のまま貸し出しが切れた job は取り直せる。そのときは回数に数える（いつまでも取り直され続けないように）
	if _, err := db.Exec(`UPDATE jobs SET locked_until = UTC_TIMESTAMP(3) - INTERVAL 1 SECOND WHERE id = ?`, j1.ID); err != nil {
		t.Fatal(err)
	}
	again, ok, err := jobs.Claim(ctx, []domain.JobType{domain.JobResearchItem}, time.Minute)
	if err != nil || !ok || again.ID != j1.ID || again.Attempts != j1.Attempts+1 {
		t.Fatalf("reclaim = %+v %v %v (first attempts %d)", again, ok, err, j1.Attempts)
	}
	var attempts int
	_ = db.QueryRow(`SELECT attempts FROM jobs WHERE id = ?`, j1.ID).Scan(&attempts)
	if attempts != j1.Attempts+1 {
		t.Errorf("attempts in db = %d", attempts)
	}
	if err := jobs.Postpone(ctx, j1.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := jobs.Claim(ctx, []domain.JobType{domain.JobMatchItem}, time.Minute); ok {
		t.Error("postponed job should wait")
	}

	m := NewMatchRepository(db)
	cands, err := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: seller.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10, 3)
	if err != nil || len(cands) != 1 || cands[0].ID != in.ID {
		t.Fatalf("candidates = %+v, %v", cands, err)
	}
	if own, _ := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: buyer.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10, 3); len(own) != 0 {
		t.Error("own intent should not be a candidate")
	}
	items, err := m.CandidateItems(ctx, in, []uint32{105, 106, 107, 108, 109}, 10, 5)
	if err != nil || len(items) != 1 {
		t.Fatalf("candidate items = %d, %v", len(items), err)
	}
	matchID, err := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchYes, UnconfirmedKeys: []string{}, PreferredHits: 2})
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}}); again != matchID {
		t.Error("duplicate match should return the same id")
	}
	// 一致と判定しただけ（交渉に進んでいない）の組み合わせは、候補に残る。判定は Gemini を呼び直さずに使い直せる
	if c, _ := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: seller.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10, 3); len(c) != 1 {
		t.Errorf("a matched pair without a negotiation should stay a candidate: %d", len(c))
	}
	if c, _ := m.CandidateItems(ctx, in, []uint32{105, 106, 107, 108, 109}, 10, 5); len(c) != 1 {
		t.Errorf("a matched pair without a negotiation should stay a candidate (items): %d", len(c))
	}
	if j, ok, err := m.StoredJudgement(ctx, it.ID, in.ID); err != nil || !ok || j.Status != domain.MatchYes || j.PreferredHits != 2 {
		t.Errorf("stored judgement = %+v %v %v", j, ok, err)
	}
	// 不一致・金額が重ならない・閉じた組み合わせは、候補から外す
	for _, st := range []string{"no_match", "no_overlap", "closed"} {
		if _, err := db.Exec(`UPDATE matches SET status = ? WHERE id = ?`, st, matchID); err != nil {
			t.Fatal(err)
		}
		if c, _ := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: seller.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10, 3); len(c) != 0 {
			t.Errorf("%s pair should not be a candidate again", st)
		}
		if c, _ := m.CandidateItems(ctx, in, []uint32{105, 106, 107, 108, 109}, 10, 5); len(c) != 0 {
			t.Errorf("%s pair should not be a candidate again (items)", st)
		}
		if _, ok, _ := m.StoredJudgement(ctx, it.ID, in.ID); ok {
			t.Errorf("%s is not a reusable judgement", st)
		}
	}
	if _, err := db.Exec(`UPDATE matches SET status = 'match' WHERE id = ?`, matchID); err != nil {
		t.Fatal(err)
	}

	negID, res, err := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4, domain.MatchLimits{})
	ok = res == domain.StartOK
	if err != nil || !ok || negID == 0 {
		t.Fatalf("start = %d %v %v", negID, ok, err)
	}
	// 出品・探しものの状態は変えない（募集中のまま。交渉は複数の相手と同時に進めるので、状態では排他しない）。進行中の交渉は、数で分かる
	if d, _ := NewItemRepository(db).FindDetail(ctx, it.ID); d.Status != domain.ItemActive || d.NegotiationID == nil || d.NegotiatingCount != 1 || d.MatchedCount != 0 ||
		domain.ItemDisplayStatus(d.Item) != domain.ItemNegotiating {
		t.Errorf("item = %s %v running=%d agreed=%d", d.Status, d.NegotiationID, d.NegotiatingCount, d.MatchedCount)
	}
	if got, _ := NewIntentRepository(db).Find(ctx, in.ID); got.Status != domain.IntentActive || got.NegotiationID == nil || got.NegotiatingCount() != 1 ||
		domain.IntentDisplayStatus(got) != domain.IntentNegotiating {
		t.Errorf("intent = %s %+v", got.Status, got.Candidates)
	}
	if _, res, _ := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4, domain.MatchLimits{}); res != domain.StartUnavailable {
		t.Errorf("should not start twice: %v", res)
	}
	// 交渉の記録がある組み合わせは、判定が「一致」のままでも候補にしない
	if c, _ := m.CandidateIntents(ctx, domain.Item{ID: it.ID, OwnerID: seller.ID, CategoryID: 106}, []uint32{106, 105, 100}, 10, 3); len(c) != 0 {
		t.Error("a negotiated pair should not be a candidate again")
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
		MinPrice: u32(5000), NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	in, _ := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: buyer.ID, OriginalText: "x", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	m := NewMatchRepository(db)
	matchID, _ := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchYes, UnconfirmedKeys: []string{}})
	negID, res, err := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4, domain.MatchLimits{})
	ok := res == domain.StartOK
	if err != nil || !ok {
		t.Fatal(err)
	}
	r := NewNegotiationRepository(db)
	mv := domain.Move{Action: domain.ActOffer, Price: 4500, Message: "よろしく", Reason: "秘密"}
	if err := r.Record(ctx, negID, domain.SideBuyer, 0, mv, "b.v1", domain.Outcome{Status: domain.NegRunning, NextTurn: domain.SideSeller}, nil); err != nil {
		t.Fatal(err)
	}
	// 手番が違う記録は弾く（二重実行の防止）
	if err := r.Record(ctx, negID, domain.SideBuyer, 0, mv, "b.v1", domain.Outcome{Status: domain.NegRunning, NextTurn: domain.SideSeller}, nil); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("wrong turn: %v", err)
	}
	// 質問（ask）の項目は保存され、次の1手を考えるときに読める
	ask := domain.Move{Action: domain.ActAsk, AskKey: "model", Message: "型番を教えてください"}
	if err := r.Record(ctx, negID, domain.SideSeller, 1, domain.Move{Action: domain.ActCounter, Price: 6500, Message: "よろしく"}, "s.v1", domain.Outcome{Status: domain.NegRunning, Round: 1, NextTurn: domain.SideBuyer}, nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Record(ctx, negID, domain.SideBuyer, 2, ask, "b.v1", domain.Outcome{Status: domain.NegRunning, Round: 1, NextTurn: domain.SideSeller}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Find(ctx, negID); len(got.Messages) != 3 || got.Messages[2].Move.AskKey != "model" || got.Messages[0].Move.AskKey != "" {
		t.Errorf("ask_key not stored: %+v", got.Messages)
	}
	// 手番は合っていても、考えている間に交渉が進んでいた（発言の数が違う）古い1手は弾く
	if err := r.Record(ctx, negID, domain.SideSeller, 0, mv, "s.v1", domain.Outcome{Status: domain.NegRunning, NextTurn: domain.SideBuyer}, nil); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("stale move: %v", err)
	}
	n, err := r.Find(ctx, negID)
	if err != nil || len(n.Messages) != 3 || n.Messages[0].Move.Price != 4500 || n.NextTurn != domain.SideSeller || n.IntentID != in.ID {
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
		MinPrice: u32(5000), NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	in, _ := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: buyer.ID, OriginalText: "x", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	m := NewMatchRepository(db)
	matchID, _ := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchPossible, UnconfirmedKeys: []string{"大きさ"}})
	negID, _, err := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4, domain.MatchLimits{})
	if err != nil {
		t.Fatal(err)
	}
	p := uint32(5700)
	exp := time.Now().Add(time.Hour)
	if err := NewNegotiationRepository(db).Record(ctx, negID, domain.SideBuyer, 0, domain.Move{Action: domain.ActAccept, Price: 5700, Message: "ok"}, "v1",
		domain.Outcome{Status: domain.NegAgreed, Round: 1, Agreed: &p}, &exp); err != nil {
		t.Fatal(err)
	}
	return negID, it.ID, in.ID, seller.ID, buyer.ID
}

// 購入者の承認＝購入。見ていた金額・住所・支払い方法を、行をロックした中で確かめてから取引を作る。
func TestReview_BuyerApprovalMakesOneOrder(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, itemID, intentID, sellerID, buyerID := agreedNegotiation(t, db, "1")
	r := NewReviewRepository(db)
	// まとまった時点で、出品者の承認は入っている（出品のときに同意済み）。購入者はまだ
	b, s, unconfirmed, _ := r.Approvals(ctx, negID)
	if b || !s || len(unconfirmed) != 1 || unconfirmed[0] != "大きさ" {
		t.Errorf("approvals = %v %v %v", b, s, unconfirmed)
	}
	// 見ていた金額が違う → 金額が変わった。取引は作らない
	if _, err := r.Approve(ctx, negID, 5000, true, shipBy()); !errors.Is(err, domain.ErrPriceChanged) {
		t.Fatalf("stale price: %v", err)
	}
	// 住所 → 支払い方法 の順に求める
	tr := NewTradeRepository(db)
	if _, err := r.Approve(ctx, negID, 5700, true, shipBy()); !errors.Is(err, domain.ErrAddressRequired) {
		t.Fatalf("no address: %v", err)
	}
	addr := domain.Address{RecipientName: "山田 花子", PostalCode: "100-0001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1", Phone: "090-1234-5678"}
	if err := tr.SetAddress(ctx, buyerID, addr); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Approve(ctx, negID, 5700, true, shipBy()); !errors.Is(err, domain.ErrPaymentRequired) {
		t.Fatalf("no payment: %v", err)
	}
	var orders0 int
	_ = db.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&orders0)
	if d, _ := NewItemRepository(db).FindDetail(ctx, itemID); orders0 != 0 || d.Status != domain.ItemActive || d.MatchedCount != 1 {
		t.Fatalf("refused approvals must not change anything: orders=%d item=%s", orders0, d.Status)
	}
	if err := tr.SetPayment(ctx, buyerID, domain.PayCard, "VISA ・・・・1234"); err != nil {
		t.Fatal(err)
	}
	orderID, err := r.Approve(ctx, negID, 5700, true, shipBy())
	if err != nil || orderID == 0 {
		t.Fatalf("buyer approve = %d %v", orderID, err)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, itemID); d.Status != domain.ItemSold || d.AcceptOffers {
		t.Errorf("item = %s %v", d.Status, d.AcceptOffers)
	}
	if in, _ := NewIntentRepository(db).Find(ctx, intentID); in.Status != domain.IntentFulfilled {
		t.Errorf("intent = %s", in.Status)
	}
	// 支払い済み（モック）で、購入が確定したときの金額・住所・支払い方法が写し取られる
	o, err := tr.FindOrder(ctx, orderID)
	if err != nil || o.Price != 5700 || o.PaymentStatus != domain.PaymentPaid || o.PaidAt == nil || o.RefundedAt != nil ||
		o.PaymentLabel != "VISA ・・・・1234" || o.ShipTo == nil || o.ShipTo.City != "千代田区" {
		t.Errorf("order = %+v %v", o, err)
	}
	if b, s, _, _ := r.Approvals(ctx, negID); !b || !s {
		t.Errorf("approvals after purchase = %v %v", b, s)
	}
	// 二度は買えない
	if _, err := r.Approve(ctx, negID, 5700, true, shipBy()); !errors.Is(err, domain.ErrNotAgreed) {
		t.Errorf("approve after completed: %v", err)
	}
	orders, err := r.ListOrders(ctx, buyerID)
	if err != nil || len(orders) != 1 || orders[0].Price != 5700 || orders[0].ConversationID == 0 || orders[0].ItemName != "充電器" {
		t.Fatalf("orders = %+v %v", orders, err)
	}
	if err := r.Ship(ctx, orders[0].ID, buyerID, autoAt()); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("buyer cannot ship: %v", err)
	}
	if err := r.Ship(ctx, orders[0].ID, sellerID, autoAt()); err != nil {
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

// 相手役の買い手は、住所・支払い方法がなくても購入できる。下限の金額を満たさない合意では売らない。
func TestReview_DemoBuyerAndFloor(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	r := NewReviewRepository(db)
	negID, _, _, _, _ := agreedNegotiation(t, db, "1d")
	if id, err := r.Approve(ctx, negID, 5700, false, shipBy()); err != nil || id == 0 {
		t.Fatalf("demo buyer approve = %d %v", id, err)
	}
	neg2, item2, _, _, _ := agreedNegotiation(t, db, "1f")
	if _, err := db.Exec(`UPDATE items SET min_price = NULL WHERE id = ?`, item2); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Approve(ctx, neg2, 5700, false, shipBy()); !errors.Is(err, domain.ErrItemUnavailable) {
		t.Errorf("blank floor: %v", err)
	}
	if _, err := db.Exec(`UPDATE items SET min_price = 6000 WHERE id = ?`, item2); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Approve(ctx, neg2, 5700, false, shipBy()); !errors.Is(err, domain.ErrItemUnavailable) {
		t.Errorf("below floor: %v", err)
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
	// 期限前は何もせず、いまの期限を返す（job を期限まで積み直せるように）
	if ok, at, _ := r.Expire(ctx, neg2, time.Now()); ok || at == nil || time.Until(*at) < 50*time.Minute {
		t.Errorf("should not expire before the deadline: %v %v", ok, at)
	}
	if ids, _ := r.OverdueAgreed(ctx, time.Now(), 10); len(ids) != 0 {
		t.Errorf("nothing is overdue yet: %v", ids)
	}
	// 期限を過ぎたのに確認待ちのままの交渉は、tick の見回りで拾える
	if ids, _ := r.OverdueAgreed(ctx, time.Now().Add(2*time.Hour), 10); len(ids) != 1 || ids[0] != neg2 {
		t.Errorf("overdue = %v", ids)
	}
	if ok, _, err := r.Expire(ctx, neg2, time.Now().Add(2*time.Hour)); err != nil || !ok {
		t.Fatalf("expire = %v %v", ok, err)
	}
	// 終わった交渉は、期限前でも「まだ」とは言わない（job を積み直さない）
	if ok, at, _ := r.Expire(ctx, neg2, time.Now()); ok || at != nil {
		t.Errorf("already ended: %v %v", ok, at)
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
	if err := r.Redo(ctx, negID, domain.Instruction{TargetPrice: &target, Note: "付属品が未確認なので安めに"}); err != nil {
		t.Fatal(err)
	}
	n, _ := r.Find(ctx, negID)
	if n.Status != domain.NegRunning || n.NextTurn != domain.SideBuyer || n.MaxRounds != 6 || n.AgreedPrice != nil {
		t.Errorf("after redo = %+v", n)
	}
	for _, m := range n.Messages {
		if m.Move.Action == "instruct" {
			t.Error("instruction must not appear in the shared history")
		}
	}
	in, _ := r.LatestInstruction(ctx, negID, domain.SideBuyer)
	if in == nil || *in.TargetPrice != 6200 || in.Note != "付属品が未確認なので安めに" {
		t.Errorf("instruction = %+v", in)
	}
	if other, _ := r.LatestInstruction(ctx, negID, domain.SideSeller); other != nil {
		t.Error("seller must not see the buyer's instruction")
	}
	if used, _ := r.RedoUsed(ctx, negID); !used {
		t.Error("redo should be marked as used")
	}
	// 交渉し直しで、承認はどちらも取り消される
	rv := NewReviewRepository(db)
	if b, s, _, _ := rv.Approvals(ctx, negID); b || s {
		t.Errorf("approvals after redo = %v %v", b, s)
	}

	// 成立させて、会話を確かめる
	p := uint32(6000)
	exp := time.Now().Add(time.Hour)
	if err := r.Record(ctx, negID, domain.SideBuyer, 1, domain.Move{Action: domain.ActAccept, Price: 6000, Message: "ok"}, "v1", domain.Outcome{Status: domain.NegAgreed, Round: 2, Agreed: &p}, &exp); err != nil {
		t.Fatal(err)
	}
	if err := r.Redo(ctx, negID, domain.Instruction{}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("second redo: %v", err)
	}
	// 金額がまとまった時点で会話ができている（取引の成立前）
	cr := NewConversationRepository(db)
	before, err := cr.ListByUser(ctx, sellerID)
	if err != nil || len(before) != 1 || before[0].OrderID != 0 || before[0].NegotiationID != negID || !before[0].Open() {
		t.Fatalf("conversation before order = %+v %v", before, err)
	}
	// 交渉し直す前の金額（5700）では買えない。まとまり直した金額（6000）で買う
	if _, err := rv.Approve(ctx, negID, 5700, false, shipBy()); !errors.Is(err, domain.ErrPriceChanged) {
		t.Fatalf("old price after redo: %v", err)
	}
	if id, err := rv.Approve(ctx, negID, 6000, false, shipBy()); err != nil || id == 0 {
		t.Fatalf("approve = %d %v", id, err)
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
	// まとまったことは、購入者にだけ知らせる（確かめて購入するのは購入者だけ）
	if got := types(sellerID); len(got) != 1 || got[0] != "buyer_found" {
		t.Errorf("seller = %v", got)
	}
	if got := types(buyerID); len(got) != 2 || got[0] != "item_found" || got[1] != "agreed" {
		t.Errorf("buyer = %v", got)
	}
	r := NewReviewRepository(db)
	orderID, err := r.Approve(ctx, negID, 5700, false, shipBy())
	if err != nil {
		t.Fatal(err)
	}
	// 購入が確定 → 出品者に「売れました」、購入者に「購入しました」（どちらも取引を指す）
	if got := types(sellerID); len(got) != 2 || got[1] != "sold" {
		t.Errorf("seller after purchase = %v", got)
	}
	var ref uint64
	_ = db.QueryRow(`SELECT ref_id FROM notifications WHERE user_id = ? AND type = 'sold'`, sellerID).Scan(&ref)
	if ref != orderID {
		t.Errorf("sold ref = %d, want order %d", ref, orderID)
	}
	_ = r.Ship(ctx, orderID, sellerID, autoAt())
	if got := types(buyerID); got[len(got)-2] != "purchased" || got[len(got)-1] != "shipped" {
		t.Errorf("buyer after ship = %v", got)
	}
	var emailJobs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = 'send_email'`).Scan(&emailJobs)
	if emailJobs != 6 { // buyer_found, item_found, agreed（購入者）, sold, purchased, shipped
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
		MinPrice: u32(5000), NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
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

func TestDemandByCategory(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, intentID, _, _ := agreedNegotiation(t, db, "11")
	r := NewDemandRepository(db)
	// 候補が並んでいる探しもの（金額を相談中・まとまっている）も、買うまでは探しているので数える（状態は募集中のまま）。見送っても同じ
	if d, _ := r.DemandByCategory(ctx); d[105] != 1 {
		t.Errorf("an intent with a candidate is still looking: %v", d)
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
	orderID, err := rv.Approve(ctx, negID, 5700, true, shipBy())
	if err != nil {
		t.Fatalf("approve = %v", err)
	}
	o, err := tr.FindOrder(ctx, orderID)
	if err != nil {
		t.Fatal(err)
	}
	if o.Price != 5700 || o.Fee != 285 || o.Profit != 5415 || o.ShippingPayer != domain.PayerSeller || o.PaymentLabel != "VISA ・・・・1234" ||
		o.ShipTo == nil || o.ShipTo.Street != "千代田1-1" || o.ConversationID == 0 || o.ItemName != "充電器" {
		t.Errorf("order = %+v", o)
	}

	// キャンセル: 申請 → 二重の申請はできない → 申請した側は答えられない → 相手が同意すると取り消し、商品と探しものは募集中に戻る
	if err := requestCancel(tr, o.ID, domain.SideBuyer, "間違えて購入しました"); err != nil {
		t.Fatal(err)
	}
	if err := requestCancel(tr, o.ID, domain.SideSeller, "x"); !errors.Is(err, domain.ErrConflict) {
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
	// 取り消しが成立したら返金済み（モック）
	if o.PaymentStatus != domain.PaymentRefunded || o.RefundedAt == nil || o.PaidAt == nil {
		t.Errorf("after cancel: payment=%s paid=%v refunded=%v", o.PaymentStatus, o.PaidAt, o.RefundedAt)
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

// メッセージのお知らせは、最初の1通で止まらない。未読が残っていれば時刻だけ新しくし、読み込んだら既読にする。
func TestMessageNotificationKeepsGoing(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	_, _, _, sellerID, buyerID := agreedNegotiation(t, db, "13")
	cr := NewConversationRepository(db)
	list, _ := cr.ListByUser(ctx, buyerID)
	if len(list) != 1 {
		t.Fatalf("conversations = %+v", list)
	}
	conv := list[0].ID
	count := func(uid uint64, unreadOnly bool) (n int) {
		q := `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = 'message'`
		if unreadOnly {
			q += ` AND read_at IS NULL`
		}
		_ = db.QueryRow(q, uid).Scan(&n)
		return
	}
	mailJobs := func() (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM jobs j JOIN notifications n ON n.id = j.ref_id WHERE j.type = 'send_email' AND n.type = 'message'`).Scan(&n)
		return
	}
	if _, err := cr.Send(ctx, domain.Message{ConversationID: conv, SenderID: buyerID, Body: "こんにちは"}); err != nil {
		t.Fatal(err)
	}
	// 1通目のお知らせの時刻を古くしておき、2通目・3通目で新しくなることを確かめる
	if _, err := db.Exec(`UPDATE notifications SET created_at = created_at - INTERVAL 1 HOUR WHERE user_id = ? AND type = 'message'`, sellerID); err != nil {
		t.Fatal(err)
	}
	var before time.Time
	_ = db.QueryRow(`SELECT created_at FROM notifications WHERE user_id = ? AND type = 'message'`, sellerID).Scan(&before)
	for _, body := range []string{"付属品はありますか", "よろしくお願いします"} {
		if _, err := cr.Send(ctx, domain.Message{ConversationID: conv, SenderID: buyerID, Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	var after time.Time
	_ = db.QueryRow(`SELECT created_at FROM notifications WHERE user_id = ? AND type = 'message'`, sellerID).Scan(&after)
	// 未読の間は1件のまま、時刻だけ新しくなる。送った本人には出ない。メールはまだ送っていないので、積み直さない
	if count(sellerID, false) != 1 || count(buyerID, false) != 0 || !after.After(before.Add(30*time.Minute)) || mailJobs() != 1 {
		t.Errorf("seller=%d buyer=%d before=%v after=%v mail jobs=%d", count(sellerID, false), count(buyerID, false), before, after, mailJobs())
	}
	// 前のメールを送ってから時間がたっていれば、未読が残っていてもメールを送り直す
	if _, err := db.Exec(`UPDATE notifications SET emailed_at = UTC_TIMESTAMP(3) - INTERVAL 1 HOUR WHERE user_id = ? AND type = 'message'`, sellerID); err != nil {
		t.Fatal(err)
	}
	_, _ = cr.Send(ctx, domain.Message{ConversationID: conv, SenderID: buyerID, Body: "まだ見ていますか"})
	var emailed sql.NullTime
	_ = db.QueryRow(`SELECT emailed_at FROM notifications WHERE user_id = ? AND type = 'message'`, sellerID).Scan(&emailed)
	if emailed.Valid || mailJobs() != 2 || count(sellerID, false) != 1 {
		t.Errorf("mail should be queued again: emailed=%v jobs=%d", emailed, mailJobs())
	}
	// 送ったばかりなら、送り直さない
	_, _ = db.Exec(`UPDATE notifications SET emailed_at = UTC_TIMESTAMP(3) WHERE user_id = ? AND type = 'message'`, sellerID)
	_, _ = cr.Send(ctx, domain.Message{ConversationID: conv, SenderID: buyerID, Body: "すみません、もう一つ"})
	if mailJobs() != 2 {
		t.Errorf("mail must not be queued for every message: %d", mailJobs())
	}
	// 相手がメッセージを読み込むと既読になり、次のメッセージで新しいお知らせができる。ほかの種類のお知らせは既読にしない
	if err := cr.MarkRead(ctx, conv, sellerID); err != nil {
		t.Fatal(err)
	}
	var otherUnread int
	_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type <> 'message' AND read_at IS NULL`, sellerID).Scan(&otherUnread)
	if count(sellerID, true) != 0 || otherUnread == 0 {
		t.Errorf("after reading: unread messages=%d other unread=%d", count(sellerID, true), otherUnread)
	}
	_, _ = cr.Send(ctx, domain.Message{ConversationID: conv, SenderID: buyerID, Body: "もう一つ"})
	if count(sellerID, false) != 2 || count(sellerID, true) != 1 {
		t.Errorf("after read, a new message should notify again: %d", count(sellerID, false))
	}
}

// 交渉中に出品・探しものを消しても、相手は置き去りにならない: 募集中に戻り、探し直しの job とお知らせが出る。
func TestDeleteDuringNegotiationReleasesPartner(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	jobs := func(typ string, ref uint64) (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = ? AND ref_id = ?`, typ, ref).Scan(&n)
		return
	}
	notes := func(uid, negID uint64) (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = 'failed' AND ref_id = ?`, uid, negID).Scan(&n)
		return
	}
	negStatus := func(id uint64) (s string) {
		_ = db.QueryRow(`SELECT status FROM negotiations WHERE id = ?`, id).Scan(&s)
		return
	}
	matchStatus := func(negID uint64) (s string) {
		_ = db.QueryRow(`SELECT m.status FROM matches m JOIN negotiations n ON n.match_id = m.id WHERE n.id = ?`, negID).Scan(&s)
		return
	}

	// 出品者が、まとまった（購入者の承認待ちの）出品を消す → 購入者の探しものは募集中に戻り、探し直す
	negID, itemID, intentID, sellerID, buyerID := agreedNegotiation(t, db, "d1")
	beforeIntent, beforeItem := jobs("match_intent", intentID), jobs("match_item", itemID)
	if err := NewItemRepository(db).Delete(ctx, itemID); err != nil {
		t.Fatal(err)
	}
	if in, _ := NewIntentRepository(db).Find(ctx, intentID); in.Status != domain.IntentActive || in.NegotiationID != nil {
		t.Errorf("intent after item delete = %s %v", in.Status, in.NegotiationID)
	}
	if negStatus(negID) != "cancelled" || matchStatus(negID) != "closed" {
		t.Errorf("negotiation = %s match = %s", negStatus(negID), matchStatus(negID))
	}
	if jobs("match_intent", intentID) != beforeIntent+1 {
		t.Errorf("the buyer's intent must search again: jobs %d -> %d", beforeIntent, jobs("match_intent", intentID))
	}
	if jobs("match_item", itemID) != beforeItem {
		t.Error("a deleted item must not search again")
	}
	if notes(buyerID, negID) != 1 || notes(sellerID, negID) != 0 {
		t.Errorf("only the partner is told: buyer=%d seller=%d", notes(buyerID, negID), notes(sellerID, negID))
	}
	// 消したあとは購入できない
	if _, err := NewReviewRepository(db).Approve(ctx, negID, 5700, false, shipBy()); !errors.Is(err, domain.ErrNotAgreed) {
		t.Errorf("approve after delete: %v", err)
	}

	// 購入者が、交渉中の探しものを消す → 出品は募集中に戻り、探し直す
	neg2, item2, intent2, seller2, buyer2 := agreedNegotiation(t, db, "d2")
	beforeItem, beforeIntent = jobs("match_item", item2), jobs("match_intent", intent2)
	if err := NewIntentRepository(db).Delete(ctx, intent2); err != nil {
		t.Fatal(err)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, item2); d.Status != domain.ItemActive || d.NegotiationID != nil {
		t.Errorf("item after intent delete = %s %v", d.Status, d.NegotiationID)
	}
	if negStatus(neg2) != "cancelled" || matchStatus(neg2) != "closed" {
		t.Errorf("negotiation = %s match = %s", negStatus(neg2), matchStatus(neg2))
	}
	if jobs("match_item", item2) != beforeItem+1 || jobs("match_intent", intent2) != beforeIntent {
		t.Errorf("only the seller's item must search again: item %d intent %d", jobs("match_item", item2)-beforeItem, jobs("match_intent", intent2)-beforeIntent)
	}
	// 出品者には知らせない（出品者は、金額がまとまったこと自体を知らされていないので、「まとまりませんでした」は唐突）
	if notes(seller2, neg2) != 0 || notes(buyer2, neg2) != 0 {
		t.Errorf("nobody is told when the buyer deletes the intent: seller=%d buyer=%d", notes(seller2, neg2), notes(buyer2, neg2))
	}

	// 不成立（release）と、取り消しの成立（RespondCancel）でも、両方に探し直しの job が積まれる
	neg3, item3, intent3, seller3, buyer3 := agreedNegotiation(t, db, "d3")
	beforeItem, beforeIntent = jobs("match_item", item3), jobs("match_intent", intent3)
	orderID, err := NewReviewRepository(db).Approve(ctx, neg3, 5700, false, shipBy())
	if err != nil {
		t.Fatal(err)
	}
	tr := NewTradeRepository(db)
	if err := requestCancel(tr, orderID, domain.SideSeller, "見つからなくなりました"); err != nil {
		t.Fatal(err)
	}
	if err := tr.RespondCancel(ctx, orderID, domain.SideBuyer, true); err != nil {
		t.Fatal(err)
	}
	if jobs("match_item", item3) != beforeItem+1 || jobs("match_intent", intent3) != beforeIntent+1 {
		t.Errorf("after cancel both must search again: item %d intent %d", jobs("match_item", item3)-beforeItem, jobs("match_intent", intent3)-beforeIntent)
	}
	var cancelled int
	_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = 'cancelled' AND ref_id = ?`, seller3, orderID).Scan(&cancelled)
	if cancelled != 1 {
		t.Errorf("the requester must be told: %d", cancelled)
	}
	_ = buyer3
}

func TestAIUsageIncrement(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	u, _ := NewUserRepository(db).Create(ctx, domain.User{FirebaseUID: "ai1", Email: "ai@x", DisplayName: "a", Role: domain.RoleUser})
	r := NewAIUsageRepository(db)
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	for want := 1; want <= 3; want++ {
		if n, err := r.Increment(ctx, u.ID, domain.UsageAnalyzeItem, day); err != nil || n != want {
			t.Fatalf("increment = %d %v, want %d", n, err, want)
		}
	}
	// 種類と日付ごとに別に数える
	if n, _ := r.Increment(ctx, u.ID, domain.UsageParseIntent, day); n != 1 {
		t.Errorf("another kind = %d", n)
	}
	if n, _ := r.Increment(ctx, u.ID, domain.UsageAnalyzeItem, day.AddDate(0, 0, 1)); n != 1 {
		t.Errorf("another day = %d", n)
	}
}

// 「探す」「売る」タブに出す交渉・取引と、未読のお知らせが指す先を読める。
func TestAgentRepository(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, itemID, intentID, sellerID, buyerID := agreedNegotiation(t, db, "ag")
	r := NewAgentRepository(db)
	deals, err := r.ActiveDeals(ctx, buyerID)
	if err != nil || len(deals) != 1 {
		t.Fatalf("deals = %+v %v", deals, err)
	}
	d := deals[0]
	if d.NegotiationID != negID || d.ItemID != itemID || d.IntentID != intentID || d.BuyerID != buyerID || d.SellerID != sellerID ||
		d.Status != domain.NegAgreed || d.AgreedPrice == nil || *d.AgreedPrice != 5700 || d.ExpiresAt == nil || d.ConversationID == 0 ||
		d.OrderID != 0 || d.ItemName != "充電器" || d.ItemImage != "aag.jpg" || d.IntentText != "x" {
		t.Errorf("agreed deal = %+v", d)
	}
	// 未読のお知らせ: 購入者には「金額がまとまった」。出品者には、「探す」「売る」タブに出す種類はまだない
	types := domain.AgentNoticeTypes()
	notes, err := r.UnreadNotices(ctx, buyerID, types, 10)
	if err != nil || len(notes) != 1 || notes[0].Notification.Type != domain.NotifyAgreed || notes[0].Deal.NegotiationID != negID {
		t.Fatalf("buyer notices = %+v %v", notes, err)
	}
	if notes, _ := r.UnreadNotices(ctx, sellerID, types, 10); len(notes) != 0 {
		t.Errorf("seller notices = %+v", notes)
	}
	// 購入すると、取引と結び付く。メッセージと「売れました」は、会話・取引から交渉をたどれる
	orderID, err := NewReviewRepository(db).Approve(ctx, negID, 5700, false, shipBy())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewConversationRepository(db).Send(ctx, domain.Message{ConversationID: d.ConversationID, SenderID: buyerID, Body: "よろしくお願いします"}); err != nil {
		t.Fatal(err)
	}
	notes, err = r.UnreadNotices(ctx, sellerID, types, 10)
	if err != nil || len(notes) != 2 || notes[0].Notification.Type != domain.NotifyMessage || notes[1].Notification.Type != domain.NotifySold {
		t.Fatalf("seller notices after purchase = %+v %v", notes, err)
	}
	for _, n := range notes {
		if n.Deal.NegotiationID != negID || n.Deal.OrderID != orderID {
			t.Errorf("notice %s points to %+v", n.Notification.Type, n.Deal)
		}
	}
	if one, _ := r.UnreadNotices(ctx, sellerID, types, 1); len(one) != 1 {
		t.Errorf("limit: %d", len(one))
	}
	// 発送待ちの取引は、どちらの側にも出る。受け取りまで終わると出ない
	deals, _ = r.ActiveDeals(ctx, sellerID)
	if len(deals) != 1 || deals[0].OrderID != orderID || deals[0].OrderStatus != domain.OrderAwaitingShipment || deals[0].OrderPrice != 5700 {
		t.Fatalf("seller deals = %+v", deals)
	}
	_ = NewReviewRepository(db).Ship(ctx, orderID, sellerID, autoAt())
	if err := NewTradeRepository(db).Receive(ctx, orderID, buyerID); err != nil {
		t.Fatal(err)
	}
	if deals, _ := r.ActiveDeals(ctx, buyerID); len(deals) != 0 {
		t.Errorf("finished deals should not be listed: %+v", deals)
	}
}

// 出品禁止物のルールの記録: 写真に残した AI の判定、出品の分類と確かめた日時、PSE マークのお願い。
func TestRestrictionRecords(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	owner, _ := NewUserRepository(db).Create(ctx, domain.User{FirebaseUID: "rs", Email: "rs@x", DisplayName: "o", Role: domain.RoleUser})
	other, _ := NewUserRepository(db).Create(ctx, domain.User{FirebaseUID: "rs2", Email: "rs2@x", DisplayName: "x", Role: domain.RoleUser})
	imgs := NewItemImageRepository(db)
	i1, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: owner.ID, ObjectName: "r1.jpg", Kind: domain.ImageMain})
	i2, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: owner.ID, ObjectName: "r2.jpg", Kind: domain.ImageLabel})
	// ほかの人の写真には書けない
	if err := imgs.SetRestriction(ctx, other.ID, []uint64{i1.ID}, "weapon", "clear"); err != nil {
		t.Fatal(err)
	}
	if err := imgs.SetRestriction(ctx, owner.ID, []uint64{i1.ID, i2.ID}, "battery", "clear"); err != nil {
		t.Fatal(err)
	}
	got, _ := imgs.FindOwned(ctx, owner.ID, []uint64{i1.ID, i2.ID})
	if code, cert := domain.ImageRestriction(got); code != "battery" || cert != "clear" {
		t.Fatalf("image restriction = %q %q (%+v)", code, cert, got)
	}

	r := NewItemRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	attrs := domain.WithPSEMark(nil, nil)
	it, err := r.Create(ctx, domain.Item{OwnerID: owner.ID, CategoryID: 106, Name: "充電器", Condition: domain.ConditionGood, MinPrice: u32(3000),
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true, RestrictionCode: "brand", RestrictionConfirmedAt: &now}, attrs, []uint64{i1.ID, i2.ID})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := r.FindDetail(ctx, it.ID)
	if d.RestrictionCode != "brand" || d.RestrictionConfirmedAt == nil || !d.RestrictionConfirmedAt.Equal(now) {
		t.Errorf("recorded = %q %v", d.RestrictionCode, d.RestrictionConfirmedAt)
	}
	if code, _ := domain.ImageRestriction(d.Images); code != "battery" {
		t.Errorf("the AI verdict must stay on the item's photos: %+v", d.Images)
	}
	// PSE マークが未確認の間は、商品からのお願いが残る。一覧でも分かる
	if !d.HasRequest {
		t.Error("an unconfirmed PSE mark should leave a request")
	}
	if list, _ := r.ListByOwner(ctx, owner.ID); len(list) != 1 || !list[0].HasRequest {
		t.Errorf("list = %+v", list)
	}
	// 確かめられたら、お願いは片づく。分類の記録も書き換えられる
	yes, src := "あり", domain.SourceUser
	confirmed := []domain.Attribute{{Key: domain.PSEMarkKey, Value: &yes, Status: domain.StatusUserConfirmed, Source: &src}}
	if err := r.Update(ctx, it.ID, d.Version, domain.ItemChanges{Attributes: &confirmed, Restriction: &domain.ItemRestriction{Code: domain.CodeBattery}}, false); err != nil {
		t.Fatal(err)
	}
	d, _ = r.FindDetail(ctx, it.ID)
	if d.HasRequest || d.RestrictionCode != domain.CodeBattery || d.RestrictionConfirmedAt != nil {
		t.Errorf("after confirming = request %v, %q %v", d.HasRequest, d.RestrictionCode, d.RestrictionConfirmedAt)
	}
	// ふつうの出品には、何も残らない
	i3, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: owner.ID, ObjectName: "r3.jpg", Kind: domain.ImageMain})
	plain, _ := r.Create(ctx, domain.Item{OwnerID: owner.ID, CategoryID: 106, Name: "ケーブル", Condition: domain.ConditionGood, MinPrice: u32(500),
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{i3.ID})
	if p, _ := r.FindDetail(ctx, plain.ID); p.RestrictionCode != "" || p.RestrictionConfirmedAt != nil || p.HasRequest {
		t.Errorf("plain item = %+v", p.Item)
	}
}

// 取引の安全のルール S1〜S4: 代金の預かり、発送の期限、自動完了、取り消しの理由。
func TestTradeSafety_EscrowDeadlinesAndAutoComplete(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	rv, tr := NewReviewRepository(db), NewTradeRepository(db)
	jobAt := func(orderID uint64) (n int, at time.Time) {
		rows, _ := db.Query(`SELECT run_after FROM jobs WHERE type = 'auto_complete_order' AND ref_id = ?`, orderID)
		defer rows.Close()
		for rows.Next() {
			_ = rows.Scan(&at)
			n++
		}
		return
	}
	notes := func(typ string, orderID uint64) (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE type = ? AND ref_id = ?`, typ, orderID).Scan(&n)
		return
	}
	near := func(a, b time.Time) bool { return a.Sub(b) < 2*time.Second && b.Sub(a) < 2*time.Second }

	// 購入 → 代金は預かり（held）。発送の期限が入る
	negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, "ts1")
	deadline := time.Now().Add(7 * 24 * time.Hour)
	orderID, err := rv.Approve(ctx, negID, 5700, false, deadline)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := tr.FindOrder(ctx, orderID)
	if o.PayoutStatus != domain.PayoutHeld || o.ShipDeadline == nil || !near(*o.ShipDeadline, deadline) || o.AutoCompleteAt != nil || o.CancelReasonCode != "" {
		t.Fatalf("after purchase = %+v", o)
	}
	if list, _ := rv.ListOrders(ctx, buyerID); len(list) != 1 || list[0].PayoutStatus != domain.PayoutHeld {
		t.Errorf("list = %+v", list)
	}
	// 発送 → 自動完了の日時が入り、その時刻に動く仕事が積まれる
	auto := time.Now().Add(9 * 24 * time.Hour)
	if err := rv.Ship(ctx, orderID, sellerID, auto); err != nil {
		t.Fatal(err)
	}
	o, _ = tr.FindOrder(ctx, orderID)
	if n, at := jobAt(orderID); n != 1 || !near(at, auto) || o.AutoCompleteAt == nil || !near(*o.AutoCompleteAt, auto) {
		t.Errorf("auto complete job = %d %v, order %v", n, at, o.AutoCompleteAt)
	}
	// 9日後より前には、仕事は取り出されない
	if _, ok, _ := NewJobRepository(db).Claim(ctx, []domain.JobType{domain.JobAutoCompleteOrder}, time.Minute); ok {
		t.Error("the auto complete job must wait for its time")
	}
	// 取り消しの申請が出ている間は、自動で完了しない
	if _, err := tr.RequestCancel(ctx, orderID, domain.SideBuyer, domain.CancelNotAsDescribed, "色が違います", time.Now()); err != nil {
		t.Fatal(err)
	}
	if o, _ = tr.FindOrder(ctx, orderID); o.CancelReasonCode != domain.CancelNotAsDescribed || o.CancelReason != "色が違います" || o.Status != domain.OrderShipped {
		t.Errorf("after request = %+v", o)
	}
	if ok, err := tr.AutoComplete(ctx, orderID); err != nil || ok {
		t.Errorf("auto complete with a pending request = %v %v", ok, err)
	}
	// 断られたら、理由は消える。自動完了できるようになり、代金は出品者の売上になる。双方に知らせる
	if err := tr.RespondCancel(ctx, orderID, domain.SideSeller, false); err != nil {
		t.Fatal(err)
	}
	if o, _ = tr.FindOrder(ctx, orderID); o.CancelReasonCode != "" || o.CancelRequestedBy != nil {
		t.Errorf("after refusal = %+v", o)
	}
	if ok, err := tr.AutoComplete(ctx, orderID); err != nil || !ok {
		t.Fatalf("auto complete = %v %v", ok, err)
	}
	o, _ = tr.FindOrder(ctx, orderID)
	if o.Status != domain.OrderDelivered || o.DeliveredAt == nil || o.PayoutStatus != domain.PayoutReleased || notes("delivered", orderID) != 2 {
		t.Errorf("after auto complete = %s %s notes=%d", o.Status, o.PayoutStatus, notes("delivered", orderID))
	}
	if ok, _ := tr.AutoComplete(ctx, orderID); ok {
		t.Error("auto complete twice")
	}
	// 受け取りのあとは、取り消しを申請できない
	if _, err := tr.RequestCancel(ctx, orderID, domain.SideBuyer, domain.CancelOther, "", time.Now()); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("request after delivery: %v", err)
	}

	// 購入者が自分で受け取っても、代金は出品者の売上になる
	neg2, _, _, seller2, buyer2 := agreedNegotiation(t, db, "ts2")
	order2, _ := rv.Approve(ctx, neg2, 5700, false, shipBy())
	_ = rv.Ship(ctx, order2, seller2, autoAt())
	if err := tr.Receive(ctx, order2, buyer2); err != nil {
		t.Fatal(err)
	}
	if o, _ := tr.FindOrder(ctx, order2); o.PayoutStatus != domain.PayoutReleased {
		t.Errorf("after receive = %s", o.PayoutStatus)
	}

	// S3: 発送の期限の前は、購入者が申請しても相手の同意が要る
	neg3, item3, intent3, seller3, buyer3 := agreedNegotiation(t, db, "ts3")
	order3, _ := rv.Approve(ctx, neg3, 5700, false, time.Now().Add(time.Hour))
	if immediate, err := tr.RequestCancel(ctx, order3, domain.SideBuyer, domain.CancelMistake, "", time.Now()); err != nil || immediate {
		t.Fatalf("before the deadline = %v %v", immediate, err)
	}
	if o, _ := tr.FindOrder(ctx, order3); o.Status != domain.OrderAwaitingShipment || o.PayoutStatus != domain.PayoutHeld {
		t.Errorf("before the deadline = %s %s", o.Status, o.PayoutStatus)
	}
	_ = tr.RespondCancel(ctx, order3, domain.SideSeller, false)
	// 期限を過ぎたら、出品者の申請はすぐには成立しない。購入者の申請は、すぐに成立して全額が戻り、商品と探しものは募集中に戻る
	late := time.Now().Add(2 * time.Hour)
	if immediate, _ := tr.RequestCancel(ctx, order3, domain.SideSeller, domain.CancelOther, "", late); immediate {
		t.Error("the seller's request is never immediate")
	}
	_ = tr.RespondCancel(ctx, order3, domain.SideBuyer, false)
	immediate, err := tr.RequestCancel(ctx, order3, domain.SideBuyer, domain.CancelNotShipped, "", late)
	if err != nil || !immediate {
		t.Fatalf("after the deadline = %v %v", immediate, err)
	}
	o3, _ := tr.FindOrder(ctx, order3)
	if o3.Status != domain.OrderCancelled || o3.PaymentStatus != domain.PaymentRefunded || o3.PayoutStatus != domain.PayoutRefunded || o3.RefundedAt == nil ||
		o3.CancelReasonCode != domain.CancelNotShipped {
		t.Errorf("immediate cancel = %+v", o3)
	}
	if d, _ := NewItemRepository(db).FindDetail(ctx, item3); d.Status != domain.ItemActive || !d.AcceptOffers {
		t.Errorf("item after immediate cancel = %s", d.Status)
	}
	if in, _ := NewIntentRepository(db).Find(ctx, intent3); in.Status != domain.IntentActive {
		t.Errorf("intent after immediate cancel = %s", in.Status)
	}
	if notes("cancelled", order3) != 2 { // 双方に知らせる
		t.Errorf("cancelled notices = %d", notes("cancelled", order3))
	}
	// 発送されたあとは、期限を過ぎていても相手の同意が要る
	neg4, _, _, seller4, _ := agreedNegotiation(t, db, "ts4")
	order4, _ := rv.Approve(ctx, neg4, 5700, false, time.Now().Add(time.Hour))
	_ = rv.Ship(ctx, order4, seller4, autoAt())
	if immediate, _ := tr.RequestCancel(ctx, order4, domain.SideBuyer, domain.CancelNotAsDescribed, "", late); immediate {
		t.Error("after shipping, the partner must agree")
	}
	// 同意で成立したときも、預かった代金は購入者に返す
	if err := tr.RespondCancel(ctx, order4, domain.SideSeller, true); err != nil {
		t.Fatal(err)
	}
	if o, _ := tr.FindOrder(ctx, order4); o.PayoutStatus != domain.PayoutRefunded || o.CancelReasonCode != domain.CancelNotAsDescribed {
		t.Errorf("agreed cancel = %s %s", o.PayoutStatus, o.CancelReasonCode)
	}
	_, _, _ = seller3, buyer3, sellerID
}

// S6: 通報の記録と、相手を避ける設定。避けている組み合わせは、どちら向きでも交渉の候補にしない。
func TestReportsAndBlocks(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, itemID, intentID, sellerID, buyerID := agreedNegotiation(t, db, "rb1")
	r := NewReportRepository(db)
	// 当事者は、取引・交渉・会話のどれからでも分かる
	if b, s, err := r.Parties(ctx, domain.ReportNegotiation, negID); err != nil || b != buyerID || s != sellerID {
		t.Fatalf("parties = %d %d %v", b, s, err)
	}
	var convID uint64
	_ = db.QueryRow(`SELECT id FROM conversations WHERE negotiation_id = ?`, negID).Scan(&convID)
	if b, s, err := r.Parties(ctx, domain.ReportConversation, convID); err != nil || b != buyerID || s != sellerID {
		t.Errorf("conversation parties = %d %d %v", b, s, err)
	}
	if _, _, err := r.Parties(ctx, domain.ReportOrder, 999999); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing order: %v", err)
	}

	// 避けない通報は、記録だけ。交渉はそのまま
	id, err := r.Create(ctx, domain.Report{ReporterID: buyerID, TargetType: domain.ReportNegotiation, TargetID: negID, ReasonCode: "suspicious", Note: "返事が変です"}, 0)
	if err != nil || id == 0 {
		t.Fatal(err)
	}
	var blocks int
	_ = db.QueryRow(`SELECT COUNT(*) FROM user_blocks`).Scan(&blocks)
	if n, _ := NewNegotiationRepository(db).Find(ctx, negID); blocks != 0 || n.Status != domain.NegAgreed {
		t.Fatalf("report only: blocks=%d status=%s", blocks, n.Status)
	}

	// 「今後取引しない」→ 進行中の交渉は不成立になり、双方が募集中に戻る。お知らせは「まとまりませんでした」と同じ
	if _, err := r.Create(ctx, domain.Report{ReporterID: buyerID, TargetType: domain.ReportNegotiation, TargetID: negID, ReasonCode: "abusive"}, sellerID); err != nil {
		t.Fatal(err)
	}
	// 同じ相手をもう一度避けても、エラーにしない
	if _, err := r.Create(ctx, domain.Report{ReporterID: buyerID, TargetType: domain.ReportNegotiation, TargetID: negID, ReasonCode: "other"}, sellerID); err != nil {
		t.Fatalf("block twice: %v", err)
	}
	n, _ := NewNegotiationRepository(db).Find(ctx, negID)
	item, _ := NewItemRepository(db).FindDetail(ctx, itemID)
	intent, _ := NewIntentRepository(db).Find(ctx, intentID)
	if n.Status != domain.NegFailed || item.Status != domain.ItemActive || intent.Status != domain.IntentActive {
		t.Errorf("after block: neg=%s item=%s intent=%s", n.Status, item.Status, intent.Status)
	}
	var failed, kinds int
	_ = db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT user_id) FROM notifications WHERE type = 'failed' AND ref_id = ?`, negID).Scan(&failed, &kinds)
	// ふつうの「まとまりませんでした」が購入者にだけ出る（出品者には、1人ずつの結果は知らせない。避けられたことも伝わらない）
	var toBuyer int
	_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE type = 'failed' AND ref_id = ? AND user_id = ?`, negID, buyerID).Scan(&toBuyer)
	if failed != 1 || kinds != 1 || toBuyer != 1 {
		t.Errorf("only the buyer gets the ordinary 'no agreement' notice: %d (to buyer %d)", failed, toBuyer)
	}
	var reports int
	_ = db.QueryRow(`SELECT COUNT(*) FROM reports WHERE reporter_id = ?`, buyerID).Scan(&reports)
	_ = db.QueryRow(`SELECT COUNT(*) FROM user_blocks WHERE blocker_id = ? AND blocked_id = ?`, buyerID, sellerID).Scan(&blocks)
	if reports != 3 || blocks != 1 {
		t.Errorf("reports=%d blocks=%d", reports, blocks)
	}

	// 避けている組み合わせは、どちら向きの候補にも出ない（避けた側の探しもの → 相手の出品、相手の出品 → 避けた側の探しもの）
	m := NewMatchRepository(db)
	img, _ := NewItemImageRepository(db).Create(ctx, domain.ItemImage{OwnerID: sellerID, ObjectName: "rb-2.jpg", Kind: domain.ImageMain})
	other, _ := NewItemRepository(db).Create(ctx, domain.Item{OwnerID: sellerID, CategoryID: 106, Name: "別の充電器", Condition: domain.ConditionGood,
		MinPrice: u32(5000), NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true}, nil, []uint64{img.ID})
	want, _ := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: buyerID, OriginalText: "別の探しもの", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	if c, err := m.CandidateIntents(ctx, domain.Item{ID: other.ID, OwnerID: sellerID, CategoryID: 106}, []uint32{106, 105, 100}, 10, 3); err != nil || len(c) != 0 {
		t.Errorf("item -> blocked buyer's intents = %d %v", len(c), err)
	}
	if c, err := m.CandidateItems(ctx, want, []uint32{105, 106, 107, 108, 109}, 10, 5); err != nil || len(c) != 0 {
		t.Errorf("intent -> blocked seller's items = %d %v", len(c), err)
	}
	// ほかの人とは、いままでどおり組み合わせる
	third, _ := NewUserRepository(db).Create(ctx, domain.User{FirebaseUID: "rb-third", Email: "t@x", DisplayName: "t", Role: domain.RoleUser})
	theirs, _ := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: third.ID, OriginalText: "充電器", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	if c, _ := m.CandidateIntents(ctx, domain.Item{ID: other.ID, OwnerID: sellerID, CategoryID: 106}, []uint32{106, 105, 100}, 10, 3); len(c) != 1 || c[0].ID != theirs.ID {
		t.Errorf("other users are still candidates: %+v", c)
	}
	if c, _ := m.CandidateItems(ctx, theirs, []uint32{105, 106, 107, 108, 109}, 10, 5); len(c) != 2 { // 戻ってきた出品と、別の出品
		t.Errorf("third user's candidates = %d", len(c))
	}
}

// 評価: 取引が終わったあと（自動完了を含む）の14日間に、当事者がそれぞれ1回だけ。
// 公開されるのは、両方が評価し終えたときか、受け取りから14日たったとき。平均・件数・一覧は公開済みだけ。
func TestRatings(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	rv, tr, users := NewReviewRepository(db), NewTradeRepository(db), NewUserRepository(db)
	now := time.Now()
	publicBefore := domain.PublicBefore(now)
	// deliver は、まとまった交渉を購入・発送・受け取りまで進める
	deliver := func(suffix string) (orderID, sellerID, buyerID uint64) {
		negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, suffix)
		orderID, err := rv.Approve(ctx, negID, 5700, false, shipBy())
		if err != nil {
			t.Fatal(err)
		}
		_ = rv.Ship(ctx, orderID, sellerID, autoAt())
		if ok, err := tr.AutoComplete(ctx, orderID); err != nil || !ok { // 自動完了で終わった取引も評価できる
			t.Fatal(err)
		}
		return orderID, sellerID, buyerID
	}
	summary := func(id uint64) (float64, int) {
		avg, n, err := users.RatingSummary(ctx, id, publicBefore)
		if err != nil {
			t.Fatal(err)
		}
		return avg, n
	}

	negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, "rt1")
	orderID, err := rv.Approve(ctx, negID, 5700, false, shipBy())
	if err != nil {
		t.Fatal(err)
	}
	five := domain.Rating{Stars: 5, Comment: "丁寧な梱包でした"}
	// 終わる前（発送待ち・発送済み）は評価できない
	if err := tr.Rate(ctx, orderID, buyerID, five, now); !errors.Is(err, domain.ErrNotDelivered) {
		t.Errorf("before shipping: %v", err)
	}
	_ = rv.Ship(ctx, orderID, sellerID, autoAt())
	if err := tr.Rate(ctx, orderID, buyerID, five, now); !errors.Is(err, domain.ErrNotDelivered) {
		t.Errorf("before delivery: %v", err)
	}
	if err := tr.Receive(ctx, orderID, buyerID); err != nil {
		t.Fatal(err)
	}
	if err := tr.Rate(ctx, orderID, 999999, five, now); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("outsider: %v", err)
	}
	if err := tr.Rate(ctx, 999999, buyerID, five, now); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("missing order: %v", err)
	}
	if err := tr.Rate(ctx, orderID, buyerID, five, now); err != nil {
		t.Fatal(err)
	}
	if err := tr.Rate(ctx, orderID, buyerID, domain.Rating{Stars: 1}, now); !errors.Is(err, domain.ErrAlreadyRated) {
		t.Errorf("second rating: %v", err)
	}
	if mine, _ := tr.RatingBy(ctx, orderID, buyerID); mine == nil || mine.Stars != 5 || mine.Comment != "丁寧な梱包でした" {
		t.Errorf("my rating = %+v", mine)
	}
	if theirs, _ := tr.RatingBy(ctx, orderID, sellerID); theirs != nil {
		t.Errorf("the seller has not rated: %+v", theirs)
	}

	// 片方だけのとき: まだ公開されない（平均・件数・一覧に数えない）
	if _, n := summary(sellerID); n != 0 {
		t.Errorf("one-sided rating must stay hidden: count = %d", n)
	}
	if list, _ := users.ReceivedRatings(ctx, sellerID, publicBefore, 5); len(list) != 0 {
		t.Errorf("one-sided rating must not be listed: %+v", list)
	}
	// 両方そろうと公開される。どちらの評価も、評価された人のものとして出る
	if err := tr.Rate(ctx, orderID, sellerID, domain.Rating{Stars: 4}, now); err != nil {
		t.Fatal(err)
	}
	if avg, n := summary(sellerID); avg != 5 || n != 1 {
		t.Errorf("seller summary = %v %d", avg, n)
	}
	if avg, n := summary(buyerID); avg != 4 || n != 1 {
		t.Errorf("buyer summary = %v %d", avg, n)
	}
	got, _ := users.ReceivedRatings(ctx, sellerID, publicBefore, 5)
	if len(got) != 1 || got[0].Stars != 5 || got[0].Comment != "丁寧な梱包でした" || got[0].Role != domain.SideSeller || got[0].ItemName != "充電器" || got[0].CreatedAt.IsZero() {
		t.Errorf("seller's received ratings = %+v", got)
	}
	if got, _ := users.ReceivedRatings(ctx, buyerID, publicBefore, 5); len(got) != 1 || got[0].Role != domain.SideBuyer || got[0].Comment != "" {
		t.Errorf("buyer's received ratings = %+v", got)
	}

	// 別の取引で、購入者だけが評価した（星1）。受け付け中は見えず、14日たつと見える
	order2, seller2, buyer2 := deliver("rt2")
	if err := tr.Rate(ctx, order2, buyer2, domain.Rating{Stars: 1, Comment: "届くのが遅かったです"}, now); err != nil {
		t.Fatal(err)
	}
	if _, n := summary(seller2); n != 0 {
		t.Errorf("hidden while the other side can still rate: %d", n)
	}
	if _, err := db.Exec(`UPDATE orders SET delivered_at = ? WHERE id = ?`, now.Add(-domain.RateWindow-time.Hour).UTC(), order2); err != nil {
		t.Fatal(err)
	}
	if avg, n := summary(seller2); avg != 1 || n != 1 {
		t.Errorf("public after 14 days: %v %d", avg, n)
	}
	if got, _ := users.ReceivedRatings(ctx, seller2, publicBefore, 5); len(got) != 1 || got[0].Stars != 1 {
		t.Errorf("listed after 14 days: %+v", got)
	}
	// 受け付けが終わったあとは、評価できない（相手の評価を見てから付けることはできない）
	if err := tr.Rate(ctx, order2, seller2, five, now); !errors.Is(err, domain.ErrRatingClosed) {
		t.Errorf("rating after 14 days: %v", err)
	}

	// 平均は公開済みだけ: 同じ出品者が、公開済みの星5と星2、未公開の星1をもらう → 平均 3.5・2件
	var third, thirdItem uint64
	for i, stars := range []uint8{2, 1} {
		// 新しい購入者との取引を作る（出品者は sellerID に付け替える）
		o, s, b := deliver(fmt.Sprintf("rt%d", 3+i))
		if _, err := db.Exec(`UPDATE orders SET seller_id = ? WHERE id = ?`, sellerID, o); err != nil {
			t.Fatal(err)
		}
		if err := tr.Rate(ctx, o, b, domain.Rating{Stars: stars}, now); err != nil {
			t.Fatal(err)
		}
		if i == 0 { // 1件目だけ、出品者も評価して公開する
			if err := tr.Rate(ctx, o, sellerID, domain.Rating{Stars: 5}, now); err != nil {
				t.Fatal(err)
			}
		}
		third, thirdItem = s, o
	}
	if avg, n := summary(sellerID); avg != 3.5 || n != 2 {
		t.Errorf("average counts public ratings only: %v %d", avg, n)
	}
	// 新しい順。件数の上限が効く
	if got, _ := users.ReceivedRatings(ctx, sellerID, publicBefore, 5); len(got) != 2 || got[0].Stars != 2 || got[1].Stars != 5 {
		t.Errorf("newest first: %+v", got)
	}
	if got, _ := users.ReceivedRatings(ctx, sellerID, publicBefore, 1); len(got) != 1 {
		t.Errorf("limit: %+v", got)
	}
	// 「探す」「売る」タブ用: 終わった取引のうち、まだ自分が評価していないもの（受け取りが since 以降）
	ag := NewAgentRepository(db)
	o5, s5, b5 := deliver("rt5")
	since := domain.PublicBefore(now)
	for _, uid := range []uint64{s5, b5} {
		d, err := ag.UnratedDeals(ctx, uid, since)
		if err != nil || len(d) != 1 || d[0].OrderID != o5 || d[0].OrderStatus != domain.OrderDelivered || d[0].DeliveredAt == nil || d[0].OrderPrice != 5700 {
			t.Fatalf("unrated deals of %d = %+v %v", uid, d, err)
		}
	}
	// 評価すると、その人の分だけ消える。相手の分は残る
	if err := tr.Rate(ctx, o5, b5, domain.Rating{Stars: 5}, now); err != nil {
		t.Fatal(err)
	}
	if d, _ := ag.UnratedDeals(ctx, b5, since); len(d) != 0 {
		t.Errorf("rated deals must not be listed: %+v", d)
	}
	if d, _ := ag.UnratedDeals(ctx, s5, since); len(d) != 1 {
		t.Errorf("the partner still has to rate: %+v", d)
	}
	// 受け取りから14日を過ぎたものは出さない。終わった取引は、ふつうの「進行中」には出ない
	if d, _ := ag.UnratedDeals(ctx, s5, now.Add(time.Hour)); len(d) != 0 {
		t.Errorf("deals delivered before 'since' must not be listed: %+v", d)
	}
	if d, _ := ag.ActiveDeals(ctx, s5); len(d) != 0 {
		t.Errorf("a delivered deal is not active: %+v", d)
	}
	// 評価のない人は、0件（空の並び）
	if got, err := users.ReceivedRatings(ctx, third, publicBefore, 5); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no ratings = %+v %v", got, err)
	}
	_ = thirdItem
}

// 出品した商品に、あとから写真を足す。項目が埋まったら、お願いを片づけて探し直す。
func TestItemAddImages(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewUserRepository(db)
	owner, _ := users.Create(ctx, domain.User{FirebaseUID: "ai-o", Email: "o@x", DisplayName: "o", Role: domain.RoleUser})
	other, _ := users.Create(ctx, domain.User{FirebaseUID: "ai-x", Email: "x@x", DisplayName: "x", Role: domain.RoleUser})
	imgs, r := NewItemImageRepository(db), NewItemRepository(db)
	img := func(uid uint64, name string) uint64 {
		i, err := imgs.Create(ctx, domain.ItemImage{OwnerID: uid, ObjectName: name, Kind: domain.ImageLabel})
		if err != nil {
			t.Fatal(err)
		}
		return i.ID
	}
	attrs := domain.WithPSEMark([]domain.Attribute{{Key: "model", Status: domain.StatusUnknown}}, nil)
	it, err := r.Create(ctx, domain.Item{OwnerID: owner.ID, CategoryID: 106, Name: "充電器", Condition: domain.ConditionGood, MinPrice: u32(3000),
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true, RestrictionCode: domain.CodeBattery}, attrs, []uint64{img(owner.ID, "m.jpg")})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := r.FindDetail(ctx, it.ID)
	if !d.HasRequest || len(d.Images) != 1 {
		t.Fatalf("fixture = %+v", d)
	}
	jobs := func(typ string) (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = ? AND ref_id = ?`, typ, it.ID).Scan(&n)
		return
	}
	// 交渉に進まなかった判定を1つ置いておく（項目が変わったら消える）
	in, _ := NewIntentRepository(db).Create(ctx, domain.Intent{UserID: other.ID, OriginalText: "充電器", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
		Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
	if _, err := NewMatchRepository(db).SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchPossible, UnconfirmedKeys: []string{"model"}}); err != nil {
		t.Fatal(err)
	}
	matches := func() (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM matches WHERE item_id = ?`, it.ID).Scan(&n)
		return
	}
	research := jobs("research_item")

	// 項目を変えずに写真だけ足す: 並びの最後に付く。お願い・判定はそのまま、探し直しもしない
	a, b := img(owner.ID, "a.jpg"), img(owner.ID, "b.jpg")
	if err := r.AddImages(ctx, it.ID, owner.ID, []uint64{a, b}, nil, nil); err != nil {
		t.Fatal(err)
	}
	d2, _ := r.FindDetail(ctx, it.ID)
	if len(d2.Images) != 3 || d2.Images[1].ID != a || d2.Images[2].ID != b || !d2.HasRequest || d2.Version != d.Version+1 || matches() != 1 || jobs("research_item") != research {
		t.Fatalf("photos only = %+v matches=%d", d2.Images, matches())
	}
	// 使えない写真: もう使った写真・他人の写真。1枚でもだめなら、どれも足さない
	c := img(owner.ID, "c.jpg")
	for name, ids := range map[string][]uint64{"used": {c, a}, "someone else's": {c, img(other.ID, "x.jpg")}} {
		if err := r.AddImages(ctx, it.ID, owner.ID, ids, nil, nil); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if d3, _ := r.FindDetail(ctx, it.ID); len(d3.Images) != 3 {
		t.Errorf("a failed add must not attach anything: %d", len(d3.Images))
	}
	// 他人の出品には足せない
	if err := r.AddImages(ctx, it.ID, other.ID, []uint64{img(other.ID, "y.jpg")}, nil, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("other user's item: %v", err)
	}

	// 項目が埋まった: 項目を置きかえ、お願いを片づけ、交渉に進まなかった判定を消して、下調べからやり直す
	model, yes, src := "A1651", domain.PSEMarkPresent, domain.SourcePhoto
	filled := []domain.Attribute{{Key: "model", Value: &model, Status: domain.StatusObserved, Source: &src},
		{Key: domain.PSEMarkKey, Value: &yes, Status: domain.StatusObserved, Source: &src}}
	if err := r.AddImages(ctx, it.ID, owner.ID, []uint64{c}, &filled, []string{"model", domain.PSEMarkKey}); err != nil {
		t.Fatal(err)
	}
	d4, _ := r.FindDetail(ctx, it.ID)
	if len(d4.Images) != 4 || d4.HasRequest || len(d4.Attributes) != 2 || *d4.Attributes[0].Value != "A1651" || d4.Attributes[1].Status != domain.StatusObserved {
		t.Errorf("after filling = %+v request=%v", d4.Attributes, d4.HasRequest)
	}
	if matches() != 0 || jobs("research_item") != research+1 {
		t.Errorf("must search again: matches=%d research jobs %d -> %d", matches(), research, jobs("research_item"))
	}
	if d4.Name != d.Name || d4.CategoryID != d.CategoryID || d4.Condition != d.Condition || *d4.MinPrice != *d.MinPrice {
		t.Errorf("name, category, condition and price must not change: %+v", d4.Item)
	}

	// 合計20枚まで（いま4枚。17枚は足せない、16枚は足せる）
	var many []uint64
	for i := 0; i < 17; i++ {
		many = append(many, img(owner.ID, fmt.Sprintf("n%d.jpg", i)))
	}
	if err := r.AddImages(ctx, it.ID, owner.ID, many, nil, nil); !errors.Is(err, domain.ErrTooManyImages) {
		t.Errorf("21 photos: %v", err)
	}
	if err := r.AddImages(ctx, it.ID, owner.ID, many[:16], nil, nil); err != nil {
		t.Errorf("20 photos: %v", err)
	}
	// 売れた・削除した出品には足せない
	last := many[16]
	for status, want := range map[string]error{"sold": domain.ErrItemUnavailable, "deleted": domain.ErrItemUnavailable} {
		if _, err := db.Exec(`UPDATE items SET status = ? WHERE id = ?`, status, it.ID); err != nil {
			t.Fatal(err)
		}
		if err := r.AddImages(ctx, it.ID, owner.ID, []uint64{last}, nil, nil); !errors.Is(err, want) {
			t.Errorf("%s: %v", status, err)
		}
	}
}

// 金額を相談中の出品にも、写真を足せる: 項目は置きかわるが、探し直しはしない。交渉に進まなかった組み合わせの判定だけを消す。
// 進行中の交渉の「確かめられなかった項目」から、確認済みになったものが外れる。まとまったあとは足せない。
func TestItemAddImages_WhileNegotiating(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	users := NewUserRepository(db)
	seller, _ := users.Create(ctx, domain.User{FirebaseUID: "an-s", Email: "s@x", DisplayName: "s", Role: domain.RoleUser})
	buyer, _ := users.Create(ctx, domain.User{FirebaseUID: "an-b", Email: "b@x", DisplayName: "b", Role: domain.RoleUser})
	third, _ := users.Create(ctx, domain.User{FirebaseUID: "an-t", Email: "t@x", DisplayName: "t", Role: domain.RoleUser})
	imgs, r := NewItemImageRepository(db), NewItemRepository(db)
	img := func(name string) uint64 {
		i, _ := imgs.Create(ctx, domain.ItemImage{OwnerID: seller.ID, ObjectName: name, Kind: domain.ImageLabel})
		return i.ID
	}
	attrs := domain.WithPSEMark([]domain.Attribute{{Key: "model", Status: domain.StatusUnknown}}, nil)
	it, err := r.Create(ctx, domain.Item{OwnerID: seller.ID, CategoryID: 106, Name: "充電器", Condition: domain.ConditionGood, MinPrice: u32(5000),
		NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true, RestrictionCode: domain.CodeBattery}, attrs, []uint64{img("an-m.jpg")})
	if err != nil {
		t.Fatal(err)
	}
	intents, m := NewIntentRepository(db), NewMatchRepository(db)
	newIntent := func(uid uint64) domain.Intent {
		in, _ := intents.Create(ctx, domain.Intent{UserID: uid, OriginalText: "充電器", MaxPrice: 7000, NegotiationStyle: domain.StyleBalanced,
			Status: domain.IntentActive, Conditions: domain.IntentConditions{CategoryID: 105, DesiredCondition: domain.ConditionFair}})
		return in
	}
	in := newIntent(buyer.ID)
	// 交渉の相手とは「一致の可能性あり」（型番・大きさ・PSE マークが確かめられなかった）。ほかの人とは、交渉に進まなかった判定がある
	matchID, _ := m.SaveMatch(ctx, it.ID, in.ID, domain.MatchJudgement{Status: domain.MatchPossible, UnconfirmedKeys: []string{"model", "大きさ", "PSEマーク"}})
	thirdIntent := newIntent(third.ID)
	if _, err := m.SaveMatch(ctx, it.ID, thirdIntent.ID, domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}}); err != nil {
		t.Fatal(err)
	}
	negID, res, err := m.StartNegotiation(ctx, domain.Candidate{MatchID: matchID, ItemID: it.ID, IntentID: in.ID}, 4, domain.MatchLimits{})
	ok := res == domain.StartOK
	if err != nil || !ok {
		t.Fatal(err)
	}
	count := func(q string, args ...any) (n int) {
		_ = db.QueryRow(q, args...).Scan(&n)
		return
	}
	matches := func() int { return count(`SELECT COUNT(*) FROM matches WHERE item_id = ?`, it.ID) }
	jobs := func() int {
		return count(`SELECT COUNT(*) FROM jobs WHERE ref_id = ? AND type IN ('research_item','match_item')`, it.ID)
	}
	jobsBefore := jobs()
	d, _ := r.FindDetail(ctx, it.ID)
	if d.Status != domain.ItemActive || d.NegotiatingCount != 1 || d.NegotiationStatus != domain.NegRunning || !d.HasRequest {
		t.Fatalf("fixture = %s %s", d.Status, d.NegotiationStatus)
	}

	// 相談中に写真を足して、型番と PSE マークが確認済みになる
	model, yes, src := "A1651", domain.PSEMarkPresent, domain.SourcePhoto
	filled := []domain.Attribute{{Key: "model", Value: &model, Status: domain.StatusObserved, Source: &src},
		{Key: domain.PSEMarkKey, Value: &yes, Status: domain.StatusObserved, Source: &src}}
	if err := r.AddImages(ctx, it.ID, seller.ID, []uint64{img("an-l.jpg")}, &filled, []string{"model", domain.PSEMarkKey}); err != nil {
		t.Fatalf("adding photos while negotiating: %v", err)
	}
	d2, _ := r.FindDetail(ctx, it.ID)
	if len(d2.Images) != 2 || d2.NegotiatingCount != 1 || d2.HasRequest || *d2.Attributes[0].Value != "A1651" || d2.Version != d.Version+1 {
		t.Errorf("after adding = %+v", d2)
	}
	// 交渉はそのまま続く。探し直しの仕事は積まない。
	// 交渉に進まなかった組み合わせの判定（不一致）だけが消え、進行中の交渉の判定は残る
	n, _ := NewNegotiationRepository(db).Find(ctx, negID)
	if n.Status != domain.NegRunning || matches() != 1 || jobs() != jobsBefore {
		t.Errorf("negotiation=%s matches=%d jobs %d -> %d", n.Status, matches(), jobsBefore, jobs())
	}
	if count(`SELECT COUNT(*) FROM matches WHERE id = ?`, matchID) != 1 || count(`SELECT COUNT(*) FROM matches WHERE item_id = ? AND purchase_intent_id = ?`, it.ID, thirdIntent.ID) != 0 {
		t.Errorf("only the judgement that did not lead to a negotiation must be forgotten")
	}
	// 項目が変わらない写真（attrs が nil）では、判定は消さない
	if _, err := m.SaveMatch(ctx, it.ID, thirdIntent.ID, domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}}); err != nil {
		t.Fatal(err)
	}
	if err := r.AddImages(ctx, it.ID, seller.ID, []uint64{img("an-n.jpg")}, nil, nil); err != nil || matches() != 2 || jobs() != jobsBefore {
		t.Errorf("photo without new attributes: %v matches=%d jobs %d -> %d", err, matches(), jobsBefore, jobs())
	}
	// もう一度、項目が埋まる写真を足すと消える → 交渉が不成立で募集中に戻ったあと、前に「不一致」だった相手を判定し直せる
	if err := r.AddImages(ctx, it.ID, seller.ID, []uint64{img("an-o.jpg")}, &filled, []string{"model"}); err != nil || matches() != 1 {
		t.Errorf("second fill: %v matches=%d", err, matches())
	}
	// 購入の確認に出す「確かめられなかった項目」から、確認済みになったもの（キーでも表示名でも）が外れる。自由項目は残る
	rv := NewReviewRepository(db)
	if _, _, unconfirmed, err := rv.Approvals(ctx, negID); err != nil || len(unconfirmed) != 1 || unconfirmed[0] != "大きさ" {
		t.Errorf("unconfirmed = %v %v", unconfirmed, err)
	}

	// まとまったあと（購入者の手続きを待っている間）は足せない。何も変わらない
	p := uint32(5700)
	exp := time.Now().Add(time.Hour)
	if err := NewNegotiationRepository(db).Record(ctx, negID, domain.SideBuyer, 0, domain.Move{Action: domain.ActAccept, Price: 5700, Message: "ok"}, "v1",
		domain.Outcome{Status: domain.NegAgreed, Round: 1, Agreed: &p}, &exp); err != nil {
		t.Fatal(err)
	}
	if err := r.AddImages(ctx, it.ID, seller.ID, []uint64{img("an-x.jpg")}, nil, nil); !errors.Is(err, domain.ErrItemNegotiating) {
		t.Errorf("after the agreement: %v", err)
	}
	if d3, _ := r.FindDetail(ctx, it.ID); len(d3.Images) != 4 || d3.NegotiationStatus != domain.NegAgreed {
		t.Errorf("nothing may change after the agreement: %d photos, %s", len(d3.Images), d3.NegotiationStatus)
	}
	// 見送りで募集中に戻ったら、また足せる（こんどは探し直す）
	if err := rv.Decline(ctx, negID); err != nil {
		t.Fatal(err)
	}
	if err := r.AddImages(ctx, it.ID, seller.ID, []uint64{img("an-y.jpg")}, nil, nil); err != nil {
		t.Errorf("active again: %v", err)
	}
	// 募集中に戻ったとき、前に「不一致」とされた相手の判定は残っていない（探し直しで、もう一度判定される）
	if st, _ := r.FindDetail(ctx, it.ID); st.Status != domain.ItemActive || count(`SELECT COUNT(*) FROM matches WHERE item_id = ? AND purchase_intent_id = ?`, it.ID, thirdIntent.ID) != 0 {
		t.Errorf("after the negotiation failed: status=%s, the old judgement must be gone", st.Status)
	}
}

// 出品・探しものの詳細の conversation_id: 金額がまとまったあとの、いま有効なやりとり。
// まとまる前・見送ったあと・取り消したあとは nil。探しものの一覧でも、まとめて1回で読んで返す。
func TestActiveConversationOfItemAndIntent(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	items, intents, tr := NewItemRepository(db), NewIntentRepository(db), NewTradeRepository(db)
	check := func(label string, itemID, intentID, buyerID uint64, want uint64) {
		t.Helper()
		d, err := items.FindDetail(ctx, itemID)
		if err != nil {
			t.Fatal(err)
		}
		it, err := intents.Find(ctx, intentID)
		if err != nil {
			t.Fatal(err)
		}
		list, err := intents.ListByUser(ctx, buyerID)
		if err != nil || len(list) != 1 {
			t.Fatalf("%s: list = %+v %v", label, list, err)
		}
		for name, got := range map[string]*uint64{"item": d.ConversationID, "intent": it.ConversationID, "intent list": list[0].ConversationID} {
			switch {
			case want == 0 && got != nil:
				t.Errorf("%s: %s conversation = %d, want nil", label, name, *got)
			case want != 0 && (got == nil || *got != want):
				t.Errorf("%s: %s conversation = %v, want %d", label, name, got, want)
			}
		}
	}
	convOf := func(negID uint64) (id uint64) {
		_ = db.QueryRow(`SELECT id FROM conversations WHERE negotiation_id = ?`, negID).Scan(&id)
		return
	}

	// 金額がまとまった（確認待ち）→ 購入 → 発送 → 受け取りまで、同じやりとり
	negID, itemID, intentID, _, buyerID := agreedNegotiation(t, db, "31")
	conv := convOf(negID)
	if conv == 0 {
		t.Fatal("no conversation on agree")
	}
	check("agreed", itemID, intentID, buyerID, conv)
	if err := tr.SetAddress(ctx, buyerID, domain.Address{RecipientName: "山田 花子", PostalCode: "100-0001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1", Phone: "090-1234-5678"}); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetPayment(ctx, buyerID, domain.PayCard, "VISA ・・・・1234"); err != nil {
		t.Fatal(err)
	}
	orderID, err := NewReviewRepository(db).Approve(ctx, negID, 5700, true, shipBy())
	if err != nil {
		t.Fatal(err)
	}
	check("ordered", itemID, intentID, buyerID, conv)
	// 取り消しが成立したら、出品も探しものも、また相手を探す。前の相手とのやりとりは出さない
	if err := requestCancel(tr, orderID, domain.SideBuyer, "間違えました"); err != nil {
		t.Fatal(err)
	}
	if err := tr.RespondCancel(ctx, orderID, domain.SideSeller, true); err != nil {
		t.Fatal(err)
	}
	check("cancelled", itemID, intentID, buyerID, 0)

	// 見送った（まとまらずに終わった）やりとりは出さない
	negID2, itemID2, intentID2, _, buyerID2 := agreedNegotiation(t, db, "32")
	check("agreed 2", itemID2, intentID2, buyerID2, convOf(negID2))
	if err := NewReviewRepository(db).Decline(ctx, negID2); err != nil {
		t.Fatal(err)
	}
	check("declined", itemID2, intentID2, buyerID2, 0)
}

// 会話は、まとまった金額と取引の状態（メッセージの画面に出す）を持つ。
func TestConversationPriceAndOrderState(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, "41")
	cr, tr := NewConversationRepository(db), NewTradeRepository(db)
	var convID uint64
	_ = db.QueryRow(`SELECT id FROM conversations WHERE negotiation_id = ?`, negID).Scan(&convID)

	// 確認待ち: 合意した金額。取引はまだない
	c, err := cr.Find(ctx, convID)
	if err != nil || c.Price == nil || *c.Price != 5700 || c.OrderStatus != "" || c.ShipDeadline != nil || c.CancelRequestedBy != nil {
		t.Fatalf("agreed conversation = %+v %v", c, err)
	}
	// 購入 → 発送待ち: 取引の金額と発送の期限
	if err := tr.SetAddress(ctx, buyerID, domain.Address{RecipientName: "山田 花子", PostalCode: "100-0001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1", Phone: "090-1234-5678"}); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetPayment(ctx, buyerID, domain.PayCard, "VISA ・・・・1234"); err != nil {
		t.Fatal(err)
	}
	orderID, err := NewReviewRepository(db).Approve(ctx, negID, 5700, true, shipBy())
	if err != nil {
		t.Fatal(err)
	}
	c, _ = cr.Find(ctx, convID)
	if c.OrderID != orderID || c.Price == nil || *c.Price != 5700 || c.OrderStatus != domain.OrderAwaitingShipment || c.ShipDeadline == nil {
		t.Errorf("ordered conversation = %+v", c)
	}
	// 一覧でも同じ項目が入る
	list, err := cr.ListByUser(ctx, sellerID)
	if err != nil || len(list) != 1 || list[0].Price == nil || *list[0].Price != 5700 || list[0].OrderStatus != domain.OrderAwaitingShipment {
		t.Errorf("list = %+v %v", list, err)
	}
	// 取り消しの申請中 → 取り消し
	if err := requestCancel(tr, orderID, domain.SideBuyer, "間違えました"); err != nil {
		t.Fatal(err)
	}
	c, _ = cr.Find(ctx, convID)
	if c.CancelRequestedBy == nil || *c.CancelRequestedBy != domain.SideBuyer {
		t.Errorf("cancel requested = %+v", c)
	}
	if err := tr.RespondCancel(ctx, orderID, domain.SideSeller, true); err != nil {
		t.Fatal(err)
	}
	c, _ = cr.Find(ctx, convID)
	if c.OrderStatus != domain.OrderCancelled || !c.Open() || c.Price == nil {
		t.Errorf("cancelled = %+v", c)
	}

	// 見送った会話: まとまった金額は出さない
	negID2, _, _, _, _ := agreedNegotiation(t, db, "42")
	if err := NewReviewRepository(db).Decline(ctx, negID2); err != nil {
		t.Fatal(err)
	}
	var conv2 uint64
	_ = db.QueryRow(`SELECT id FROM conversations WHERE negotiation_id = ?`, negID2).Scan(&conv2)
	if c, err := cr.Find(ctx, conv2); err != nil || c.Price != nil || c.Open() {
		t.Errorf("declined conversation = %+v %v", c, err)
	}
}

// 返信アシストに渡すもの: 直近のメッセージは、新しい10通を古い順に返す。取引の段階は、会話の状態から決まる。
func TestRecentMessagesAndReplyStage(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	negID, _, _, sellerID, buyerID := agreedNegotiation(t, db, "43")
	cr, tr := NewConversationRepository(db), NewTradeRepository(db)
	var convID uint64
	_ = db.QueryRow(`SELECT id FROM conversations WHERE negotiation_id = ?`, negID).Scan(&convID)
	stage := func() domain.ReplyStage {
		c, err := cr.Find(ctx, convID)
		if err != nil {
			t.Fatal(err)
		}
		return domain.ReplyStageOf(c)
	}

	if ms, err := cr.RecentMessages(ctx, convID, 10); err != nil || len(ms) != 0 {
		t.Fatalf("no messages yet: %v %v", ms, err)
	}
	for i := 1; i <= 12; i++ {
		sender := buyerID
		if i%2 == 0 {
			sender = sellerID
		}
		if _, err := cr.Send(ctx, domain.Message{ConversationID: convID, SenderID: sender, Body: fmt.Sprintf("m%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	ms, err := cr.RecentMessages(ctx, convID, 10)
	if err != nil || len(ms) != 10 || ms[0].Body != "m3" || ms[9].Body != "m12" || ms[0].SenderID != buyerID || ms[9].SenderID != sellerID {
		t.Fatalf("recent messages = %+v %v", ms, err)
	}
	// 読んでも、新着メッセージのお知らせは既読にならない（文案を作るだけ）
	var unread int
	_ = db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE type = 'message' AND read_at IS NULL`).Scan(&unread)
	if unread == 0 {
		t.Errorf("reading recent messages must not mark notifications as read")
	}

	if got := stage(); got != domain.ReplyBeforePurchase {
		t.Errorf("agreed: stage = %s", got)
	}
	if err := tr.SetAddress(ctx, buyerID, domain.Address{RecipientName: "山田 花子", PostalCode: "100-0001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1", Phone: "090-1234-5678"}); err != nil {
		t.Fatal(err)
	}
	if err := tr.SetPayment(ctx, buyerID, domain.PayCard, "VISA ・・・・1234"); err != nil {
		t.Fatal(err)
	}
	orderID, err := NewReviewRepository(db).Approve(ctx, negID, 5700, true, shipBy())
	if err != nil {
		t.Fatal(err)
	}
	if got := stage(); got != domain.ReplyAwaitingShipment {
		t.Errorf("ordered: stage = %s", got)
	}
	if err := requestCancel(tr, orderID, domain.SideBuyer, "間違えました"); err != nil {
		t.Fatal(err)
	}
	if got := stage(); got != domain.ReplyCancelRequested {
		t.Errorf("cancel requested: stage = %s", got)
	}
	if err := tr.RespondCancel(ctx, orderID, domain.SideSeller, true); err != nil {
		t.Fatal(err)
	}
	if got := stage(); got != domain.ReplyCancelled {
		t.Errorf("cancelled: stage = %s", got)
	}
}
