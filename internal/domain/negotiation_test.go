package domain

import "testing"

func neg(msgs ...NegotiationMessage) Negotiation {
	return Negotiation{MaxRounds: 4, Messages: msgs}
}

func said(side Side, a MoveAction, price uint32) NegotiationMessage {
	return NegotiationMessage{Side: side, Move: Move{Action: a, Price: price, Message: "よろしくお願いします"}}
}

func TestCheckMove(t *testing.T) {
	min := uint32(5000)
	buyer := func(n Negotiation) RefereeInput { return RefereeInput{Side: SideBuyer, Negotiation: n, MaxPrice: 7000} }
	seller := func(n Negotiation, min *uint32) RefereeInput {
		return RefereeInput{Side: SideSeller, Negotiation: n, MinPrice: min, KnownValues: []string{"Anker", "A1651"}}
	}
	ok := "状態の良い商品なので、この金額でお願いします。"
	cases := []struct {
		name string
		in   RefereeInput
		mv   Move
		bad  bool
	}{
		{"最初の提示", buyer(neg()), Move{Action: ActOffer, Price: 4500, Message: ok}, false},
		{"最初に accept はできない", buyer(neg()), Move{Action: ActAccept, Price: 4500, Message: ok}, true},
		{"発言に金額", buyer(neg()), Move{Action: ActOffer, Price: 4500, Message: "4,500円でどうですか"}, true},
		{"発言に単位なしの数字", buyer(neg()), Move{Action: ActOffer, Price: 4500, Message: "4500でどうですか"}, true},
		{"仕様の数字は許す", buyer(neg()), Move{Action: ActOffer, Price: 4500, Message: "10000mAhで65Wなのは魅力です"}, false},
		{"限界と言う", seller(neg(said(SideBuyer, ActOffer, 4500)), &min), Move{Action: ActCounter, Price: 5000, Message: "これが限界の価格です"}, true},
		{"購入者が上限を超える", buyer(neg(said(SideBuyer, ActOffer, 4500), said(SideSeller, ActCounter, 9000))), Move{Action: ActCounter, Price: 8000, Message: ok}, true},
		{"出品者が下限を下回る", seller(neg(said(SideBuyer, ActOffer, 4500)), &min), Move{Action: ActCounter, Price: 4800, Message: ok}, true},
		{"相手以上の対案は accept に", buyer(neg(said(SideBuyer, ActOffer, 4500), said(SideSeller, ActCounter, 6000))), Move{Action: ActCounter, Price: 6000, Message: ok}, true},
		{"accept は直前の相手の額", seller(neg(said(SideBuyer, ActOffer, 6000)), &min), Move{Action: ActAccept, Price: 6500, Message: ok}, true},
		{"accept できる", seller(neg(said(SideBuyer, ActOffer, 6000)), &min), Move{Action: ActAccept, Price: 6000, Message: ok}, false},
		{"空欄の出品は最初の提示を受けない", seller(neg(said(SideBuyer, ActOffer, 6000)), nil), Move{Action: ActAccept, Price: 6000, Message: ok}, true},
		{"空欄の出品も一度対案を出せば受けられる", seller(neg(said(SideBuyer, ActOffer, 6000), said(SideSeller, ActCounter, 8000), said(SideBuyer, ActCounter, 7000)), nil), Move{Action: ActAccept, Price: 7000, Message: ok}, false},
		{"出品者は質問できない", seller(neg(said(SideBuyer, ActOffer, 4500)), &min), Move{Action: ActAsk, AskKey: "model", Message: "型番は？"}, true},
		{"質問には答える", seller(neg(said(SideBuyer, ActAsk, 0)), &min), Move{Action: ActCounter, Price: 6000, Message: ok}, true},
		{"記録にない答え", seller(neg(said(SideBuyer, ActAsk, 0)), &min), Move{Action: ActAnswer, Message: "ケーブルも付いています"}, true},
		{"未確認と答える", seller(neg(said(SideBuyer, ActAsk, 0)), &min), Move{Action: ActAnswer, Message: "付属品は未確認です"}, false},
		{"質問は1回まで", buyer(neg(said(SideBuyer, ActAsk, 0), said(SideSeller, ActAnswer, 0))), Move{Action: ActAsk, AskKey: "color", Message: "色は何ですか"}, true},
	}
	for _, c := range cases {
		got := CheckMove(c.in, c.mv)
		if (got != "") != c.bad {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
}

func TestAdvance(t *testing.T) {
	n := Negotiation{Round: 0, MaxRounds: 2}
	if o := Advance(n, SideBuyer, Move{Action: ActOffer, Price: 4500}); o.Status != NegRunning || o.NextTurn != SideSeller || o.Round != 0 {
		t.Errorf("buyer offer = %+v", o)
	}
	if o := Advance(n, SideSeller, Move{Action: ActCounter, Price: 6000}); o.Status != NegRunning || o.Round != 1 || o.NextTurn != SideBuyer {
		t.Errorf("seller counter = %+v", o)
	}
	n.Round = 1
	if o := Advance(n, SideSeller, Move{Action: ActCounter, Price: 6000}); o.Status != NegFailed || o.Round != 2 {
		t.Errorf("round limit = %+v", o)
	}
	if o := Advance(n, SideBuyer, Move{Action: ActAccept, Price: 6000}); o.Status != NegAgreed || *o.Agreed != 6000 {
		t.Errorf("accept = %+v", o)
	}
	if o := Advance(n, SideBuyer, Move{Action: ActReject}); o.Status != NegFailed {
		t.Errorf("reject = %+v", o)
	}
}

func TestCheckInstruction(t *testing.T) {
	p := func(v uint32) *uint32 { return &v }
	min := uint32(5000)
	if CheckInstruction(SideBuyer, Instruction{TargetPrice: p(8000)}, 7000, nil) == "" {
		t.Error("buyer over max")
	}
	if CheckInstruction(SideSeller, Instruction{TargetPrice: p(4000)}, 0, &min) == "" {
		t.Error("seller under min")
	}
	if CheckInstruction(SideSeller, Instruction{TargetPrice: p(4000)}, 0, nil) != "" {
		t.Error("seller without floor can ask any price")
	}
	if CheckInstruction(SideBuyer, Instruction{Note: string(make([]rune, 201))}, 7000, nil) == "" {
		t.Error("long note")
	}
	if CheckInstruction(SideBuyer, Instruction{Note: "付属品を重視して"}, 7000, nil) != "" {
		t.Error("ok note")
	}
}
