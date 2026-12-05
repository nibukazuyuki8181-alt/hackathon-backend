package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type helpHandler struct {
	help *usecase.HelpUsecase
}

type helpLinkBody struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// ask は、使い方の質問に答える。質問も答えも保存しない。
func (h *helpHandler) ask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Question string `json:"question"`
		History  []struct {
			Role string `json:"role"`
			Text string `json:"text"`
		} `json:"history"`
		Lang string `json:"lang"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, r, err)
		return
	}
	history := make([]domain.HelpTurn, 0, len(in.History))
	for _, t := range in.History {
		history = append(history, domain.HelpTurn{Role: domain.HelpRole(t.Role), Text: t.Text})
	}
	ans, err := h.help.Ask(r.Context(), userFrom(r.Context()), in.Question, history, in.Lang)
	if err != nil {
		writeError(w, r, err)
		return
	}
	// links は、空でも必ず配列で返す
	links := make([]helpLinkBody, 0, len(ans.Links))
	for _, l := range ans.Links {
		links = append(links, helpLinkBody{Label: l.Label, Path: l.Path})
	}
	writeJSON(w, http.StatusOK, map[string]any{"answer": ans.Answer, "known": ans.Known, "links": links})
}
