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
	// RedoAvailable は、見ている人がまだ「交渉し直す」を使えるか
	RedoAvailable bool `json:"redo_available"`
}

type profileResponse struct {
	DisplayName     string  `json:"display_name"`
	Bio             string  `json:"bio"`
	AvatarURL       string  `json:"avatar_url"`
	CompletedTrades int     `json:"completed_trades"`
	RatingAvg       float64 `json:"rating_avg"`
	RatingCount     int     `json:"rating_count"`
}

type negReview struct {
	MyApproved      bool                `json:"my_approved"`
	PartnerApproved bool                `json:"partner_approved"`
	PriceChanged    bool                `json:"price_changed"` // まとまったあと、出品者が金額を変えた
	Unconfirmed     []string            `json:"unconfirmed"`
	Partner         profileResponse     `json:"partner"`
	Condition       string              `json:"condition"`
	Attributes      []attributeResponse `json:"attributes"`
	Images          []imageResponse     `json:"images"`
	ShippingMethod  string              `json:"shipping_method"`
	ShippingPayer   string              `json:"shipping_payer"`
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
		AgreedPrice: n.AgreedPrice, ExpiresAt: n.ExpiresAt, Item: negItem{ID: v.Item.ID, Name: v.Item.Name, ImageURL: img}, Messages: []negMessage{}}
	if n.NextTurn != "" {
		s := string(n.NextTurn)
		out.NextTurn = &s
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
	return profileResponse{DisplayName: p.DisplayName, Bio: p.Bio, AvatarURL: signedURL(r, h.storage, p.AvatarName), CompletedTrades: p.CompletedTrades,
		RatingAvg: roundRating(p.RatingAvg), RatingCount: p.RatingCount}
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
	if st := v.Negotiation.Status; st == domain.NegAgreed || st == domain.NegCompleted {
		info, err := h.negs.Review(r.Context(), user, v)
		if err != nil {
			writeError(w, r, err)
			return
		}
		imgs := make([]imageResponse, 0, len(v.Item.Images))
		for _, img := range v.Item.Images {
			imgs = append(imgs, imageResponse{Kind: string(img.Kind), URL: signedURL(r, h.storage, img.ObjectName)})
		}
		out.Review = &negReview{MyApproved: info.MyApproved, PartnerApproved: info.PartnerApproved, PriceChanged: info.PriceChanged, Unconfirmed: info.Unconfirmed,
			Partner: h.toProfile(r, info.Partner), Condition: string(v.Item.Condition), Attributes: toAttributes(v.Item.Attributes), Images: imgs,
			ShippingMethod: string(v.Item.ShippingMethod), ShippingPayer: string(v.Item.ShippingPayer)}
		out.RedoAvailable = h.negs.RedoAvailable(r.Context(), v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *negotiationHandler) approve(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	res, err := h.negs.Approve(r.Context(), userFrom(r.Context()), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"completed": res.Completed, "order_id": res.OrderID})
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
	MyStars        *uint8          `json:"my_stars"` // 自分が相手に付けた評価（まだなら null）
	Stage          string          `json:"stage"`    // 配送の状況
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
			Partner: h.toProfile(r, v.Partner), MyStars: o.MyStars, Stage: h.stage(o)})
	}
	writeJSON(w, http.StatusOK, out)
}

// changePrice は、まとまった金額を出品者が変える。本文は {"price": 円}。
func (h *negotiationHandler) changePrice(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Price int64 `json:"price"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.negs.ChangePrice(r.Context(), userFrom(r.Context()), id, req.Price); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// rate は取引の相手を評価する。本文は {"stars": 1〜5, "comment": "..."}。
func (h *negotiationHandler) rate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Stars   int    `json:"stars"`
		Comment string `json:"comment"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.negs.Rate(r.Context(), userFrom(r.Context()), id, req.Stars, req.Comment); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
