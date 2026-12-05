package domain

import (
	"context"
	"time"
)

// 「探す」「売る」タブ（GET /me/agent）に出すもの。1回の呼び出しで、お知らせ・やること・金額を相談中・相手を探している を返す。
// 自分の非公開の金額（min_price / max_price）と、相手の情報（名前・条件）は入れない。

// AgentSide は、その行が自分の探しもの側（buy）か出品側（sell）か。
type AgentSide string

const (
	AgentBuy  AgentSide = "buy"
	AgentSell AgentSide = "sell"
)

// TurnKind は「やること」の種類。
type TurnKind string

const (
	TurnPurchase      TurnKind = "purchase"       // 購入手続き（購入者）
	TurnShip          TurnKind = "ship"           // 発送（出品者）
	TurnReceive       TurnKind = "receive"        // 受け取り（購入者）
	TurnCancelRespond TurnKind = "cancel_respond" // 取り消しの申請に答える
	TurnRate          TurnKind = "rate"           // 終わった取引の相手を評価する（受け取りから14日以内）
	TurnSetPrice      TurnKind = "set_price"      // 金額が空欄の出品（必須にする前のもの）の金額を決める
	TurnRequest       TurnKind = "request"        // 商品からのお願い（A2。まだ作っていないので、いまは出ない）
)

// Deal は、1つの交渉とそこから成立した取引を、「探す」「売る」タブに出すためにまとめたもの。
type Deal struct {
	NegotiationID  uint64
	OrderID        uint64 // 取引が成立していなければ 0
	ConversationID uint64 // 会話がなければ 0
	ItemID         uint64
	IntentID       uint64
	BuyerID        uint64
	SellerID       uint64
	ItemName       string
	ItemImage      string // 商品の先頭の写真のオブジェクト名（なければ空）
	IntentSummary  string // 探しものの短い名前（1行のまとめ）
	IntentText     string // 探しものの文章（まとめがないときに、先頭を名前に使う）

	Status      NegotiationStatus
	Round       int
	MaxRounds   int
	AgreedPrice *uint32
	ExpiresAt   *time.Time // 購入者の承認待ちの期限

	OrderStatus       OrderStatus // 取引がなければ空
	OrderPrice        uint32
	CancelRequestedBy *Side
	ShipDeadline      *time.Time // 発送の期限
	AutoCompleteAt    *time.Time // 受け取りの確認がなくても自動で完了する日時
	DeliveredAt       *time.Time // 受け取った（取引が終わった）日時
}

// IntentTitleLength は、探しものの名前にまとめがないとき、文章の先頭から使う文字数。
const IntentTitleLength = 20

// IntentTitle は、探しものの短い名前。1行のまとめがあればそれ、なければ文章の先頭20文字。
func IntentTitle(summary, text string) string {
	if s := cleanText(summary); s != "" {
		return s
	}
	return truncate(cleanText(text), IntentTitleLength)
}

// sideOf は、その人がこの交渉のどちら側か（当事者でなければ ok=false）。
func (d Deal) sideOf(userID uint64) (AgentSide, bool) {
	switch userID {
	case d.BuyerID:
		return AgentBuy, true
	case d.SellerID:
		return AgentSell, true
	}
	return "", false
}

// AgentRef は、行から開く先。自分の側のものだけを入れる（buy なら探しもの、sell なら出品）。0 は「なし」。
type AgentRef struct {
	NegotiationID  uint64
	OrderID        uint64
	ConversationID uint64
	ItemID         uint64
	IntentID       uint64
}

// ref は、side の人に見せる行き先（相手の出品・探しものの ID は入れない）。
func (d Deal) ref(side AgentSide) AgentRef {
	r := AgentRef{NegotiationID: d.NegotiationID, OrderID: d.OrderID, ConversationID: d.ConversationID}
	if side == AgentBuy {
		r.IntentID = d.IntentID
	} else {
		r.ItemID = d.ItemID
	}
	return r
}

// title は、side の人に見せる名前。出品側は商品名、探しもの側は探しものの短い名前。
func (d Deal) title(side AgentSide) string {
	if side == AgentBuy {
		return IntentTitle(d.IntentSummary, d.IntentText)
	}
	return d.ItemName
}

// AgentTurn は「やること」の1枚。
type AgentTurn struct {
	Kind     TurnKind
	Side     AgentSide
	Title    string
	Image    string // 写真のオブジェクト名（なければ空）
	Price    *uint32
	Ref      AgentRef
	Deadline *time.Time
}

