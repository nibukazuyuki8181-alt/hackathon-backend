package usecase

import (
	"context"
	"reflect"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 使わない口は、埋め込んだインターフェース（nil）のままにしておく。
type partnerConvs struct {
	domain.ConversationRepository
	conv domain.Conversation
}

func (m *partnerConvs) Find(_ context.Context, id uint64) (domain.Conversation, error) {
	if id != m.conv.ID {
		return domain.Conversation{}, domain.ErrNotFound
	}
	return m.conv, nil
}

// 相手のプロフィールは、当事者だけが見られる。相手の ID で組み立てる（自分のものではない）。
func TestConversationPartner(t *testing.T) {
	ctx := context.Background()
	convs := &partnerConvs{conv: domain.Conversation{ID: 3, BuyerID: 100, SellerID: 200, NegotiationStatus: domain.NegDeclined, Last: &domain.Message{ID: 1, SenderID: 100}}}
	var asked []uint64
	profile := func(_ context.Context, id uint64) (domain.PublicProfile, error) {
		asked = append(asked, id)
		return domain.PublicProfile{DisplayName: "相手", Bio: "よろしく"}, nil
	}
	uc := NewConversationUsecase(convs, newFakeUsers()).WithProfile(profile)
	// 終わった会話でも、相手のプロフィールは見られる
	if p, err := uc.Partner(ctx, domain.User{ID: 100}, 3); err != nil || p.DisplayName != "相手" {
		t.Fatalf("buyer: %+v %v", p, err)
	}
	if _, err := uc.Partner(ctx, domain.User{ID: 200}, 3); err != nil {
		t.Fatalf("seller: %v", err)
	}
	if !reflect.DeepEqual(asked, []uint64{200, 100}) {
		t.Errorf("profiles asked = %v", asked)
	}
	if _, err := uc.Partner(ctx, domain.User{ID: 300}, 3); codeOf(err) != "not_found" || kindOf(err) != domain.KindNotFound {
		t.Errorf("outsider: %v", err)
	}
	if _, err := uc.Partner(ctx, domain.User{ID: 100}, 4); codeOf(err) != "not_found" {
		t.Errorf("missing: %v", err)
	}
	if len(asked) != 2 {
		t.Errorf("a profile must not be built for an outsider: %v", asked)
	}
}
