package usecase

import (
	"context"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// AgentUsecase は、エージェントタブ（GET /me/agent）。画面は、この1回の呼び出しだけで描ける。
type AgentUsecase struct {
	deals   domain.AgentRepository
	items   domain.ItemRepository
	intents domain.IntentRepository
}

// NewAgentUsecase を作る。
func NewAgentUsecase(deals domain.AgentRepository, items domain.ItemRepository, intents domain.IntentRepository) *AgentUsecase {
	return &AgentUsecase{deals: deals, items: items, intents: intents}
}

// View は、その人のエージェントタブ（お知らせ・あなたの番・金額を相談中・相手を探している）。
func (u *AgentUsecase) View(ctx context.Context, user domain.User) (domain.AgentView, error) {
	deals, err := u.deals.ActiveDeals(ctx, user.ID)
	if err != nil {
		return domain.AgentView{}, err
	}
	items, err := u.items.ListByOwner(ctx, user.ID)
	if err != nil {
		return domain.AgentView{}, err
	}
	intents, err := u.intents.ListByUser(ctx, user.ID)
	if err != nil {
		return domain.AgentView{}, err
	}
	notices, err := u.deals.UnreadNotices(ctx, user.ID, domain.AgentNoticeTypes(), domain.MaxAgentNotices)
	if err != nil {
		return domain.AgentView{}, err
	}
	return domain.BuildAgentView(user.ID, deals, items, intents, notices), nil
}