// AgentNegotiating は「金額を相談中」の1行。1つの出品・1つの探しものにつき1行（交渉が何件あっても）。
//   - 出品側: 進行中の交渉が1件でもあれば出す。見せるのは人数だけ（NegotiatingCount＝相談中の人数、MatchedCount＝金額がまとまっている人数）。
//     それぞれの金額と、交渉の ID は入れない（出品者は、売れるまで金額を見られない）
//   - 探しもの側: 相談中の候補が1件でもあれば出す。金額がまとまった候補は「やること」（purchase）に1件ずつ出る
type AgentNegotiating struct {
	Side             AgentSide
	Title            string
	Image            string
	Round            int // いちばん進んでいる相談中の交渉の往復数
	MaxRounds        int
	Agreed           bool // 出品側だけ: 金額がまとまって、購入を待っている人がいる
	NegotiatingCount int  // 金額を相談中の件数（出品側は人数）
	MatchedCount     int  // 金額がまとまっている件数（出品側は人数）
	Ref              AgentRef
}

// TradingState は「取引中」の行の状態。
type TradingState string

const (
	TradingAwaitingShipment    TradingState = "awaiting_shipment"     // 購入者: 発送を待っている
	TradingAwaitingReceipt     TradingState = "awaiting_receipt"      // 出品者: 受け取りの確認を待っている
	TradingAwaitingCancelReply TradingState = "awaiting_cancel_reply" // 取り消しを申請して、相手の回答を待っている
)

// AgentTrading は「取引中」の1行。自分がすることはなく、相手の番を待っている取引。
type AgentTrading struct {
	State TradingState
	Side  AgentSide
	Title string
	Image string
	Price uint32
	Ref   AgentRef
}

// AgentSearching は「相手を探している」の1行。
type AgentSearching struct {
	Side       AgentSide
	Title      string
	Image      string
	Ref        AgentRef
	HasRequest bool // 商品からのお願いがある（いまは、電池を内蔵する製品の「PSE マークを確かめたい」だけ）
	Paused     bool // 打診を受けない出品・停止中の探しもの
}

// AgentNotice は「お知らせ」の1行。
type AgentNotice struct {
	ID        uint64
	Type      string // 画面向けの種類（NoticeType の値）
	Title     string
	Ref       AgentRef
	CreatedAt time.Time
}

// AgentView は、「探す」「売る」タブの全部。
type AgentView struct {
	Notices     []AgentNotice
	YourTurn    []AgentTurn
	Negotiating []AgentNegotiating
	Trading     []AgentTrading
	Searching   []AgentSearching
}

// NoticeRefKind は、お知らせの RefID が何を指すか。
type NoticeRefKind int

const (
	NoticeRefNegotiation NoticeRefKind = iota + 1
	NoticeRefOrder
	NoticeRefConversation
)

// noticeTypes は、「探す」「売る」タブに出すお知らせの種類と、画面向けの名前・RefID の指す先。
// ここにない種類（買い手が見つかった・交渉し直しになった など）は、「探す」「売る」タブには出さない
// （「金額を相談中」の行で分かる）。
var noticeTypes = map[NotificationType]struct {
	name string
	ref  NoticeRefKind
}{
	NotifyMessage:     {"message", NoticeRefConversation},
	NotifyAgreed:      {"agreed", NoticeRefNegotiation},
	NotifySold:        {"sold", NoticeRefOrder},
	NotifyPurchased:   {"purchased", NoticeRefOrder},
	NotifyShipped:     {"shipped", NoticeRefOrder},
	NotifyDelivered:   {"delivered", NoticeRefOrder},
	NotifyFailed:      {"negotiation_failed", NoticeRefNegotiation},
	NotifyDeclined:    {"negotiation_failed", NoticeRefNegotiation},
	NotifyExpired:     {"expired", NoticeRefNegotiation},
	NotifySoldOut:     {"sold_out", NoticeRefNegotiation},
	NotifyCancelAsked: {"cancel_requested", NoticeRefOrder},
	NotifyCancelled:   {"cancelled", NoticeRefOrder},
}

// AgentNoticeTypes は、「探す」「売る」タブに出すお知らせの種類（notifications.type の値）。
func AgentNoticeTypes() []NotificationType {
	out := make([]NotificationType, 0, len(noticeTypes))
	for t := range noticeTypes {
		out = append(out, t)
	}
	return out
}

// NoticeRef は、お知らせの RefID が何を指すか（「探す」「売る」タブに出さない種類なら ok=false）。
func NoticeRef(t NotificationType) (NoticeRefKind, bool) {
	nt, ok := noticeTypes[t]
	return nt.ref, ok
}

// MaxAgentNotices は、「探す」「売る」タブに出すお知らせの数。
const MaxAgentNotices = 10

// NoticeWithDeal は、未読のお知らせと、それが指す交渉・取引。
type NoticeWithDeal struct {
	Notification Notification
	Deal         Deal
}

