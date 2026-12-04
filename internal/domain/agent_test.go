package domain

import (
	"testing"
	"time"
)

func TestIntentTitle(t *testing.T) {
	if got := IntentTitle("ダウンジャケット", "冬に着る黒いダウンジャケットがほしい"); got != "ダウンジャケット" {
		t.Errorf("summary first: %q", got)
	}
	if got := IntentTitle("  ", "冬に着る黒いダウンジャケットがほしいです。できればフード付きで"); got != "冬に着る黒いダウンジャケットがほしいです" {
		t.Errorf("first 20 runes: %q", got)
	}
}

func TestBuildAgentView(t *testing.T) {
	const me, other = uint64(1), uint64(2)
	p := func(v uint32) *uint32 { return &v }
	buyer, seller := SideBuyer, SideSeller
	deadline := time.Date(2026, 12, 7, 0, 40, 0, 0, time.UTC)
	base := func(id uint64, iBuy bool) Deal {
		d := Deal{NegotiationID: id, ItemID: id + 100, IntentID: id + 200, ConversationID: id + 300, BuyerID: other, SellerID: me,
			ItemName: "スニーカー", ItemImage: "items/x.jpg", IntentSummary: "ダウンジャケット", MaxRounds: 4}
		if iBuy {
			d.BuyerID, d.SellerID = me, other
		}
		return d
	}
	with := func(d Deal, f func(*Deal)) Deal { f(&d); return d }
	deals := []Deal{
		with(base(1, true), func(d *Deal) { d.Status, d.AgreedPrice, d.ExpiresAt = NegAgreed, p(18000), &deadline }), // 購入手続き
		with(base(2, false), func(d *Deal) { d.Status, d.AgreedPrice = NegAgreed, p(9000) }),                         // 出品側は購入者を待つだけ
		with(base(3, false), func(d *Deal) { d.Status, d.Round = NegRunning, 1 }),                                    // 相談中（出品側）
		with(base(4, true), func(d *Deal) { d.Status, d.Round = NegRunning, 2 }),                                     // 相談中（探しもの側）
		with(base(5, false), func(d *Deal) {
			d.Status, d.OrderID, d.OrderStatus, d.OrderPrice = NegCompleted, 50, OrderAwaitingShipment, 7000
		}), // 発送
		with(base(6, true), func(d *Deal) { d.Status, d.OrderID, d.OrderStatus, d.OrderPrice = NegCompleted, 60, OrderShipped, 6000 }), // 受け取り
		with(base(7, false), func(d *Deal) { d.Status, d.OrderID, d.OrderStatus = NegCompleted, 70, OrderShipped }),                    // 出品側は受け取りを待つだけ
		with(base(8, false), func(d *Deal) { // 購入者からの取り消しの申請 → 答える
			d.Status, d.OrderID, d.OrderStatus, d.CancelRequestedBy = NegCompleted, 80, OrderAwaitingShipment, &buyer
		}),
		with(base(9, false), func(d *Deal) { // 自分（出品者）が申請した → 相手の番。発送もうながさない
			d.Status, d.OrderID, d.OrderStatus, d.CancelRequestedBy = NegCompleted, 90, OrderAwaitingShipment, &seller
		}),
		with(base(10, true), func(d *Deal) { d.BuyerID, d.SellerID = other, 99 }), // 当事者ではない（出さない）
	}
	img := &ItemImage{ObjectName: "items/own.jpg"}
	items := []ItemSummary{
		{Item: Item{ID: 21, Name: "Anker の充電器", Status: ItemActive, AcceptOffers: true, MinPrice: p(3000)}, MainImage: img},
		{Item: Item{ID: 22, Name: "止めている出品", Status: ItemActive, AcceptOffers: false, MinPrice: p(3000)}},
		{Item: Item{ID: 23, Name: "金額が空欄の出品", Status: ItemActive, AcceptOffers: true}, MainImage: img},
		{Item: Item{ID: 24, Name: "交渉中", Status: ItemNegotiating, MinPrice: p(3000)}},
		{Item: Item{ID: 25, Name: "売れた", Status: ItemSold, MinPrice: p(3000)}},
	}
	intents := []Intent{
		{ID: 31, Status: IntentActive, OriginalText: "冬に着る黒いダウンジャケットがほしいです。できればフード付きで"},
		{ID: 32, Status: IntentPaused, Conditions: IntentConditions{Summary: "ワイヤレスイヤホン"}, MaxPrice: 9000},
		{ID: 33, Status: IntentNegotiating}, {ID: 34, Status: IntentFulfilled},
	}
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	notices := []NoticeWithDeal{
		{Notification{ID: 31, Type: NotifyMessage, RefID: 301, CreatedAt: at}, deals[0]},
		{Notification{ID: 30, Type: NotifySold, RefID: 50, CreatedAt: at}, deals[4]},
		{Notification{ID: 29, Type: NotifyDeclined, RefID: 3, CreatedAt: at}, deals[2]},
		{Notification{ID: 28, Type: NotifyBuyerFound, RefID: 3, CreatedAt: at}, deals[2]}, // エージェントタブには出さない種類
		{Notification{ID: 27, Type: NotifyAgreed, RefID: 10, CreatedAt: at}, deals[9]},    // 当事者ではない
	}
	v := BuildAgentView(me, deals, items, intents, notices)

	// お知らせ: 探しもの側は探しものの名前と intent_id だけ、出品側は商品名と item_id だけ（相手の ID は出さない）
	if len(v.Notices) != 3 {
		t.Fatalf("notices = %+v", v.Notices)
	}
	if n := v.Notices[0]; n.Type != "message" || n.Title != "ダウンジャケット" || n.Ref != (AgentRef{NegotiationID: 1, ConversationID: 301, IntentID: 201}) {
		t.Errorf("message notice = %+v", n)
	}
	if n := v.Notices[1]; n.Type != "sold" || n.Title != "スニーカー" || n.Ref.OrderID != 50 || n.Ref.ItemID != 105 || n.Ref.IntentID != 0 {
		t.Errorf("sold notice = %+v", n)
	}
	if v.Notices[2].Type != "negotiation_failed" {
		t.Errorf("declined should read as negotiation_failed: %+v", v.Notices[2])
	}

	// あなたの番: 購入手続き → 取り消しへの回答 → 発送 → 受け取り → 金額を決める
	kinds := []TurnKind{}
	for _, x := range v.YourTurn {
		kinds = append(kinds, x.Kind)
	}
	want := []TurnKind{TurnPurchase, TurnCancelRespond, TurnShip, TurnReceive, TurnSetPrice}
	if len(kinds) != len(want) {
		t.Fatalf("your_turn kinds = %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("your_turn kinds = %v, want %v", kinds, want)
		}
	}
	// 購入手続き: 探しもの側。相手の商品の写真・まとまった金額・期限。item_id は出さない
	if x := v.YourTurn[0]; x.Side != AgentBuy || x.Title != "ダウンジャケット" || x.Image != "items/x.jpg" || *x.Price != 18000 ||
		x.Deadline == nil || !x.Deadline.Equal(deadline) || x.Ref != (AgentRef{NegotiationID: 1, ConversationID: 301, IntentID: 201}) {
		t.Errorf("purchase = %+v", x)
	}
	if x := v.YourTurn[1]; x.Side != AgentSell || x.Ref.OrderID != 80 {
		t.Errorf("cancel_respond = %+v", x)
	}
	if x := v.YourTurn[2]; x.Side != AgentSell || x.Ref.OrderID != 50 || x.Ref.ItemID != 105 || *x.Price != 7000 || x.Image != "items/x.jpg" {
		t.Errorf("ship = %+v", x)
	}
	if x := v.YourTurn[3]; x.Side != AgentBuy || x.Ref.OrderID != 60 || x.Image != "items/x.jpg" || x.Ref.ItemID != 0 {
		t.Errorf("receive = %+v", x)
	}
	if x := v.YourTurn[4]; x.Side != AgentSell || x.Ref != (AgentRef{ItemID: 23}) || x.Price != nil || x.Title != "金額が空欄の出品" {
		t.Errorf("set_price = %+v", x)
	}

	// 金額を相談中: 相談中の2件と、購入者の手続きを待っている出品。探しもの側には写真を出さない
	if len(v.Negotiating) != 3 {
		t.Fatalf("negotiating = %+v", v.Negotiating)
	}
	for _, n := range v.Negotiating {
		if (n.Side == AgentBuy) != (n.Image == "") || (n.Side == AgentBuy) != (n.Ref.ItemID == 0) || (n.Side == AgentSell) != (n.Ref.IntentID == 0) {
			t.Errorf("negotiating row = %+v", n)
		}
	}

	// 相手を探している: 募集中の出品（金額が空欄のものは除く）と、募集中・停止中の探しもの
	if len(v.Searching) != 4 {
		t.Fatalf("searching = %+v", v.Searching)
	}
	if s := v.Searching[0]; s.Side != AgentSell || s.Title != "Anker の充電器" || s.Image != "items/own.jpg" || s.Paused || s.HasRequest || s.Ref != (AgentRef{ItemID: 21}) {
		t.Errorf("searching item = %+v", s)
	}
	if !v.Searching[1].Paused {
		t.Errorf("an item that takes no offers is paused: %+v", v.Searching[1])
	}
	if s := v.Searching[2]; s.Side != AgentBuy || s.Title != "冬に着る黒いダウンジャケットがほしいです" || s.Image != "" || s.Ref != (AgentRef{IntentID: 31}) {
		t.Errorf("searching intent = %+v", s)
	}
	if s := v.Searching[3]; s.Title != "ワイヤレスイヤホン" || !s.Paused {
		t.Errorf("paused intent = %+v", s)
	}

	// 何もない人は、空の並びが返る（null ではない）
	empty := BuildAgentView(me, nil, nil, nil, nil)
	if empty.Notices == nil || empty.YourTurn == nil || empty.Negotiating == nil || empty.Searching == nil {
		t.Errorf("empty view must have empty slices: %+v", empty)
	}
}

