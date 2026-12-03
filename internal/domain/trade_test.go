package domain

import (
	"testing"
	"time"
)

func TestSalesFee(t *testing.T) {
	for price, want := range map[uint32][2]uint32{5700: {285, 5415}, 999: {49, 950}, 300: {15, 285}} {
		if f, p := SalesFee(price); f != want[0] || p != want[1] {
			t.Errorf("%d: %d %d", price, f, p)
		}
	}
}

func TestStageOf(t *testing.T) {
	now := time.Now()
	step := 3 * time.Minute
	at := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	cases := []struct {
		st   OrderStatus
		ship *time.Time
		want ShipStage
	}{
		{OrderAwaitingShipment, nil, StageAwaiting},
		{OrderShipped, at(time.Minute), StageShipped},
		{OrderShipped, at(4 * time.Minute), StageInTransit},
		{OrderShipped, at(7 * time.Minute), StageOutForDel},
		{OrderDelivered, at(time.Hour), StageDelivered},
		{OrderCancelled, nil, StageCancelled},
	}
	for _, c := range cases {
		if got := StageOf(c.st, c.ship, now, step); got != c.want {
			t.Errorf("%s: %s, want %s", c.st, got, c.want)
		}
	}
}

func TestAddressAndPayment(t *testing.T) {
	a, err := NormalizeAddress(Address{RecipientName: " 山田 花子 ", PostalCode: "1000001", Prefecture: "東京都", City: "千代田区", Street: "千代田1-1", Phone: "09012345678"})
	if err != nil || a.PostalCode != "100-0001" || a.RecipientName != "山田 花子" {
		t.Fatalf("address = %+v %v", a, err)
	}
	if _, err := NormalizeAddress(Address{RecipientName: "a", PostalCode: "100-0001", Prefecture: "東京", City: "x", Street: "y", Phone: "09012345678"}); err == nil {
		t.Error("unknown prefecture should fail")
	}
	if l, err := PaymentLabel(PayCard, "VISA", "1234"); err != nil || l != "VISA ・・・・1234" {
		t.Errorf("card = %q %v", l, err)
	}
	// カード番号そのもの（16桁）は受け取らない
	if _, err := PaymentLabel(PayCard, "VISA", "4111111111111111"); err == nil {
		t.Error("full card number must be rejected")
	}
	if l, _ := PaymentLabel(PayConvenience, "", ""); l != "コンビニ払い" {
		t.Errorf("convenience = %q", l)
	}
}