// BuildAgentView は、「探す」「売る」タブを組み立てる（純粋な関数）。
//   - deals: その人が当事者の、進行中の交渉（running / agreed）と、終わっていない取引（発送待ち・発送済み）
//   - items / intents: その人の出品と探しもの（削除したものは除く）
//   - notices: 未読のお知らせ（新しい順）
func BuildAgentView(userID uint64, deals []Deal, items []ItemSummary, intents []Intent, notices []NoticeWithDeal) AgentView {
	v := AgentView{Notices: []AgentNotice{}, YourTurn: []AgentTurn{}, Negotiating: []AgentNegotiating{}, Trading: []AgentTrading{}, Searching: []AgentSearching{}}

	for _, n := range notices {
		nt, ok := noticeTypes[n.Notification.Type]
		side, party := n.Deal.sideOf(userID)
		if !ok || !party || len(v.Notices) == MaxAgentNotices {
			continue
		}
		ref := n.Deal.ref(side)
		if nt.ref == NoticeRefOrder {
			ref.OrderID = n.Notification.RefID
		}
		v.Notices = append(v.Notices, AgentNotice{ID: n.Notification.ID, Type: nt.name, Title: n.Deal.title(side), Ref: ref, CreatedAt: n.Notification.CreatedAt})
	}

	// 進行中の交渉は、出品ごと・探しものごとに1行にまとめる（並びは、最初に出てきた順＝動きの新しい順）。
	// busy は、進行中の交渉がある出品・探しもの（「相手を探している」には出さない）
	groups, busy := map[groupKey]*AgentNegotiating{}, map[groupKey]bool{}
	// 出品側の人数は、購入者の重複を除いて数える（同じ人が探しものを複数持っていても1人）
	type person struct {
		k      groupKey
		buyer  uint64
		agreed bool
	}
	counted := map[person]bool{}
	var order []groupKey
	group := func(side AgentSide, d Deal, image string) {
		k := groupKey{side, d.ItemID}
		ref := AgentRef{ItemID: d.ItemID}
		if side == AgentBuy {
			k, ref = groupKey{side, d.IntentID}, AgentRef{IntentID: d.IntentID}
		}
		busy[k] = true
		g := groups[k]
		if g == nil {
			g = &AgentNegotiating{Side: side, Title: d.title(side), Image: image, Ref: ref}
			groups[k] = g
			order = append(order, k)
		}
		first := true
		if side == AgentSell {
			who := person{k, d.BuyerID, d.Status == NegAgreed}
			first, counted[who] = !counted[who], true
		}
		if d.Status == NegAgreed {
			if first {
				g.MatchedCount++
			}
			g.Agreed = side == AgentSell
			return
		}
		if g.NegotiatingCount == 0 || d.Round > g.Round {
			g.Round, g.MaxRounds = d.Round, d.MaxRounds
		}
		if first {
			g.NegotiatingCount++
		}
		if side == AgentBuy && g.Ref.NegotiationID == 0 {
			g.Ref.NegotiationID = d.NegotiationID // 探しもの側は、いちばん新しい相談中の交渉を開ける
		}
	}

	// やること: 購入手続き → 取り消しの申請への回答 → 発送 → 受け取り → 金額が空欄の出品
	var purchase, respond, ship, receive []AgentTurn
	for _, d := range deals {
		side, ok := d.sideOf(userID)
		if !ok {
			continue
		}
		// 自分の商品の写真は常に出す。探しもの側は、購入手続き以降（purchase / receive）だけ相手の商品の写真を出す
		own := ""
		if side == AgentSell {
			own = d.ItemImage
		}
		switch {
		case d.OrderStatus == OrderAwaitingShipment || d.OrderStatus == OrderShipped:
			price := d.OrderPrice
			turn := AgentTurn{Side: side, Title: d.title(side), Image: own, Price: &price, Ref: d.ref(side)}
			// 自分の番でない取引は「取引中」に出す（購入のあとは、探しもの側にも商品の写真を出す）
			waiting := func(state TradingState) {
				v.Trading = append(v.Trading, AgentTrading{State: state, Side: side, Title: d.title(side), Image: d.ItemImage, Price: price, Ref: d.ref(side)})
			}
			switch {
			case d.CancelRequestedBy != nil:
				// 取り消しの申請が出ている間は、発送・受け取りはうながさない。答えるのは申請していない側
				if (*d.CancelRequestedBy == SideBuyer) != (side == AgentBuy) {
					turn.Kind = TurnCancelRespond
					respond = append(respond, turn)
				} else {
					waiting(TradingAwaitingCancelReply)
				}
			case d.OrderStatus == OrderAwaitingShipment && side == AgentSell:
				turn.Kind, turn.Deadline = TurnShip, d.ShipDeadline
				ship = append(ship, turn)
			case d.OrderStatus == OrderShipped && side == AgentBuy:
				turn.Kind, turn.Image, turn.Deadline = TurnReceive, d.ItemImage, d.AutoCompleteAt
				receive = append(receive, turn)
			case d.OrderStatus == OrderAwaitingShipment:
				waiting(TradingAwaitingShipment)
			default:
				waiting(TradingAwaitingReceipt)
			}
		case d.Status == NegAgreed && side == AgentBuy:
			purchase = append(purchase, AgentTurn{Kind: TurnPurchase, Side: side, Title: d.title(side), Image: d.ItemImage,
				Price: d.AgreedPrice, Ref: d.ref(side), Deadline: d.ExpiresAt})
			group(side, d, own)
		case d.Status == NegRunning, d.Status == NegAgreed:
			group(side, d, own)
		}
	}
	v.YourTurn = append(append(append(append(v.YourTurn, purchase...), respond...), ship...), receive...)
	for _, k := range order {
		g := groups[k]
		if g.Side == AgentBuy && g.NegotiatingCount == 0 {
			continue // 探しもの側で、相談中の候補がない（金額がまとまった候補だけ）なら、「やること」の購入手続きで足りる
		}
		v.Negotiating = append(v.Negotiating, *g)
	}

	for _, it := range items {
		if it.Status != ItemActive || busy[groupKey{AgentSell, it.ID}] {
			continue
		}
		img := ""
		if it.MainImage != nil {
			img = it.MainImage.ObjectName
		}
		if it.MinPrice == nil {
			// 金額が空欄の出品は相手を探さない。「金額を決めてください」と出す
			v.YourTurn = append(v.YourTurn, AgentTurn{Kind: TurnSetPrice, Side: AgentSell, Title: it.Name, Image: img, Ref: AgentRef{ItemID: it.ID}})
			continue
		}
		v.Searching = append(v.Searching, AgentSearching{Side: AgentSell, Title: it.Name, Image: img, Ref: AgentRef{ItemID: it.ID}, Paused: !it.AcceptOffers,
			HasRequest: it.HasRequest})
	}
	for _, in := range intents {
		if (in.Status != IntentActive && in.Status != IntentPaused) || busy[groupKey{AgentBuy, in.ID}] {
			continue
		}
		v.Searching = append(v.Searching, AgentSearching{Side: AgentBuy, Title: IntentTitle(in.Conditions.Summary, in.OriginalText),
			Ref: AgentRef{IntentID: in.ID}, Paused: in.Status == IntentPaused})
	}
	return v
}