// 自分の番でない取引（発送を待つ購入者・受け取りを待つ出品者・取り消しの回答を待つ人）は「取引中」に出る。
func TestBuildAgentViewTrading(t *testing.T) {
	const me, other = uint64(1), uint64(2)
	seller := SideSeller
	deal := func(id uint64, iBuy bool, status OrderStatus, cancelBy *Side) Deal {
		d := Deal{NegotiationID: id, ItemID: id + 100, IntentID: id + 200, BuyerID: other, SellerID: me, Status: NegCompleted,
			ItemName: "スニーカー", ItemImage: "items/x.jpg", IntentSummary: "ダウンジャケット", OrderID: id * 10, OrderStatus: status, OrderPrice: 5000, CancelRequestedBy: cancelBy}
		if iBuy {
			d.BuyerID, d.SellerID = me, other
		}
		return d
	}
	v := BuildAgentView(me, []Deal{
		deal(1, true, OrderAwaitingShipment, nil),      // 購入者: 発送を待っている
		deal(2, false, OrderShipped, nil),              // 出品者: 受け取りを待っている
		deal(3, false, OrderAwaitingShipment, &seller), // 出品者が取り消しを申請した: 回答を待っている
		deal(4, false, OrderAwaitingShipment, nil),     // 出品者: 発送（あなたの番。取引中には出さない）
	}, nil, nil, nil)
	if len(v.Trading) != 3 || len(v.YourTurn) != 1 {
		t.Fatalf("trading = %+v, your_turn = %+v", v.Trading, v.YourTurn)
	}
	if x := v.Trading[0]; x.State != TradingAwaitingShipment || x.Side != AgentBuy || x.Title != "ダウンジャケット" || x.Image != "items/x.jpg" ||
		x.Price != 5000 || x.Ref.OrderID != 10 || x.Ref.IntentID != 201 || x.Ref.ItemID != 0 {
		t.Errorf("awaiting_shipment = %+v", x)
	}
	if x := v.Trading[1]; x.State != TradingAwaitingReceipt || x.Side != AgentSell || x.Ref.OrderID != 20 || x.Ref.ItemID != 102 {
		t.Errorf("awaiting_receipt = %+v", x)
	}
	if x := v.Trading[2]; x.State != TradingAwaitingCancelReply || x.Ref.OrderID != 30 {
		t.Errorf("awaiting_cancel_reply = %+v", x)
	}
}

