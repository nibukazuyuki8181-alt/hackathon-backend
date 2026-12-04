package domain

import (
	"testing"
	"time"
)

// 購入（購入者の承認）を確定してよいかの決まり。確かめる順は 状態 → 金額 → 住所 → 支払い方法 → 商品。
func TestPurchaseCheck(t *testing.T) {
	p := func(v uint32) *uint32 { return &v }
	ok := PurchaseCheck{Status: NegAgreed, AgreedPrice: p(18000), ExpectedPrice: 18000, RequireProfile: true,
		HasAddress: true, HasPayment: true, ItemStatus: ItemNegotiating, MinPrice: p(15000)}
	cases := []struct {
		name string
		mod  func(*PurchaseCheck)
		want error
	}{
		{"購入できる", func(*PurchaseCheck) {}, nil},
		{"もう確認待ちではない", func(c *PurchaseCheck) { c.Status = NegRunning }, ErrNotAgreed},
		{"見ていた金額と違う", func(c *PurchaseCheck) { c.ExpectedPrice = 17000 }, ErrPriceChanged},
		{"金額が違えば、住所がなくても金額を先に知らせる", func(c *PurchaseCheck) { c.ExpectedPrice, c.HasAddress = 17000, false }, ErrPriceChanged},
		{"住所が未登録", func(c *PurchaseCheck) { c.HasAddress = false }, ErrAddressRequired},
		{"住所も支払い方法もなければ住所から", func(c *PurchaseCheck) { c.HasAddress, c.HasPayment = false, false }, ErrAddressRequired},
		{"支払い方法が未登録", func(c *PurchaseCheck) { c.HasPayment = false }, ErrPaymentRequired},
		{"相手役は住所・支払い方法がなくても通す", func(c *PurchaseCheck) { c.RequireProfile, c.HasAddress, c.HasPayment = false, false, false }, nil},
		{"すでに売れた", func(c *PurchaseCheck) { c.ItemStatus = ItemSold }, ErrAlreadySold},
		{"出品が取り下げられた", func(c *PurchaseCheck) { c.ItemStatus = ItemDeleted }, ErrItemUnavailable},
		{"下限の金額が空欄", func(c *PurchaseCheck) { c.MinPrice = nil }, ErrItemUnavailable},
		{"下限を下回る合意では売らない", func(c *PurchaseCheck) { c.MinPrice = p(20000) }, ErrItemUnavailable},
	}
	for _, c := range cases {
		in := ok
		c.mod(&in)
		if got := in.Err(); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestExpiryWait(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	later, past := now.Add(2*time.Second), now.Add(-time.Second)
	if ExpiryWait(nil, now) != 0 || ExpiryWait(&past, now) != 0 || ExpiryWait(&now, now) != 0 {
		t.Error("no deadline or already due: no wait")
	}
	if ExpiryWait(&later, now) != 2*time.Second {
		t.Errorf("wait = %v", ExpiryWait(&later, now))
	}
}
