package handler

import (
	"net/http"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type tradeHandler struct {
	trades  *usecase.TradeUsecase
	storage domain.ImageStorage
	nh      *negotiationHandler
}

func (h *tradeHandler) address(w http.ResponseWriter, r *http.Request) {
	a, err := h.trades.Address(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"address": a})
}

func (h *tradeHandler) setAddress(w http.ResponseWriter, r *http.Request) {
	var req domain.Address
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	a, err := h.trades.SetAddress(r.Context(), userFrom(r.Context()), req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"address": a})
}

func (h *tradeHandler) payment(w http.ResponseWriter, r *http.Request) {
	m, label, err := h.trades.Payment(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"method": m, "label": label})
}

// setPayment は、いつも使う支払い方法を登録する。本文は {method, brand, last4}。カード番号そのものは受け取らない。
func (h *tradeHandler) setPayment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Method string `json:"method"`
		Brand  string `json:"brand"`
		Last4  string `json:"last4"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	label, err := h.trades.SetPayment(r.Context(), userFrom(r.Context()), domain.PaymentMethod(req.Method), req.Brand, req.Last4)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"method": req.Method, "label": label})
}

type tradeResponse struct {
	ID             uint64  `json:"id"`
	Role           string  `json:"role"`
	Stage          string  `json:"stage"`
	Price          uint32  `json:"price"`
	Fee            *uint32 `json:"fee"`    // 出品者だけ
	Profit         *uint32 `json:"profit"` // 出品者だけ
	FeePercent     int     `json:"fee_percent"`
	ShippingMethod string  `json:"shipping_method"`
	ShippingPayer  string  `json:"shipping_payer"`
	PaymentLabel   string  `json:"payment_label"` // 購入者だけ
	// 支払いの状態（paid / refunded。決済はモック）。取り消しが成立すると refunded になる
	PaymentStatus string     `json:"payment_status"`
	PaidAt        *time.Time `json:"paid_at"`
	RefundedAt    *time.Time `json:"refunded_at"`
	// 預かった代金の状態（held 預かり中 / released 出品者の売上になった / refunded 購入者に返した）
	PayoutStatus string `json:"payout_status"`
	// 発送の期限（購入の確定から7日）と、受け取りの確認がなくても自動で完了する日時（発送から9日。未発送なら null）
	ShipDeadline   *time.Time `json:"ship_deadline"`
	AutoCompleteAt *time.Time `json:"auto_complete_at"`
	// 取り消しの申請の理由（not_shipped / not_as_described / mistake / other。申請がなければ null）
	CancelReasonCode *string `json:"cancel_reason_code"`
	// 自分が付けた評価（まだなら null）と、いま評価できるか（終わっていて、まだ自分が評価していない）。
	MyRating *ratingResponse `json:"my_rating"`
	CanRate  bool            `json:"can_rate"`
	// この取引で相手が自分に付けた評価（公開前・未評価なら null。公開は、両方が評価し終えたときか、受け取りから14日たったとき）
	PartnerRating  *ratingResponse       `json:"partner_rating"`
	ShipTo         *domain.Address       `json:"ship_to"`
	OrderedAt      time.Time             `json:"ordered_at"`
	ItemID         uint64                `json:"item_id"`
	NegotiationID  uint64                `json:"negotiation_id"`
	ConversationID uint64                `json:"conversation_id"`
	Item           negItem               `json:"item"`
	Partner        profileResponse       `json:"partner"`
	PartnerIsDemo  bool                  `json:"partner_is_demo"`
	Timeline       map[string]*time.Time `json:"timeline"`
	// ItemDetail は、取引した商品の写真（全枚数）・説明・状態・項目（12/7: 何を買ったか分かるように）。読めなければ null
	ItemDetail *tradeItemDetail `json:"item_detail"`
	Cancel     *cancelResponse  `json:"cancel"`
}

type tradeItemDetail struct {
	Images      []imageResponse     `json:"images"`
	Description string              `json:"description"`
	Condition   string              `json:"condition"`
	Attributes  []attributeResponse `json:"attributes"`
}

type cancelResponse struct {
	RequestedBy string     `json:"requested_by"` // buyer / seller
	ReasonCode  string     `json:"reason_code"`  // not_shipped / not_as_described / mistake / other
	Mine        bool       `json:"mine"`         // 自分が申請した
	Reason      string     `json:"reason"`
	RequestedAt *time.Time `json:"requested_at"`
	CancelledAt *time.Time `json:"cancelled_at"`
}

// trade は取引の画面。商品代金・手数料・利益・配送方法・送料・購入日時・商品ID・配送の状況・キャンセルをまとめて返す。
func (h *tradeHandler) trade(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := h.trades.Trade(r.Context(), userFrom(r.Context()), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	o := v.Order
	out := tradeResponse{ID: o.ID, Role: string(v.Role), Stage: string(v.Stage), Price: o.Price, FeePercent: domain.FeePercent,
		ShippingMethod: string(o.ShippingMethod), ShippingPayer: string(o.ShippingPayer), ShipTo: o.ShipTo, OrderedAt: o.CreatedAt,
		ItemID: o.ItemID, NegotiationID: o.NegotiationID, ConversationID: o.ConversationID,
		Item: negItem{ID: o.ItemID, Name: o.ItemName, ImageURL: signedURL(r, h.storage, o.ItemImage)}, Partner: h.nh.toProfile(r, v.Partner),
		PartnerIsDemo: v.PartnerIsDemo, PaymentStatus: string(o.PaymentStatus), PaidAt: o.PaidAt, RefundedAt: o.RefundedAt,
		PayoutStatus: string(o.PayoutStatus), ShipDeadline: o.ShipDeadline, AutoCompleteAt: o.AutoCompleteAt,
		Timeline: map[string]*time.Time{"ordered": &o.CreatedAt, "shipped": v.ShippedAt, "in_transit": v.InTransitAt, "out_for_delivery": v.OutForDeliveryAt, "delivered": v.DeliveredAt}}
	out.CanRate = v.CanRate
	if d := v.Item; d != nil {
		imgs := make([]imageResponse, 0, len(d.Images))
		for _, img := range d.Images {
			imgs = append(imgs, imageResponse{Kind: string(img.Kind), URL: signedURL(r, h.storage, img.ObjectName)})
		}
		// 説明の中の金額は伏せる（候補の詳細と同じ。出品者の非公開の金額になりうるため）
		out.ItemDetail = &tradeItemDetail{Images: imgs, Description: domain.MaskMoney(d.Description), Condition: string(d.Condition), Attributes: toAttributes(d.Attributes)}
	}
	if v.MyRating != nil {
		out.MyRating = &ratingResponse{Stars: v.MyRating.Stars, Comment: v.MyRating.Comment}
	}
	if v.PartnerRating != nil {
		out.PartnerRating = &ratingResponse{Stars: v.PartnerRating.Stars, Comment: v.PartnerRating.Comment}
	}
	if v.Role == domain.SideSeller {
		out.Fee, out.Profit = &o.Fee, &o.Profit
	} else {
		out.PaymentLabel = o.PaymentLabel
	}
	if o.CancelRequestedBy != nil || o.CancelledAt != nil {
		c := &cancelResponse{Reason: o.CancelReason, ReasonCode: string(o.CancelReasonCode), RequestedAt: o.CancelRequestedAt, CancelledAt: o.CancelledAt}
		if o.CancelReasonCode != "" {
			code := string(o.CancelReasonCode)
			out.CancelReasonCode = &code
		}
		if o.CancelRequestedBy != nil {
			c.RequestedBy = string(*o.CancelRequestedBy)
			c.Mine = *o.CancelRequestedBy == v.Role
		}
		out.Cancel = c
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *tradeHandler) receive(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.trades.Receive(r.Context(), userFrom(r.Context()), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *tradeHandler) requestCancel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// 本文は {"reason_code": "not_shipped" | "not_as_described" | "mistake" | "other", "reason": "自由記述（任意）"}。reason_code がなければ other
	var req struct {
		ReasonCode string `json:"reason_code"`
		Reason     string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.trades.RequestCancel(r.Context(), userFrom(r.Context()), id, req.ReasonCode, req.Reason); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *tradeHandler) respondCancel(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Approve bool `json:"approve"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.trades.RespondCancel(r.Context(), userFrom(r.Context()), id, req.Approve); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ratingResponse は、評価1件（星とひとこと）。
type ratingResponse struct {
	Stars   uint8  `json:"stars"`
	Comment string `json:"comment"`
}

// rate は取引の相手を評価する。本文は {"stars": 1〜5, "comment": "任意・200文字まで"}。
func (h *tradeHandler) rate(w http.ResponseWriter, r *http.Request) {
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
	if err := h.trades.Rate(r.Context(), userFrom(r.Context()), id, req.Stars, req.Comment); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