// 「あなたの番」の評価（rate）: 終わった取引で、まだ自分が評価していないもの。受け取りから14日で消える。
func TestWithRateTurns(t *testing.T) {
	const me, other = uint64(1), uint64(2)
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	deal := func(id uint64, iBuy bool, deliveredAgo time.Duration) Deal {
		at := now.Add(-deliveredAgo)
		d := Deal{NegotiationID: id, OrderID: id * 10, ConversationID: id + 300, ItemID: id + 100, IntentID: id + 200, BuyerID: other, SellerID: me,
			ItemName: "スニーカー", ItemImage: "items/x.jpg", IntentSummary: "ダウンジャケット", Status: NegCompleted,
			OrderStatus: OrderDelivered, OrderPrice: 6000, DeliveredAt: &at}
		if iBuy {
			d.BuyerID, d.SellerID = me, other
		}
		return d
	}
	p := func(v uint32) *uint32 { return &v }
	base := AgentView{YourTurn: []AgentTurn{{Kind: TurnPurchase}, {Kind: TurnReceive}, {Kind: TurnSetPrice}}}
	shipped := deal(5, true, time.Hour)
	shipped.OrderStatus = OrderShipped
	stranger := deal(6, true, time.Hour)
	stranger.BuyerID = 99
	v := base.WithRateTurns(me, []Deal{
		deal(1, true, time.Hour),                   // 購入者として、受け取ったばかり
		deal(2, false, 14*24*time.Hour),            // 出品者として、ちょうど14日（まだ出す）
		deal(3, true, 14*24*time.Hour+time.Second), // 14日を過ぎた → 出さない
		shipped,  // まだ終わっていない → 出さない
		stranger, // 当事者ではない → 出さない
	}, now)
	kinds := []TurnKind{}
	for _, x := range v.YourTurn {
		kinds = append(kinds, x.Kind)
	}
	want := []TurnKind{TurnPurchase, TurnReceive, TurnRate, TurnRate, TurnSetPrice} // receive のあと、set_price の前
	if len(kinds) != len(want) {
		t.Fatalf("kinds = %v", kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("kinds = %v, want %v", kinds, want)
		}
	}
	// 購入者側: 探しものの名前・商品の写真・取引の金額・order_id。相手の出品の id は入れない
	buy := v.YourTurn[2]
	if buy.Side != AgentBuy || buy.Title != "ダウンジャケット" || buy.Image != "items/x.jpg" || *buy.Price != *p(6000) ||
		buy.Ref != (AgentRef{NegotiationID: 1, OrderID: 10, ConversationID: 301, IntentID: 201}) {
		t.Errorf("buyer's rate turn = %+v", buy)
	}
	// 期限は、評価の受け付けが終わる日時（受け取りから14日）
	if buy.Deadline == nil || !buy.Deadline.Equal(now.Add(-time.Hour).Add(RateWindow)) {
		t.Errorf("deadline = %v", buy.Deadline)
	}
	sell := v.YourTurn[3]
	if sell.Side != AgentSell || sell.Title != "スニーカー" || sell.Ref.ItemID != 102 || sell.Ref.IntentID != 0 || sell.Ref.OrderID != 20 {
		t.Errorf("seller's rate turn = %+v", sell)
	}
	// 1日たつと、14日ちょうどだった取引も消える
	later := base.WithRateTurns(me, []Deal{deal(2, false, 14*24*time.Hour)}, now.Add(24*time.Hour))
	if len(later.YourTurn) != 3 {
		t.Errorf("after 14 days the rate turn must disappear: %+v", later.YourTurn)
	}
	// 元の並びは変えない
	if len(base.YourTurn) != 3 || base.YourTurn[2].Kind != TurnSetPrice {
		t.Errorf("base view was modified: %+v", base.YourTurn)
	}
	// set_price がなければ、最後に足す
	if end := (AgentView{YourTurn: []AgentTurn{{Kind: TurnShip}}}).WithRateTurns(me, []Deal{deal(1, true, time.Hour)}, now); len(end.YourTurn) != 2 || end.YourTurn[1].Kind != TurnRate {
		t.Errorf("append at the end: %+v", end.YourTurn)
	}
}
