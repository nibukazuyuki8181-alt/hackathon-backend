package handler

import (
	"context"
	"net/http"
	"strconv"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// ownItemHandler は、出品者本人向けの出品の API。
type ownItemHandler struct {
	items   *usecase.ItemUsecase
	analyze *usecase.AnalyzeUsecase // 写真をあとから足すとき（nil なら、その口を作らない）
	storage domain.ImageStorage
}

type attributeRequest struct {
	Key                string  `json:"key"`
	Value              *string `json:"value"`
	VerificationStatus string  `json:"verification_status"`
	Source             *string `json:"source"`
}

func fromAttributeRequests(in []attributeRequest) []domain.Attribute {
	out := make([]domain.Attribute, 0, len(in))
	for _, a := range in {
		var src *domain.AttributeSource
		if a.Source != nil {
			s := domain.AttributeSource(*a.Source)
			src = &s
		}
		out = append(out, domain.Attribute{Key: a.Key, Value: a.Value, Status: domain.VerificationStatus(a.VerificationStatus), Source: src})
	}
	return out
}

type imageResponse struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type ownItemSummary struct {
	ID           uint64 `json:"id"`
	Name         string `json:"name"`
	ImageURL     string `json:"image_url"`
	Status       string `json:"status"`
	AcceptOffers bool   `json:"accept_offers"`
	HasRequest   bool   `json:"has_request"`
	// NegotiatingCount は金額を相談中の購入希望者の人数、MatchedCount は金額がまとまって購入を待っている人数。
	// 出品者に返すのは人数だけ（それぞれの金額は、売れるまで返さない）
	NegotiatingCount int `json:"negotiating_count"`
	MatchedCount     int `json:"matched_count"`
}

// toSummary は、出品の一覧・詳細に共通の項目。status は表示用（進行中の交渉が1件でもあれば negotiating）。
func toOwnItemSummary(it domain.Item, imageURL string) ownItemSummary {
	return ownItemSummary{ID: it.ID, Name: it.Name, ImageURL: imageURL, Status: string(domain.ItemDisplayStatus(it)), AcceptOffers: it.AcceptOffers,
		HasRequest: it.HasRequest, NegotiatingCount: it.NegotiatingCount, MatchedCount: it.MatchedCount}
}

type ownItemResponse struct {
	ownItemSummary
	CategoryID       uint32              `json:"category_id"`
	Condition        string              `json:"condition"`
	Description      string              `json:"description"`
	Images           []imageResponse     `json:"images"`
	Attributes       []attributeResponse `json:"attributes"`
	MinPrice         *uint32             `json:"min_price"`
	NegotiationStyle string              `json:"negotiation_style"`
	ShippingMethod   string              `json:"shipping_method"`
	ShippingPayer    string              `json:"shipping_payer"`
	// NegotiationID は、進行中の交渉のうち、いちばん新しいもの（互換のために残す。出品者は、売れるまで交渉の金額・発言を見られない）
	NegotiationID *uint64 `json:"negotiation_id"`
	// ConversationID は、金額がまとまった相手とのメッセージ（いま有効なもの）。なければ null
	ConversationID *uint64 `json:"conversation_id"`
	// Knowledge は下調べ（その商品の公開情報の要約）。空なら、まだ調べていないか特定できなかった
	Knowledge string `json:"knowledge"`
}

func (h *ownItemHandler) url(ctx context.Context, img *domain.ItemImage) string {
	if img == nil {
		return ""
	}
	u, err := h.storage.SignedURL(ctx, img.ObjectName, usecase.SignedURLTTL)
	if err != nil {
		return ""
	}
	return u
}

func (h *ownItemHandler) toResponse(ctx context.Context, d domain.ItemDetail) ownItemResponse {
	imgs := make([]imageResponse, 0, len(d.Images))
	for i := range d.Images {
		imgs = append(imgs, imageResponse{Kind: string(d.Images[i].Kind), URL: h.url(ctx, &d.Images[i])})
	}
	main := ""
	if len(imgs) > 0 {
		main = imgs[0].URL
	}
	return ownItemResponse{
		ownItemSummary: toOwnItemSummary(d.Item, main),
		CategoryID:     d.CategoryID, Condition: string(d.Condition), Description: d.Description,
		Images: imgs, Attributes: toAttributes(d.Attributes),
		MinPrice: d.MinPrice, NegotiationStyle: string(d.NegotiationStyle), NegotiationID: d.NegotiationID,
		ShippingMethod: string(d.ShippingMethod), ShippingPayer: string(d.ShippingPayer),
		Knowledge: d.Knowledge, ConversationID: d.ConversationID,
	}
}

func pathID(r *http.Request) (uint64, error) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, domain.NewError(domain.KindNotFound, "not_found", "見つかりません")
	}
	return id, nil
}

