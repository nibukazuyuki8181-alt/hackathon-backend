package domain

import (
	"strings"
	"testing"
	"time"
)

// 複数の相手と同時に交渉する（12/5 決定）ときの、純粋な決まり。

// 同じ商品を複数の人が同時に交渉するので、先にほかの人が買っていたら「売り切れ」と答える（交渉の状態より先に）。
// 買った本人がもう一度押したとき（自分の交渉は completed）は、「もう確認待ちではない」。
func TestPurchaseCheck_SoldOutComesFirst(t *testing.T) {
	p := func(v uint32) *uint32 { return &v }
	base := PurchaseCheck{AgreedPrice: p(6000), ExpectedPrice: 6000, RequireProfile: true, HasAddress: true, HasPayment: true, MinPrice: p(5000)}
	cases := []struct {
		name   string
		status NegotiationStatus
		item   ItemStatus
		want   error
	}{
		{"ほかの人が先に買った（自分の交渉は売り切れで取り消された）", NegCancelled, ItemSold, ErrAlreadySold},
		{"ほかの人が先に買った（自分の交渉はまだ確認待ちのまま）", NegAgreed, ItemSold, ErrAlreadySold},
		{"買った本人がもう一度押した", NegCompleted, ItemSold, ErrNotAgreed},
		{"見送ったあと", NegDeclined, ItemActive, ErrNotAgreed},
		{"買える", NegAgreed, ItemActive, nil},
	}
	for _, c := range cases {
		in := base
		in.Status, in.ItemStatus = c.status, c.item
		if got := in.Err(); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	// 売り切れは、住所・支払い方法が未登録でも先に知らせる（登録させてから「売り切れ」にしない）
	in := base
	in.Status, in.ItemStatus, in.HasAddress, in.HasPayment = NegCancelled, ItemSold, false, false
	if got := in.Err(); got != ErrAlreadySold {
		t.Errorf("sold out without a profile: %v", got)
	}
}

// 相手が自分の金額を変えたあとの、前の提示の受け入れは、有効でない。
func TestStaleAccept(t *testing.T) {
	ref := func(side Side) RefereeInput { return RefereeInput{Side: side, MinPrice: 6000, MaxPrice: 8000} }
	cases := []struct {
		name string
		side Side
		mv   Move
		want bool
	}{
		{"購入者が、出品者のいまの下限より低い提示を受け入れた", SideBuyer, Move{Action: ActAccept, Price: 5500}, true},
		{"購入者が、下限ちょうどの提示を受け入れた", SideBuyer, Move{Action: ActAccept, Price: 6000}, false},
		{"出品者が、購入者のいまの上限より高い提示を受け入れた", SideSeller, Move{Action: ActAccept, Price: 8500}, true},
		{"出品者が、上限ちょうどの提示を受け入れた", SideSeller, Move{Action: ActAccept, Price: 8000}, false},
		{"受け入れ以外は対象外", SideBuyer, Move{Action: ActCounter, Price: 5500}, false},
	}
	for _, c := range cases {
		if got := StaleAccept(ref(c.side), c.mv); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// 出品・探しものの状態は、DB では募集中（active）のまま。API の応答では、進行中の交渉が1件でもあれば negotiating（表示用）。
func TestDisplayStatus(t *testing.T) {
	if got := ItemDisplayStatus(Item{Status: ItemActive}); got != ItemActive {
		t.Errorf("no negotiation: %s", got)
	}
	if got := ItemDisplayStatus(Item{Status: ItemActive, NegotiatingCount: 2}); got != ItemNegotiating {
		t.Errorf("talking: %s", got)
	}
	if got := ItemDisplayStatus(Item{Status: ItemActive, MatchedCount: 1}); got != ItemNegotiating {
		t.Errorf("matched: %s", got)
	}
	if got := ItemDisplayStatus(Item{Status: ItemSold, MatchedCount: 1}); got != ItemSold {
		t.Errorf("sold: %s", got)
	}
	in := Intent{Status: IntentActive, Candidates: []IntentCandidate{{Status: NegAgreed}, {Status: NegRunning}, {Status: NegRunning}}}
	if IntentDisplayStatus(in) != IntentNegotiating || in.MatchedCount() != 1 || in.NegotiatingCount() != 2 {
		t.Errorf("intent = %s %d %d", IntentDisplayStatus(in), in.MatchedCount(), in.NegotiatingCount())
	}
	if got := IntentDisplayStatus(Intent{Status: IntentPaused}); got != IntentPaused {
		t.Errorf("paused: %s", got)
	}
	if l := (MatchLimits{}).OrDefault(); l.PerIntent != 9 || l.PerItem != 9 {
		t.Errorf("default limits = %+v, want 9 per intent and 9 per item", l)
	}
}

// 「探す」「売る」タブ: 進行中の交渉は、出品ごと・探しものごとに1行にまとめる。
// 出品側の行には、人数だけを入れる（交渉の ID を入れない＝出品者は、1人ずつの交渉を開けない）。
func TestBuildAgentView_GroupsParallelNegotiations(t *testing.T) {
	const me = 1
	p := func(v uint32) *uint32 { return &v }
	exp := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	deals := []Deal{
		// 自分の出品 21 に、3人（1人は金額がまとまった）
		{NegotiationID: 1, ItemID: 21, IntentID: 901, BuyerID: 51, SellerID: me, ItemName: "充電器", ItemImage: "a.jpg", Status: NegRunning, Round: 1, MaxRounds: 4},
		{NegotiationID: 2, ItemID: 21, IntentID: 902, BuyerID: 52, SellerID: me, ItemName: "充電器", ItemImage: "a.jpg", Status: NegAgreed, AgreedPrice: p(6000), ExpiresAt: &exp, Round: 2, MaxRounds: 4},
		{NegotiationID: 3, ItemID: 21, IntentID: 903, BuyerID: 53, SellerID: me, ItemName: "充電器", ItemImage: "a.jpg", Status: NegRunning, Round: 3, MaxRounds: 4},
		// 自分の探しもの 31 に、商品が3件（2件は金額がまとまった）
		{NegotiationID: 4, ItemID: 801, IntentID: 31, BuyerID: me, SellerID: 61, ItemName: "ダウンA", ItemImage: "x.jpg", IntentSummary: "ダウン", Status: NegAgreed, AgreedPrice: p(18000), ExpiresAt: &exp},
		{NegotiationID: 5, ItemID: 802, IntentID: 31, BuyerID: me, SellerID: 62, ItemName: "ダウンB", ItemImage: "y.jpg", IntentSummary: "ダウン", Status: NegRunning, Round: 1, MaxRounds: 4},
		{NegotiationID: 6, ItemID: 803, IntentID: 31, BuyerID: me, SellerID: 63, ItemName: "ダウンC", ItemImage: "z.jpg", IntentSummary: "ダウン", Status: NegAgreed, AgreedPrice: p(17000), ExpiresAt: &exp},
		// 自分の探しもの 32 は、金額がまとまった候補だけ（相談中はない）
		{NegotiationID: 7, ItemID: 804, IntentID: 32, BuyerID: me, SellerID: 64, ItemName: "靴", ItemImage: "s.jpg", IntentSummary: "スニーカー", Status: NegAgreed, AgreedPrice: p(4000), ExpiresAt: &exp},
	}
	items := []ItemSummary{
		{Item: Item{ID: 21, Name: "充電器", Status: ItemActive, AcceptOffers: true, MinPrice: p(3000)}},
		{Item: Item{ID: 22, Name: "まだ相手がいない出品", Status: ItemActive, AcceptOffers: true, MinPrice: p(3000)}},
	}
	intents := []Intent{{ID: 31, Status: IntentActive}, {ID: 32, Status: IntentActive}, {ID: 33, Status: IntentActive, OriginalText: "まだ候補がない探しもの"}}
	v := BuildAgentView(me, deals, items, intents, nil)

	if len(v.Negotiating) != 2 {
		t.Fatalf("negotiating = %+v, want one row for the item and one for intent 31", v.Negotiating)
	}
	sell, buy := v.Negotiating[0], v.Negotiating[1]
	if sell.Side != AgentSell || sell.Ref.ItemID != 21 || sell.Ref.NegotiationID != 0 || sell.Ref.IntentID != 0 || sell.Ref.ConversationID != 0 ||
		sell.NegotiatingCount != 2 || sell.MatchedCount != 1 || !sell.Agreed || sell.Image != "a.jpg" || sell.Round != 3 {
		t.Errorf("sell row = %+v", sell)
	}
	if buy.Side != AgentBuy || buy.Ref.IntentID != 31 || buy.Ref.NegotiationID != 5 || buy.Ref.ItemID != 0 || buy.NegotiatingCount != 1 || buy.MatchedCount != 2 || buy.Agreed || buy.Image != "" {
		t.Errorf("buy row = %+v", buy)
	}
	// 購入手続きは、金額がまとまった候補ごとに1件（3件）。出品者には、購入手続きは出ない
	if len(v.YourTurn) != 3 {
		t.Fatalf("your_turn = %+v", v.YourTurn)
	}
	for i, want := range []uint64{4, 6, 7} {
		if turn := v.YourTurn[i]; turn.Kind != TurnPurchase || turn.Side != AgentBuy || turn.Ref.NegotiationID != want || turn.Price == nil || turn.Image == "" {
			t.Errorf("your_turn[%d] = %+v", i, turn)
		}
	}
	// 進行中の交渉がある出品・探しもの（21・31・32）は「相手を探している」に出さない。ないもの（22・33）だけ
	if len(v.Searching) != 2 || v.Searching[0].Ref.ItemID != 22 || v.Searching[1].Ref.IntentID != 33 {
		t.Errorf("searching = %+v", v.Searching)
	}
}

// 「売り切れました」のお知らせ・メールの文。金額は入らない。「探す」「売る」タブには sold_out として出る。
func TestSoldOutNotice(t *testing.T) {
	ja := MailFor(NotifySoldOut, "https://app.example/negotiations/5", LangJa)
	en := MailFor(NotifySoldOut, "https://app.example/negotiations/5", LangEn)
	if !strings.Contains(ja.Subject, "売り切れました") || !strings.Contains(en.Subject, "sold out") {
		t.Errorf("subjects = %q / %q", ja.Subject, en.Subject)
	}
	if kind, ok := NoticeRef(NotifySoldOut); !ok || kind != NoticeRefNegotiation {
		t.Errorf("sold_out must be shown on the agent tab")
	}
	v := BuildAgentView(1, nil, nil, nil, []NoticeWithDeal{{Notification: Notification{ID: 9, Type: NotifySoldOut, RefID: 5},
		Deal: Deal{NegotiationID: 5, IntentID: 31, BuyerID: 1, SellerID: 2, IntentSummary: "ダウン", Status: NegCancelled}}})
	if len(v.Notices) != 1 || v.Notices[0].Type != "sold_out" || v.Notices[0].Ref.IntentID != 31 || v.Notices[0].Title != "ダウン" {
		t.Errorf("notices = %+v", v.Notices)
	}
}

// 終わった理由として出すのは、決まった値だけ（不成立の記録用の文などは出さない）。
func TestParseEndReason(t *testing.T) {
	for in, want := range map[string]EndReason{"sold_out": EndSoldOut, "bought_other": EndBoughtOther, "changed": EndChanged,
		"": "", "ルール違反の繰り返し: その金額は出せません": "", "型番が確認済みのため": ""} {
		if got := ParseEndReason(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// 「売る」タブの人数は、購入者の重複を除いて数える（同じ人が探しものを複数持っていても1人）。
func TestBuildAgentView_CountsPeopleNotNegotiations(t *testing.T) {
	const me = 1
	deal := func(neg, intent, buyer uint64, st NegotiationStatus) Deal {
		return Deal{NegotiationID: neg, ItemID: 21, IntentID: intent, BuyerID: buyer, SellerID: me, ItemName: "充電器", Status: st, MaxRounds: 4}
	}
	v := BuildAgentView(me, []Deal{
		deal(1, 901, 51, NegAgreed), deal(2, 902, 51, NegAgreed), // 同じ人が2つの探しもので、どちらも金額がまとまった
		deal(3, 903, 52, NegRunning), deal(4, 904, 52, NegRunning), deal(5, 905, 53, NegRunning),
	}, nil, nil, nil)
	if len(v.Negotiating) != 1 || v.Negotiating[0].MatchedCount != 1 || v.Negotiating[0].NegotiatingCount != 2 || !v.Negotiating[0].Agreed {
		t.Errorf("negotiating = %+v, want 1 person matched and 2 people talking", v.Negotiating)
	}
}
