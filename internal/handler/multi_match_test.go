package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// 複数の相手と同時に交渉する（12/5 決定）ときの、API の形（フロントエンドとの約束）と、見せてはいけないもの。

// GET /intents/{id}・GET /me/intents は、探しものごとに、金額がまとまっている候補の件数（matched_count）・
// 相談中の件数（negotiating_count）と、候補の一覧（candidates）を返す。
// 商品名・金額・写真・期限は、金額がまとまった候補にだけ入る。相談中の候補は、交渉の ID と状態だけ。
func TestIntent_CandidatesShape(t *testing.T) {
	users := &memUsers{m: map[string]domain.User{}}
	u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	price := uint32(18000)
	deadline := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	intents := &refIntents{intent: domain.Intent{ID: 31, UserID: u.ID, OriginalText: "ダウンジャケットがほしい", MaxPrice: 20000,
		NegotiationStyle: domain.StyleBalanced, Status: domain.IntentActive,
		Candidates: []domain.IntentCandidate{
			{NegotiationID: 5, Status: domain.NegAgreed, ItemID: 9, ItemName: "モンベルのダウン", ItemImage: "items/9/a.jpg", AgreedPrice: &price, ExpiresAt: &deadline, Liked: true},
			{NegotiationID: 7, Status: domain.NegRunning, ItemID: 11, ItemName: "相談中の商品", ItemImage: "items/9/b.jpg"},
		}}}
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Intents: usecase.NewIntentUsecase(intents, photoCategories{}, nil, 0, time.Now)})

	check := func(name string, got map[string]any) {
		t.Helper()
		// 状態は、進行中の交渉が1件でもあれば negotiating（表示用。DB の状態は active のまま）
		if got["status"] != "negotiating" || got["matched_count"] != 1.0 || got["negotiating_count"] != 1.0 {
			t.Errorf("%s: status=%v matched_count=%v negotiating_count=%v", name, got["status"], got["matched_count"], got["negotiating_count"])
		}
		cands, _ := got["candidates"].([]any)
		if len(cands) != 2 {
			t.Fatalf("%s: candidates = %v", name, got["candidates"])
		}
		matched, talking := cands[0].(map[string]any), cands[1].(map[string]any)
		// item_id と liked は、いいね（12/7）に使う
		want := map[string]any{"negotiation_id": 5.0, "status": "matched", "item_id": 9.0, "liked": true, "item_name": "モンベルのダウン", "agreed_price": 18000.0,
			"image_url": "https://img.example/items/9/a.jpg", "expires_at": "2026-12-08T03:00:00Z"}
		if len(matched) != len(want) {
			t.Errorf("%s: matched candidate keys = %v", name, matched)
		}
		for k, v := range want {
			if matched[k] != v {
				t.Errorf("%s: matched.%s = %v, want %v", name, k, matched[k], v)
			}
		}
		// 相談中の候補: 商品名と写真は返す（12/7）。金額・期限は null（項目は必ずある）
		if talking["negotiation_id"] != 7.0 || talking["status"] != "negotiating" || talking["item_id"] != 11.0 || talking["liked"] != false || talking["item_name"] != "相談中の商品" || talking["image_url"] != "https://img.example/items/9/b.jpg" {
			t.Errorf("%s: talking candidate = %v", name, talking)
		}
		for _, k := range []string{"agreed_price", "expires_at"} {
			if v, ok := talking[k]; !ok || v != nil {
				t.Errorf("%s: talking.%s = %#v (present %v), want null", name, k, v, ok)
			}
		}
	}
	rec := do(h, http.MethodGet, "/intents/31", "token-v1", "")
	var one map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	check("detail", one)
	rec = do(h, http.MethodGet, "/me/intents", "token-v1", "")
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	check("list", list[0])

	// 候補がない探しもの: 件数は 0、candidates は []（null にしない）、状態は active
	intents.intent.Candidates = nil
	rec = do(h, http.MethodGet, "/intents/31", "token-v1", "")
	if !strings.Contains(rec.Body.String(), `"candidates":[]`) || !strings.Contains(rec.Body.String(), `"matched_count":0`) || !strings.Contains(rec.Body.String(), `"status":"active"`) {
		t.Errorf("no candidates: %s", rec.Body)
	}
}

