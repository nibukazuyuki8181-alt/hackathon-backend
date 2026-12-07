package usecase

import (
	"context"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// profileTrades は、住所と支払い方法だけを覚える TradeRepository。
type profileTrades struct {
	domain.TradeRepository
	addr       *domain.Address
	method     domain.PaymentMethod
	label      string
	setA, setP int
}

func (p *profileTrades) Address(context.Context, uint64) (*domain.Address, error) { return p.addr, nil }
func (p *profileTrades) SetAddress(_ context.Context, _ uint64, a domain.Address) error {
	p.setA++
	p.addr = &a
	return nil
}
func (p *profileTrades) Payment(context.Context, uint64) (domain.PaymentMethod, string, error) {
	return p.method, p.label, nil
}
func (p *profileTrades) SetPayment(_ context.Context, _ uint64, m domain.PaymentMethod, label string) error {
	p.setP++
	p.method, p.label = m, label
	return nil
}

// 住所・支払い方法がまだない人には、デモ用の値を登録して返す。2回目からは登録したものをそのまま返す（12/7）
func TestTrade_DemoDefaultsForAddressAndPayment(t *testing.T) {
	repo := &profileTrades{}
	uc := &TradeUsecase{trades: repo}
	user := domain.User{ID: 1, DisplayName: "ゆき"}
	ctx := context.Background()

	a, err := uc.Address(ctx, user)
	if err != nil || a == nil || a.RecipientName != "ゆき" || a.Prefecture != "東京都" || repo.setA != 1 {
		t.Fatalf("address = %+v, err %v, set %d", a, err, repo.setA)
	}
	if _, err := uc.Address(ctx, user); err != nil || repo.setA != 1 {
		t.Fatalf("second read must not save again: set %d, err %v", repo.setA, err)
	}

	m, label, err := uc.Payment(ctx, user)
	if err != nil || m != domain.PayCard || label != "VISA ・・・・4242" || repo.setP != 1 {
		t.Fatalf("payment = %q %q, err %v, set %d", m, label, err, repo.setP)
	}

	// 自分で登録したものは上書きしない
	own := &profileTrades{addr: &domain.Address{RecipientName: "自分"}, method: domain.PayBank, label: "銀行振込"}
	uc = &TradeUsecase{trades: own}
	if a, _ := uc.Address(ctx, user); a.RecipientName != "自分" || own.setA != 0 {
		t.Fatalf("own address overwritten: %+v", a)
	}
	if m, _, _ := uc.Payment(ctx, user); m != domain.PayBank || own.setP != 0 {
		t.Fatalf("own payment overwritten: %q", m)
	}
}
