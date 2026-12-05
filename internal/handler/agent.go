package handler

import (
	"net/http"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// agentHandler は、「探す」「売る」タブ（GET /me/agent）。
type agentHandler struct {
	agent   *usecase.AgentUsecase
	storage domain.ImageStorage
}

// 返り値の形は 04_要件一覧/実装指示_1204.md の B 章のとおり。ない値は null（空文字や 0 にしない）。
type agentNotice struct {
	ID             uint64    `json:"id"`
	Type           string    `json:"type"`
	Title          string    `json:"title"`
	NegotiationID  *uint64   `json:"negotiation_id"`
	OrderID        *uint64   `json:"order_id"`
	ConversationID *uint64   `json:"conversation_id"`
	ItemID         *uint64   `json:"item_id"`
	IntentID       *uint64   `json:"intent_id"`
	CreatedAt      time.Time `json:"created_at"`
}

type agentTurn struct {
	Kind           string     `json:"kind"`
	Side           string     `json:"side"`
	Title          string     `json:"title"`
	ImageURL       *string    `json:"image_url"`
	Price          *uint32    `json:"price"`
	NegotiationID  *uint64    `json:"negotiation_id"`
	OrderID        *uint64    `json:"order_id"`
	ItemID         *uint64    `json:"item_id"`
	IntentID       *uint64    `json:"intent_id"`
	ConversationID *uint64    `json:"conversation_id"`
	Deadline       *time.Time `json:"deadline"`
}

type agentNegotiating struct {
	Side      string  `json:"side"`
	Title     string  `json:"title"`
	ImageURL  *string `json:"image_url"`
	Round     int     `json:"round"`
	MaxRounds int     `json:"max_rounds"`
	Agreed    bool    `json:"agreed"` // 出品側だけ: 金額がまとまって、購入を待っている人がいる
	// NegotiatingCount は金額を相談中の件数（出品側は人数）、MatchedCount は金額がまとまっている件数（出品側は人数）
	NegotiatingCount int `json:"negotiating_count"`
	MatchedCount     int `json:"matched_count"`
	// NegotiationID は、探しもの側だけ（いちばん新しい相談中の交渉）。出品側は null（出品者は、売れるまで交渉の中身を見られない）
	NegotiationID *uint64 `json:"negotiation_id"`
	ItemID        *uint64 `json:"item_id"`
	IntentID      *uint64 `json:"intent_id"`
}

type agentSearching struct {
	Side       string  `json:"side"`
	Title      string  `json:"title"`
	ImageURL   *string `json:"image_url"`
	ItemID     *uint64 `json:"item_id"`
	IntentID   *uint64 `json:"intent_id"`
	HasRequest bool    `json:"has_request"`
	Paused     bool    `json:"paused"`
}

// agentTrading は「取引中」の1行（相手の番を待っている取引）。
type agentTrading struct {
	State          string  `json:"state"`
	Side           string  `json:"side"`
	Title          string  `json:"title"`
	ImageURL       *string `json:"image_url"`
	Price          uint32  `json:"price"`
	NegotiationID  *uint64 `json:"negotiation_id"`
	OrderID        *uint64 `json:"order_id"`
	ItemID         *uint64 `json:"item_id"`
	IntentID       *uint64 `json:"intent_id"`
	ConversationID *uint64 `json:"conversation_id"`
}

type agentResponse struct {
	Notices     []agentNotice      `json:"notices"`
	YourTurn    []agentTurn        `json:"your_turn"`
	Negotiating []agentNegotiating `json:"negotiating"`
	Trading     []agentTrading     `json:"trading"`
	Searching   []agentSearching   `json:"searching"`
}

// idOrNull は、0（なし）を null にする。
func idOrNull(id uint64) *uint64 {
	if id == 0 {
		return nil
	}
	return &id
}

// urlOrNull は、写真がなければ null、あれば期限付きの URL。
func (h *agentHandler) urlOrNull(r *http.Request, name string) *string {
	u := signedURL(r, h.storage, name)
	if u == "" {
		return nil
	}
	return &u
}

func (h *agentHandler) get(w http.ResponseWriter, r *http.Request) {
	v, err := h.agent.View(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := agentResponse{Notices: make([]agentNotice, 0, len(v.Notices)), YourTurn: make([]agentTurn, 0, len(v.YourTurn)),
		Negotiating: make([]agentNegotiating, 0, len(v.Negotiating)), Trading: make([]agentTrading, 0, len(v.Trading)), Searching: make([]agentSearching, 0, len(v.Searching))}
	for _, n := range v.Notices {
		out.Notices = append(out.Notices, agentNotice{ID: n.ID, Type: n.Type, Title: n.Title, NegotiationID: idOrNull(n.Ref.NegotiationID),
			OrderID: idOrNull(n.Ref.OrderID), ConversationID: idOrNull(n.Ref.ConversationID), ItemID: idOrNull(n.Ref.ItemID),
			IntentID: idOrNull(n.Ref.IntentID), CreatedAt: n.CreatedAt})
	}
	for _, t := range v.YourTurn {
		out.YourTurn = append(out.YourTurn, agentTurn{Kind: string(t.Kind), Side: string(t.Side), Title: t.Title, ImageURL: h.urlOrNull(r, t.Image),
			Price: t.Price, NegotiationID: idOrNull(t.Ref.NegotiationID), OrderID: idOrNull(t.Ref.OrderID), ItemID: idOrNull(t.Ref.ItemID),
			IntentID: idOrNull(t.Ref.IntentID), ConversationID: idOrNull(t.Ref.ConversationID), Deadline: t.Deadline})
	}
	for _, n := range v.Negotiating {
		out.Negotiating = append(out.Negotiating, agentNegotiating{Side: string(n.Side), Title: n.Title, ImageURL: h.urlOrNull(r, n.Image),
			Round: n.Round, MaxRounds: n.MaxRounds, Agreed: n.Agreed, NegotiatingCount: n.NegotiatingCount, MatchedCount: n.MatchedCount, NegotiationID: idOrNull(n.Ref.NegotiationID), ItemID: idOrNull(n.Ref.ItemID), IntentID: idOrNull(n.Ref.IntentID)})
	}
	for _, t := range v.Trading {
		out.Trading = append(out.Trading, agentTrading{State: string(t.State), Side: string(t.Side), Title: t.Title, ImageURL: h.urlOrNull(r, t.Image),
			Price: t.Price, NegotiationID: idOrNull(t.Ref.NegotiationID), OrderID: idOrNull(t.Ref.OrderID), ItemID: idOrNull(t.Ref.ItemID),
			IntentID: idOrNull(t.Ref.IntentID), ConversationID: idOrNull(t.Ref.ConversationID)})
	}
	for _, s := range v.Searching {
		out.Searching = append(out.Searching, agentSearching{Side: string(s.Side), Title: s.Title, ImageURL: h.urlOrNull(r, s.Image),
			ItemID: idOrNull(s.Ref.ItemID), IntentID: idOrNull(s.Ref.IntentID), HasRequest: s.HasRequest, Paused: s.Paused})
	}
	writeJSON(w, http.StatusOK, out)
}