// groupKey は、「金額を相談中」の行をまとめる単位（出品側は出品、探しもの側は探しもの）。
type groupKey struct {
	side AgentSide
	id   uint64
}

// WithRateTurns は、「やること」に評価（rate）を足す。
// unrated は、その人が当事者の、終わった取引のうち、まだ自分が評価していないもの。
// 評価の受け付け中（受け取りから14日以内）のものだけを出す。並びは受け取り（receive）のあと、金額を決める（set_price）の前。
// 写真は、どちらの側にも商品の写真を出す。期限は、評価の受け付けが終わる日時。
func (v AgentView) WithRateTurns(userID uint64, unrated []Deal, now time.Time) AgentView {
	var rate []AgentTurn
	for _, d := range unrated {
		side, ok := d.sideOf(userID)
		if !ok || d.OrderStatus != OrderDelivered || !RatingOpen(d.DeliveredAt, now) {
			continue
		}
		price, until := d.OrderPrice, d.DeliveredAt.Add(RateWindow)
		rate = append(rate, AgentTurn{Kind: TurnRate, Side: side, Title: d.title(side), Image: d.ItemImage, Price: &price, Ref: d.ref(side), Deadline: &until})
	}
	if len(rate) == 0 {
		return v
	}
	at := len(v.YourTurn)
	for i, t := range v.YourTurn {
		if t.Kind == TurnSetPrice {
			at = i
			break
		}
	}
	turns := make([]AgentTurn, 0, len(v.YourTurn)+len(rate))
	turns = append(append(append(turns, v.YourTurn[:at]...), rate...), v.YourTurn[at:]...)
	v.YourTurn = turns
	return v
}

// AgentRepository は、「探す」「売る」タブに出す交渉・取引の読み出し。
type AgentRepository interface {
	// ActiveDeals は、その人が当事者の、進行中の交渉（running / agreed）と、終わっていない取引（発送待ち・発送済み）。新しい順。
	ActiveDeals(ctx context.Context, userID uint64) ([]Deal, error)
	// UnratedDeals は、その人が当事者の、終わった（受け取り済みの）取引のうち、まだ自分が評価していないもの。
	// 受け取りが since 以降のものだけ。新しい順。
	UnratedDeals(ctx context.Context, userID uint64, since time.Time) ([]Deal, error)
	// UnreadNotices は、types の未読のお知らせを新しい順に最大 limit 件と、それぞれが指す交渉・取引。
	UnreadNotices(ctx context.Context, userID uint64, types []NotificationType, limit int) ([]NoticeWithDeal, error)
}