// GET /items/{id}・GET /me/items は、出品ごとに、相談中の人数（negotiating_count）と、金額がまとまっている人数（matched_count）だけを返す。
// それぞれの購入希望者の金額は返さない。
func TestItem_CountsOnly(t *testing.T) {
	users := &memUsers{m: map[string]domain.User{}}
	u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	min := uint32(3000)
	item := domain.Item{ID: 21, OwnerID: u.ID, CategoryID: 106, Name: "充電器 65W", Condition: domain.ConditionGood, Description: "ケーブルなし。4,000円以下では売りません", Knowledge: "・最大出力65WのUSB-C充電器",
		MinPrice: &min, NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, AcceptOffers: true, NegotiatingCount: 3, MatchedCount: 2}
	items := &countItems{photoItems: photoItems{item: domain.ItemDetail{Item: item}}}
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Items: usecase.NewItemUsecase(items, photoImages{}, photoCategories{}, 0, time.Now)})

	rec := do(h, http.MethodGet, "/items/21", "token-v1", "")
	var one map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if one["negotiating_count"] != 3.0 || one["matched_count"] != 2.0 || one["status"] != "negotiating" {
		t.Errorf("detail = %s", rec.Body)
	}
	rec = do(h, http.MethodGet, "/me/items", "token-v1", "")
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if list[0]["negotiating_count"] != 3.0 || list[0]["matched_count"] != 2.0 || list[0]["status"] != "negotiating" {
		t.Errorf("list = %s", rec.Body)
	}
	for _, k := range []string{"agreed_price", "price", "candidates", "messages"} {
		if _, ok := list[0][k]; ok {
			t.Errorf("the item list must not carry %q: %s", k, rec.Body)
		}
	}
}

type countItems struct{ photoItems }

func (f *countItems) ListByOwner(context.Context, uint64) ([]domain.ItemSummary, error) {
	return []domain.ItemSummary{{Item: f.item.Item}}, nil
}

// sellerNegs は、1つの出品に対する、複数の購入希望者との交渉。
type sellerNegs struct {
	domain.NegotiationRepository
	rows map[uint64]domain.Negotiation
}

func (f *sellerNegs) Find(_ context.Context, id uint64) (domain.Negotiation, error) {
	n, ok := f.rows[id]
	if !ok {
		return domain.Negotiation{}, domain.ErrNotFound
	}
	return n, nil
}
func (f *sellerNegs) ListByUser(context.Context, uint64, int) ([]domain.Negotiation, error) {
	out := make([]domain.Negotiation, 0, len(f.rows))
	for _, id := range []uint64{5, 6, 7, 8} {
		if n, ok := f.rows[id]; ok {
			n.Messages = nil // 一覧は記録を含めない
			out = append(out, n)
		}
	}
	return out, nil
}
func (f *sellerNegs) RedoUsed(context.Context, uint64) (bool, error) { return false, nil }

type sellerReviews struct{ domain.ReviewRepository }

func (sellerReviews) Approvals(context.Context, uint64) (bool, bool, []string, error) {
	return false, true, []string{"大きさ"}, nil
}