func (h *ownItemHandler) create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ImageIDs         []string           `json:"image_ids"`
		CategoryID       uint32             `json:"category_id"`
		Name             string             `json:"name"`
		Condition        string             `json:"condition"`
		Description      string             `json:"description"`
		Attributes       []attributeRequest `json:"attributes"`
		MinPrice         *int64             `json:"min_price"`
		NegotiationStyle string             `json:"negotiation_style"`
		ShippingMethod   string             `json:"shipping_method"`
		ShippingPayer    string             `json:"shipping_payer"`
		// 「確かめてから出品」の分類で、出品者が「当てはまらないことを確かめました」と答えた
		RestrictionConfirmed bool `json:"restriction_confirmed"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	ids := make([]uint64, 0, len(req.ImageIDs))
	for _, s := range req.ImageIDs {
		id, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			writeError(w, r, domain.NewError(domain.KindBadRequest, "invalid_images", "写真が見つかりません。もう一度選んでください"))
			return
		}
		ids = append(ids, id)
	}
	d, err := h.items.Create(r.Context(), userFrom(r.Context()), usecase.CreateItemInput{
		ImageIDs: ids, CategoryID: req.CategoryID, Name: req.Name, Condition: domain.Condition(req.Condition),
		Description: req.Description, Attributes: fromAttributeRequests(req.Attributes), MinPrice: req.MinPrice,
		NegotiationStyle: domain.NegotiationStyle(req.NegotiationStyle),
		ShippingMethod:   domain.ShippingMethod(req.ShippingMethod), ShippingPayer: domain.ShippingPayer(req.ShippingPayer),
		RestrictionConfirmed: req.RestrictionConfirmed,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, h.toResponse(r.Context(), d))
}

func (h *ownItemHandler) list(w http.ResponseWriter, r *http.Request) {
	items, err := h.items.List(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]ownItemSummary, 0, len(items))
	for _, it := range items {
		out = append(out, toOwnItemSummary(it.Item, h.url(r.Context(), it.MainImage)))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *ownItemHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	d, err := h.items.Get(r.Context(), userFrom(r.Context()), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toResponse(r.Context(), d))
}

func (h *ownItemHandler) update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Name                 *string             `json:"name"`
		Condition            *string             `json:"condition"`
		Description          *string             `json:"description"`
		Attributes           *[]attributeRequest `json:"attributes"`
		MinPrice             *int64              `json:"min_price"`
		NegotiationStyle     *string             `json:"negotiation_style"`
		ShippingMethod       *string             `json:"shipping_method"`
		ShippingPayer        *string             `json:"shipping_payer"`
		AcceptOffers         *bool               `json:"accept_offers"`
		RestrictionConfirmed bool                `json:"restriction_confirmed"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	in := usecase.UpdateItemInput{Name: req.Name, Description: req.Description, MinPrice: req.MinPrice, AcceptOffers: req.AcceptOffers,
		RestrictionConfirmed: req.RestrictionConfirmed}
	if req.Condition != nil {
		c := domain.Condition(*req.Condition)
		in.Condition = &c
	}
	if req.NegotiationStyle != nil {
		s := domain.NegotiationStyle(*req.NegotiationStyle)
		in.NegotiationStyle = &s
	}
	if req.ShippingMethod != nil {
		m := domain.ShippingMethod(*req.ShippingMethod)
		in.ShippingMethod = &m
	}
	if req.ShippingPayer != nil {
		p := domain.ShippingPayer(*req.ShippingPayer)
		in.ShippingPayer = &p
	}
	if req.Attributes != nil {
		a := fromAttributeRequests(*req.Attributes)
		in.Attributes = &a
	}
	d, err := h.items.Update(r.Context(), userFrom(r.Context()), id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toResponse(r.Context(), d))
}

func (h *ownItemHandler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.items.Delete(r.Context(), userFrom(r.Context()), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type conflictResponse struct {
	Key     string `json:"key"`
	Current string `json:"current"`
	Photo   string `json:"photo"`
}

// addImages は、出品した商品に、あとから写真を足す。本文は {"image_ids": ["…"]}（POST /items/images の image_id。1回に8枚まで）。
// 返り値は {"item": GET /items/{id} と同じ形, "filled": [確認済みになった項目のキー], "conflicts": [{key, current, photo}], "analyzed": 読み取れたか}。
func (h *ownItemHandler) addImages(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		ImageIDs []string `json:"image_ids"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	ids := make([]uint64, 0, len(req.ImageIDs))
	for _, s := range req.ImageIDs {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			writeError(w, r, domain.NewError(domain.KindBadRequest, "invalid_images", "写真が見つかりません。もう一度選んでください"))
			return
		}
		ids = append(ids, n)
	}
	res, err := h.analyze.AddPhotos(r.Context(), userFrom(r.Context()), id, ids)
	if err != nil {
		writeError(w, r, err)
		return
	}
	conflicts := make([]conflictResponse, 0, len(res.Conflicts))
	for _, c := range res.Conflicts {
		conflicts = append(conflicts, conflictResponse{Key: c.Key, Current: c.Current, Photo: c.Photo})
	}
	filled := res.Filled
	if filled == nil {
		filled = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": h.toResponse(r.Context(), res.Item), "filled": filled, "conflicts": conflicts, "analyzed": res.Analyzed})
}
