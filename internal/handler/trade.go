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
	PaymentStatus  string                `json:"payment_status"`
	PaidAt         *time.Time            `json:"paid_at"`
	RefundedAt     *time.Time            `json:"refunded_at"`
	ShipTo         *domain.Address       `json:"ship_to"`
	OrderedAt      time.Time             `json:"ordered_at"`
	ItemID         uint64                `json:"item_id"`
	NegotiationID  uint64                `json:"negotiation_id"`
	ConversationID uint64                `json:"conversation_id"`
	Item           negItem               `json:"item"`
	Partner        profileResponse       `json:"partner"`
	PartnerIsDemo  bool                  `json:"partner_is_demo"`
	Timeline       map[string]*time.Time `json:"timeline"`
	Cancel         *cancelResponse       `json:"cancel"`
}

type cancelResponse struct {
	RequestedBy string     `json:"requested_by"` // buyer / seller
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
		Timeline: map[string]*time.Time{"ordered": &o.CreatedAt, "shipped": v.ShippedAt, "in_transit": v.InTransitAt, "out_for_delivery": v.OutForDeliveryAt, "delivered": v.DeliveredAt}}
	if v.Role == domain.SideSeller {
		out.Fee, out.Profit = &o.Fee, &o.Profit
	} else {
		out.PaymentLabel = o.PaymentLabel
	}
	if o.CancelRequestedBy != nil || o.CancelledAt != nil {
		c := &cancelResponse{Reason: o.CancelReason, RequestedAt: o.CancelRequestedAt, CancelledAt: o.CancelledAt}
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
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.trades.RequestCancel(r.Context(), userFrom(r.Context()), id, req.Reason); err != nil {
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