// 出品者が GET /negotiations/{id}・GET /me/negotiations を呼んでも、まだ売れていない交渉の金額（提示額・まとまった金額）と発言は取れない。
// 売れた交渉（completed）だけ、金額と経過が見える。購入者には、今までどおり見える（写真は全枚数）。
func TestNegotiation_SellerCannotSeePricesBeforeSale(t *testing.T) {
	mem := &memUsers{m: map[string]domain.User{}}
	seller, _ := mem.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "売る人"})
	buyer, _ := mem.Create(context.Background(), domain.User{FirebaseUID: "v2", Email: "v2@example.com", DisplayName: "買う人"})
	users := chatUsers{memUsers: mem, byID: map[uint64]domain.User{seller.ID: seller, buyer.ID: buyer, 60: {ID: 60, DisplayName: "ほかの買う人"}}}
	min := uint32(3000)
	items := &photoItems{item: domain.ItemDetail{Item: domain.Item{ID: 21, OwnerID: seller.ID, CategoryID: 106, Name: "充電器 65W", Condition: domain.ConditionGood, Description: "ケーブルなし。4,000円以下では売りません", Knowledge: "・最大出力65WのUSB-C充電器",
		MinPrice: &min, NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive, NegotiatingCount: 1, MatchedCount: 2},
		Images: []domain.ItemImage{{ObjectName: "items/1/a.jpg", Kind: domain.ImageMain}, {ObjectName: "items/1/b.jpg", Kind: domain.ImageLabel},
			{ObjectName: "items/1/c.jpg", Kind: domain.ImageDamage}}}}
	msgs := func(prices ...uint32) []domain.NegotiationMessage {
		out := make([]domain.NegotiationMessage, 0, len(prices))
		for i, p := range prices {
			side := domain.SideBuyer
			if i%2 == 1 {
				side = domain.SideSeller
			}
			out = append(out, domain.NegotiationMessage{Side: side, Move: domain.Move{Action: domain.ActCounter, Price: p, Message: "ひみつの発言です", Reason: "ひみつの理由"}})
		}
		return out
	}
	p1, p2, p3 := uint32(41111), uint32(42222), uint32(43333)
	exp := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	negs := &sellerNegs{rows: map[uint64]domain.Negotiation{
		5: {ID: 5, ItemID: 21, IntentID: 31, BuyerID: buyer.ID, SellerID: seller.ID, Status: domain.NegAgreed, Round: 1, MaxRounds: 4, AgreedPrice: &p1, ExpiresAt: &exp, Messages: msgs(40111, 41111)},
		6: {ID: 6, ItemID: 21, IntentID: 32, BuyerID: 60, SellerID: seller.ID, Status: domain.NegRunning, Round: 1, MaxRounds: 4, NextTurn: domain.SideBuyer, Messages: msgs(42111, 42222)},
		7: {ID: 7, ItemID: 21, IntentID: 33, BuyerID: 60, SellerID: seller.ID, Status: domain.NegFailed, Round: 4, MaxRounds: 4, Messages: msgs(43111, 43333)},
		9: {ID: 9, ItemID: 21, IntentID: 35, BuyerID: buyer.ID, SellerID: seller.ID, Status: domain.NegCancelled, Round: 1, MaxRounds: 4, EndReason: domain.EndSoldOut},
		8: {ID: 8, ItemID: 21, IntentID: 34, BuyerID: 60, SellerID: seller.ID, Status: domain.NegCompleted, Round: 1, MaxRounds: 4, AgreedPrice: &p3, Messages: msgs(43222, 43333)},
	}}
	_ = p2
	uc := usecase.NewNegotiationUsecase(negs, items, &refIntents{}, photoCategories{}, nil, time.Now).WithReview(sellerReviews{}, users, false)
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true, Negotiations: uc})

	secrets := []string{"40111", "41111", "42111", "42222", "43111", "ひみつ"}
	for _, id := range []string{"5", "6", "7", "9"} {
		rec := do(h, http.MethodGet, "/negotiations/"+id, "token-v1", "")
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("negotiation %s: %d %s", id, rec.Code, rec.Body)
		}
		if got["role"] != "seller" || got["hidden"] != true || got["agreed_price"] != nil || got["expires_at"] != nil || len(got["messages"].([]any)) != 0 {
			t.Errorf("negotiation %s as the seller = %s", id, rec.Body)
		}
		// 相手の探しものの ID と、終わった理由は、出品者には返さない（項目は null である）
		if v, ok := got["intent_id"]; !ok || v != nil {
			t.Errorf("negotiation %s: intent_id = %#v for the seller, want null", id, v)
		}
		if v, ok := got["end_reason"]; !ok || v != nil {
			t.Errorf("negotiation %s: end_reason = %#v for the seller, want null", id, v)
		}
		if _, ok := got["review"]; ok {
			t.Errorf("negotiation %s: the seller must not get the review before the sale: %s", id, rec.Body)
		}
		for _, s := range secrets {
			if strings.Contains(rec.Body.String(), s) {
				t.Errorf("negotiation %s leaks %q to the seller: %s", id, s, rec.Body)
			}
		}
	}
	// 一覧でも同じ。売れた交渉（8）の金額だけが入る
	rec := do(h, http.MethodGet, "/me/negotiations", "token-v1", "")
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list) != 4 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	for _, row := range list {
		sold := row["id"] == 8.0
		if (row["agreed_price"] != nil) != sold || row["hidden"] != !sold {
			t.Errorf("list row = %v", row)
		}
	}
	for _, s := range secrets {
		if strings.Contains(rec.Body.String(), s) {
			t.Errorf("the list leaks %q to the seller: %s", s, rec.Body)
		}
	}
	// 売れた交渉は、出品者にも金額と経過が見える（「¥◯ で売れました」）
	rec = do(h, http.MethodGet, "/negotiations/8", "token-v1", "")
	var sold map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &sold)
	if rec.Code != http.StatusOK || sold["hidden"] != false || sold["agreed_price"] != 43333.0 || len(sold["messages"].([]any)) != 2 || sold["review"] == nil {
		t.Errorf("sold negotiation as the seller = %d %s", rec.Code, rec.Body)
	}

	// 購入者には、自分の交渉の金額・経過・確認の内容が見える。商品の写真は全枚数。ほかの購入希望者の交渉は「見つからない」
	rec = do(h, http.MethodGet, "/negotiations/5", "token-v2", "")
	var mine map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &mine)
	review, _ := mine["review"].(map[string]any)
	if rec.Code != http.StatusOK || mine["role"] != "buyer" || mine["hidden"] != false || mine["agreed_price"] != 41111.0 || len(mine["messages"].([]any)) != 2 || review == nil {
		t.Fatalf("as the buyer = %d %s", rec.Code, rec.Body)
	}
	// 購入者には、自分の探しものの ID（候補の一覧へ戻るため）が入る。終わっていない交渉の end_reason は null
	// 購入者には商品の説明が見える。文中の金額（出品者の非公開の金額になりうる）は伏せる
	if d, _ := review["description"].(string); !strings.Contains(d, "ケーブルなし") || strings.Contains(d, "4,000") {
		t.Errorf("description for the buyer = %q, want the text with the amount masked", d)
	}
	// 購入者には、下調べの公開情報も見える（12/7）
	if k, _ := review["knowledge"].(string); k != "・最大出力65WのUSB-C充電器" {
		t.Errorf("knowledge for the buyer = %q", k)
	}
	if mine["intent_id"] != 31.0 {
		t.Errorf("intent_id for the buyer = %v, want 31", mine["intent_id"])
	}
	if v, ok := mine["end_reason"]; !ok || v != nil {
		t.Errorf("end_reason of an open negotiation = %#v, want null", v)
	}
	// 売り切れで終わった交渉を、購入者があとから開くと、終わった理由が分かる
	rec = do(h, http.MethodGet, "/negotiations/9", "token-v2", "")
	var ended map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &ended)
	if rec.Code != http.StatusOK || ended["status"] != "cancelled" || ended["end_reason"] != "sold_out" || ended["intent_id"] != 35.0 {
		t.Errorf("sold-out negotiation as the buyer = %d %s", rec.Code, rec.Body)
	}
	if imgs, _ := review["images"].([]any); len(imgs) != 3 {
		t.Errorf("the buyer must see every photo on the purchase confirmation: %v", review["images"])
	}
	if imgs, _ := mine["images"].([]any); len(imgs) != 3 {
		t.Errorf("images = %v", mine["images"])
	}
	for _, id := range []string{"6", "7", "8"} {
		if rec := do(h, http.MethodGet, "/negotiations/"+id, "token-v2", ""); rec.Code != http.StatusNotFound {
			t.Errorf("another buyer's negotiation %s: %d", id, rec.Code)
		}
	}
	// 出品者は、購入・見送り・交渉し直しを呼べない（今までどおり）
	for path, body := range map[string]string{"/negotiations/5/approve": `{"expected_price":41111}`, "/negotiations/5/decline": "", "/negotiations/5/redo": `{"note":"もう少し安く"}`} {
		rec := do(h, http.MethodPost, path, "token-v1", body)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"buyer_only"`) {
			t.Errorf("%s as the seller: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// GET /me/agent: 出品側は、1つの出品につき1行。入るのは人数（negotiating_count / matched_count）だけで、交渉の ID・金額は入らない。
// 探しもの側は、金額がまとまった候補を「やること」（purchase）に1件ずつ、相談中の候補を1行（件数つき）にまとめる。
func TestAgent_MultiMatchRows(t *testing.T) {
	users := &memUsers{m: map[string]domain.User{}}
	u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	p := func(v uint32) *uint32 { return &v }
	deadline := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	sell := func(negID uint64, st domain.NegotiationStatus, price *uint32, round int) domain.Deal {
		return domain.Deal{NegotiationID: negID, ItemID: 21, IntentID: 900 + negID, BuyerID: 500 + negID, SellerID: u.ID, ItemName: "充電器 65W", ItemImage: "items/1/a.jpg",
			IntentSummary: "相手の探しもの", Status: st, AgreedPrice: price, ExpiresAt: &deadline, Round: round, MaxRounds: 4}
	}
	buy := func(negID uint64, st domain.NegotiationStatus, price *uint32, name string) domain.Deal {
		return domain.Deal{NegotiationID: negID, ItemID: 800 + negID, IntentID: 31, BuyerID: u.ID, SellerID: 999, ItemName: name, ItemImage: "items/9/" + name + ".jpg",
			IntentSummary: "ダウンジャケット", Status: st, AgreedPrice: price, ExpiresAt: &deadline, Round: 1, MaxRounds: 4}
	}
	deals := &fakeDeals{deals: []domain.Deal{
		sell(1, domain.NegAgreed, p(51111), 1), sell(2, domain.NegRunning, nil, 2), sell(3, domain.NegAgreed, p(52222), 1),
		buy(11, domain.NegAgreed, p(18000), "a"), buy(12, domain.NegRunning, nil, "b"), buy(13, domain.NegAgreed, p(17000), "c"),
	}}
	min := uint32(3000)
	items := []domain.ItemSummary{{Item: domain.Item{ID: 21, Name: "充電器 65W", Status: domain.ItemActive, AcceptOffers: true, MinPrice: &min, NegotiatingCount: 1, MatchedCount: 2}}}
	intents := []domain.Intent{{ID: 31, UserID: u.ID, Status: domain.IntentActive, Conditions: domain.IntentConditions{Summary: "ダウンジャケット"}}}
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Agent: usecase.NewAgentUsecase(deals, &fakeOwnItems{list: items}, &fakeOwnIntents{list: intents}, func() time.Time { return agentNow })})
	rec := do(h, http.MethodGet, "/me/agent", "token-v1", "")
	var got map[string][]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if len(got["negotiating"]) != 2 || len(got["your_turn"]) != 2 || len(got["searching"]) != 0 {
		t.Fatalf("sections = %s", rec.Body)
	}
	var sellRow, buyRow map[string]any
	for _, row := range got["negotiating"] {
		if row["side"] == "sell" {
			sellRow = row
		} else {
			buyRow = row
		}
	}
	if sellRow["item_id"] != 21.0 || sellRow["negotiating_count"] != 1.0 || sellRow["matched_count"] != 2.0 || sellRow["agreed"] != true ||
		sellRow["negotiation_id"] != nil || sellRow["intent_id"] != nil || sellRow["image_url"] != "https://img.example/items/1/a.jpg" {
		t.Errorf("sell row = %v", sellRow)
	}
	if buyRow["intent_id"] != 31.0 || buyRow["negotiating_count"] != 1.0 || buyRow["matched_count"] != 2.0 || buyRow["agreed"] != false ||
		buyRow["negotiation_id"] != 12.0 || buyRow["image_url"] != nil {
		t.Errorf("buy row = %v", buyRow)
	}
	// 購入手続きは、金額がまとまった候補ごとに1件（金額・写真・期限つき）
	for i, want := range []struct {
		neg, price float64
		img        string
	}{{11, 18000, "https://img.example/items/9/a.jpg"}, {13, 17000, "https://img.example/items/9/c.jpg"}} {
		turn := got["your_turn"][i]
		if turn["kind"] != "purchase" || turn["negotiation_id"] != want.neg || turn["price"] != want.price || turn["image_url"] != want.img || turn["intent_id"] != 31.0 {
			t.Errorf("your_turn[%d] = %v", i, turn)
		}
	}
	// 出品者に、購入希望者の金額は1つも返さない
	for _, secret := range []string{"51111", "52222"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("/me/agent leaks a buyer's price %s to the seller: %s", secret, rec.Body)
		}
	}
}
