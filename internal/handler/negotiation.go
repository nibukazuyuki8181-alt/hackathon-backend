package handler

import (
	"net/http"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type negotiationHandler struct {
	trades  *usecase.TradeUsecase // 取引の一覧に、配送の状況を出すため（nil なら出さない）
	negs    *usecase.NegotiationUsecase
	likes   *usecase.LikeUsecase // 購入者に、商品にいいねを付けているかを返すため（nil なら返さない）
	storage domain.ImageStorage
}

type negMessage struct {
	Side      string    `json:"side"`
	Mine      bool      `json:"mine"`
	Action    string    `json:"action"`
	Price     *uint32   `json:"price"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type negResponse struct {
	ID          uint64     `json:"id"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	Round       int        `json:"round"`
	MaxRounds   int        `json:"max_rounds"`
	NextTurn    *string    `json:"next_turn"`
	AgreedPrice *uint32    `json:"agreed_price"`
	ExpiresAt   *time.Time `json:"expires_at"`
	Item        negItem    `json:"item"`
	// Images は商品の写真（交渉の経過の画面で、買う側も商品をよく見られるように）
	Images   []imageResponse `json:"images"`
	Messages []negMessage    `json:"messages"`
	// まとまったあと（agreed / completed）だけ入る。取引内容の確認の画面に使う
	Review *negReview `json:"review,omitempty"`
	// RedoAvailable は、見ている人がまだ「交渉し直す」を使えるか（購入者だけ）
	RedoAvailable bool `json:"redo_available"`
	// Hidden は、金額（agreed_price・messages の price）・発言・期限・review を伏せてあるか。
	// 出品者が、まだ売れていない交渉を見ているときに true（出品者は、売れたときに初めて金額が分かる）
	Hidden bool `json:"hidden"`
	// IntentID は、購入者が見るときだけ入る（自分の探しもの。候補の一覧へ戻るのに使う）。出品者には null（相手の探しものの ID は見せない）
	IntentID *uint64 `json:"intent_id"`
	// EndReason は、取り消された（cancelled）交渉の終わった理由。購入者が見るときだけ入る:
	// sold_out（先にほかの人が買った）/ bought_other（自分が同じ探しものでほかの商品を買った）/ changed（出品者か自分が内容・条件・金額を変えた・止めた・削除した）。
	// それ以外の状態・出品者・12/5 より前の記録は null
	EndReason *string `json:"end_reason"`
}

type profileResponse struct {
	DisplayName     string `json:"display_name"`
	Bio             string `json:"bio"`
	AvatarURL       string `json:"avatar_url"`
	CompletedTrades int    `json:"completed_trades"`
	// もらった評価（公開されたものだけ）: 平均（小数1桁。0件なら null）、件数、新しい順5件
	RatingAvg     *float64                 `json:"rating_avg"`
	RatingCount   int                      `json:"rating_count"`
	RecentRatings []receivedRatingResponse `json:"recent_ratings"`
}

// receivedRatingResponse は、もらった評価1件。role は評価された人のその取引での立場（seller / buyer）。評価した人の名前は入れない。
type receivedRatingResponse struct {
	Stars     uint8     `json:"stars"`
	Comment   string    `json:"comment"`
	Role      string    `json:"role"`
	RaterName string    `json:"rater_name"`
	CreatedAt time.Time `json:"created_at"`
}

func toReceivedRatings(list []domain.ReceivedRating) []receivedRatingResponse {
	out := make([]receivedRatingResponse, 0, len(list))
	for _, r := range list {
		out = append(out, receivedRatingResponse{Stars: r.Stars, Comment: r.Comment, Role: string(r.Role), RaterName: r.RaterName, CreatedAt: r.CreatedAt})
	}
	return out
}

type negReview struct {
	MyApproved      bool            `json:"my_approved"`
	PartnerApproved bool            `json:"partner_approved"`
	Unconfirmed     []string        `json:"unconfirmed"`
	Partner         profileResponse `json:"partner"`
	Condition       string          `json:"condition"`
	// Description は商品の説明。出品者の非公開の金額が漏れないよう、文中の金額は伏せる（AI に渡すときと同じ）。
	Description    string              `json:"description"`
	Attributes     []attributeResponse `json:"attributes"`
	Images         []imageResponse     `json:"images"`
	ShippingMethod string              `json:"shipping_method"`
	ShippingPayer  string              `json:"shipping_payer"`
	// Knowledge は、下調べでまとめた製品・作品の公開情報（「・」で始まる箇条書き）。特定できなかった商品は空（12/7: 買い手にも見せる）
	Knowledge string `json:"knowledge"`
	// Liked は、自分がこの商品にいいねを付けているか。購入者が見るときだけ入る（出品者には入れない。いいねは押した本人にだけ見せる）
	Liked *bool `json:"liked,omitempty"`
}

type negItem struct {
	ID       uint64 `json:"id"`
	Name     string `json:"name"`
	ImageURL string `json:"image_url"`
}

func (h *negotiationHandler) toResponse(r *http.Request, v usecase.NegotiationView, withMessages bool) negResponse {
	n := v.Negotiation
	img := ""
	if len(v.Item.Images) > 0 {
		if u, err := h.storage.SignedURL(r.Context(), v.Item.Images[0].ObjectName, usecase.SignedURLTTL); err == nil {
			img = u
		}
	}
	out := negResponse{ID: n.ID, Role: string(v.Role), Status: string(n.Status), Round: n.Round, MaxRounds: n.MaxRounds,
		AgreedPrice: n.AgreedPrice, ExpiresAt: n.ExpiresAt, Item: negItem{ID: v.Item.ID, Name: v.Item.Name, ImageURL: img}, Messages: []negMessage{}, Hidden: v.Hidden}
	if n.NextTurn != "" {
		s := string(n.NextTurn)
		out.NextTurn = &s
	}
	if v.Role == domain.SideBuyer {
		id := n.IntentID
		out.IntentID = &id
		if n.EndReason != "" {
			s := string(n.EndReason)
			out.EndReason = &s
		}
	}
	if withMessages {
		out.Images = make([]imageResponse, 0, len(v.Item.Images))
		for _, im := range v.Item.Images {
			out.Images = append(out.Images, imageResponse{Kind: string(im.Kind), URL: signedURL(r, h.storage, im.ObjectName)})
		}
		for _, m := range n.Messages {
			var p *uint32
			if m.Move.Price > 0 {
				x := m.Move.Price
				p = &x
			}
			out.Messages = append(out.Messages, negMessage{Side: string(m.Side), Mine: m.Side == v.Role, Action: string(m.Move.Action),
				Price: p, Message: m.Move.Message, CreatedAt: m.CreatedAt})
		}
	}
	return out
}

func (h *negotiationHandler) toProfile(r *http.Request, p domain.PublicProfile) profileResponse {
	return toProfileResponse(r, h.storage, p)
}

// toProfileResponse は、相手に見せてよいプロフィールを API の形にする（交渉・取引・メッセージの画面で同じ形）。
func toProfileResponse(r *http.Request, storage domain.ImageStorage, p domain.PublicProfile) profileResponse {
	return profileResponse{DisplayName: p.DisplayName, Bio: p.Bio, AvatarURL: signedURL(r, storage, p.AvatarName), CompletedTrades: p.CompletedTrades,
		RatingAvg: p.RatingAvg, RatingCount: p.RatingCount, RecentRatings: toReceivedRatings(p.RecentRatings)}
}

func (h *negotiationHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	user := userFrom(r.Context())
	v, err := h.negs.View(r.Context(), user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := h.toResponse(r, v, true)
	// 出品者には、購入が確定するまで、確認の内容（金額・発言・相手）を返さない（v.Hidden）
	if st := v.Negotiation.Status; !v.Hidden && (st == domain.NegAgreed || st == domain.NegCompleted) {
		info, err := h.negs.Review(r.Context(), user, v)
		if err != nil {
			writeError(w, r, err)
			return
		}
		imgs := make([]imageResponse, 0, len(v.Item.Images))
		for _, img := range v.Item.Images {
			imgs = append(imgs, imageResponse{Kind: string(img.Kind), URL: signedURL(r, h.storage, img.ObjectName)})
		}
		out.Review = &negReview{MyApproved: info.MyApproved, PartnerApproved: info.PartnerApproved, Unconfirmed: info.Unconfirmed,
			Partner: h.toProfile(r, info.Partner), Condition: string(v.Item.Condition), Description: domain.MaskMoney(v.Item.Description), Attributes: toAttributes(v.Item.Attributes), Images: imgs,
			ShippingMethod: string(v.Item.ShippingMethod), ShippingPayer: string(v.Item.ShippingPayer), Knowledge: domain.MaskMoney(v.Item.Knowledge)}
		if v.Role == domain.SideBuyer && h.likes != nil {
			liked, err := h.likes.Liked(r.Context(), user, v.Item.ID)
			if err != nil {
				writeError(w, r, err)
				return
			}
			out.Review.Liked = &liked
		}
		out.RedoAvailable = h.negs.RedoAvailable(r.Context(), v)
	}
	writeJSON(w, http.StatusOK, out)
}

// approve は購入者の承認＝購入。本文は {"expected_price": 円}（画面で見ていた金額）。返り値は {"order_id": 取引}。
func (h *negotiationHandler) approve(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		ExpectedPrice *int64 `json:"expected_price"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if req.ExpectedPrice == nil || *req.ExpectedPrice <= 0 || *req.ExpectedPrice > domain.MaxPrice {
		writeError(w, r, domain.NewError(domain.KindBadRequest, "invalid_expected_price", "確かめた金額（expected_price）を送ってください"))
		return
	}
	orderID, err := h.negs.Approve(r.Context(), userFrom(r.Context()), id, uint32(*req.ExpectedPrice))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]uint64{"order_id": orderID})
}

func (h *negotiationHandler) decline(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.negs.Decline(r.Context(), userFrom(r.Context()), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type orderResponse struct {
	ID             uint64          `json:"id"`
	Role           string          `json:"role"`
	Status         string          `json:"status"`
	Price          uint32          `json:"price"`
	CreatedAt      time.Time       `json:"created_at"`
	ShippedAt      *time.Time      `json:"shipped_at"`
	NegotiationID  uint64          `json:"negotiation_id"`
	ConversationID uint64          `json:"conversation_id"`
	Item           negItem         `json:"item"`
	Partner        profileResponse `json:"partner"`
	Stage          string          `json:"stage"`         // 配送の状況
	PayoutStatus   string          `json:"payout_status"` // 預かった代金の状態（held / released / refunded）
}

func (h *negotiationHandler) orders(w http.ResponseWriter, r *http.Request) {
	list, err := h.negs.Orders(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]orderResponse, 0, len(list))
	for _, v := range list {
		o := v.Order
		out = append(out, orderResponse{ID: o.ID, Role: string(v.Role), Status: string(o.Status), Price: o.Price, CreatedAt: o.CreatedAt, ShippedAt: o.ShippedAt,
			NegotiationID: o.NegotiationID, ConversationID: o.ConversationID,
			Item:    negItem{ID: o.ItemID, Name: o.ItemName, ImageURL: signedURL(r, h.storage, o.ItemImage)},
			Partner: h.toProfile(r, v.Partner), Stage: h.stage(o), PayoutStatus: string(o.PayoutStatus)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *negotiationHandler) ship(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.negs.Ship(r.Context(), userFrom(r.Context()), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *negotiationHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.negs.List(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]negResponse, 0, len(list))
	for _, v := range list {
		out = append(out, h.toResponse(r, v, false))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *negotiationHandler) redo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		TargetPrice *uint32 `json:"target_price"`
		Note        string  `json:"note"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.negs.Redo(r.Context(), userFrom(r.Context()), id, domain.Instruction{TargetPrice: req.TargetPrice, Note: req.Note}); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *negotiationHandler) stage(o domain.Order) string {
	if h.trades == nil {
		return ""
	}
	return string(h.trades.StageOf(o))
}
