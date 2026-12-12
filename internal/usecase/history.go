package usecase

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// history_demo.json は、デモ用アカウントに入れる取引の履歴の見本（発表の準備用。12/11）。
// 数か月使っている人の様子（終わった取引・評価・取引中のメッセージ）を、決めた日時で作る。
// 商品の写真・説明・カテゴリは、相手役の出品（seed_demo.json）の同じ名前のものを写す。
//
//go:embed history_demo.json
var historyJSON []byte

type historyFile struct {
	// Rename は、相手役のアカウントの表示名の付け替え（メールアドレス → 新しい名前）。
	Rename   map[string]string         `json:"rename"`
	Partners map[string]historyPartner `json:"partners"`
	Trades   []historyEntry            `json:"trades"`
	Listings []historyListing          `json:"listings"`
}

type historyPartner struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Bio         string `json:"bio"`
}

type historyEntry struct {
	Role           string  `json:"role"` // buy（デモ用アカウントが買った）/ sell（売った）
	Partner        string  `json:"partner"`
	SeedItem       string  `json:"seed_item"`
	MinPrice       uint32  `json:"min_price"`
	Price          uint32  `json:"price"`
	Want           string  `json:"want"`
	WantSummary    string  `json:"want_summary"`
	WantMax        uint32  `json:"want_max"`
	ShippingMethod string  `json:"shipping_method"`
	Status         string  `json:"status"`
	DaysAgo        float64 `json:"days_ago"`
	ShipHours      float64 `json:"ship_hours"`
	ReceiveHours   float64 `json:"receive_hours"`
	Messages       []struct {
		From  string  `json:"from"` // me / partner
		Hours float64 `json:"hours"`
		Text  string  `json:"text"`
	} `json:"messages"`
	RatingMe      *historyStars `json:"rating_me"`
	RatingPartner *historyStars `json:"rating_partner"`
}

type historyStars struct {
	Stars   int    `json:"stars"`
	Comment string `json:"comment"`
}

// HistoryResult は、入れたものの数。
// historyListing は、出品中の商品1件（seed_demo.json の商品を使う）。
type historyListing struct {
	SeedItem       string  `json:"seed_item"`
	MinPrice       uint32  `json:"min_price"`
	Style          string  `json:"style"`
	ShippingMethod string  `json:"shipping_method"`
	DaysAgo        float64 `json:"days_ago"`
}

type HistoryResult struct {
	Trades   int      `json:"trades"`
	Listings int      `json:"listings"`
	Skipped  bool     `json:"skipped,omitempty"`
	Renamed  []string `json:"renamed,omitempty"`
	Partners int      `json:"partners"`
}

// HistoryUsecase は、指定した会員に取引の履歴の見本を入れる。
type HistoryUsecase struct {
	users interface {
		FindByEmail(ctx context.Context, email string) (domain.User, error)
	}
	categories domain.CategoryRepository
	repo       domain.HistoryRepository
	now        func() time.Time
	data       historyFile
	seed       map[string]seedItem
}

// NewHistoryUsecase を作る。
func NewHistoryUsecase(users interface {
	FindByEmail(ctx context.Context, email string) (domain.User, error)
}, categories domain.CategoryRepository, repo domain.HistoryRepository, now func() time.Time) (*HistoryUsecase, error) {
	var d historyFile
	if err := json.Unmarshal(historyJSON, &d); err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	var s seedData
	if err := json.Unmarshal(demoSeedJSON, &s); err != nil {
		return nil, fmt.Errorf("history: seed: %w", err)
	}
	seed := map[string]seedItem{}
	for _, it := range s.Items {
		seed[it.Name] = it
	}
	u := &HistoryUsecase{users: users, categories: categories, repo: repo, now: now, data: d, seed: seed}
	if _, err := u.plan(time.Now(), 1, map[string]uint64{}, "", nil); err != nil {
		return nil, err
	}
	if _, err := u.planListings(time.Now(), 1, nil); err != nil {
		return nil, err
	}
	return u, nil
}

// Fill は、email の会員に取引の履歴の見本を入れる。すでに見本の相手との取引があれば入れない（何度呼んでも増えない）。
// 相手役の表示名の付け替え（Rename）は、毎回行う。
func (u *HistoryUsecase) Fill(ctx context.Context, email string) (HistoryResult, error) {
	var res HistoryResult
	for mail, name := range u.data.Rename {
		if err := u.repo.RenameUser(ctx, mail, name); err != nil {
			return res, err
		}
		res.Renamed = append(res.Renamed, name)
	}
	user, err := u.users.FindByEmail(ctx, email)
	if err != nil {
		return res, fmt.Errorf("history: find user: %w", err)
	}
	now := u.now()
	earliest := now.Add(-time.Duration(u.maxDaysAgo()*24+24*14) * time.Hour)
	ids := map[string]uint64{}
	var all []uint64
	for key, p := range u.data.Partners {
		id, err := u.repo.EnsurePartner(ctx, domain.HistoryPartner{Email: p.Email, DisplayName: p.DisplayName, Bio: p.Bio, CreatedAt: earliest.Add(-30 * 24 * time.Hour)})
		if err != nil {
			return res, err
		}
		ids[key] = id
		all = append(all, id)
	}
	res.Partners = len(ids)
	cats, err := u.categories.List(ctx)
	if err != nil {
		return res, err
	}
	byName := map[string]uint32{}
	for _, c := range cats {
		if c.Leaf {
			byName[c.Name] = uint32(c.ID)
		}
	}
	// 出品中の商品（12/12）。取引の履歴とは別に、毎回入れる（同じ名前の出品中の商品があれば飛ばすので、増えない）
	listings, err := u.planListings(now, user.ID, byName)
	if err != nil {
		return res, err
	}
	if res.Listings, err = u.repo.InsertListings(ctx, listings); err != nil {
		return res, err
	}
	done, err := u.repo.HasTradesWith(ctx, user.ID, all)
	if err != nil {
		return res, err
	}
	if done {
		res.Skipped = true
		return res, nil
	}
	trades, err := u.plan(now, user.ID, ids, user.DisplayName, byName)
	if err != nil {
		return res, err
	}
	if err := u.repo.Insert(ctx, trades); err != nil {
		return res, err
	}
	if err := u.repo.SetCreatedAtNoLaterThan(ctx, user.ID, earliest); err != nil {
		return res, err
	}
	res.Trades = len(trades)
	return res, nil
}

// planListings は、出品中の商品の見本を作る。cats が nil なら、分類は確かめない（作るときの検証用）。
func (u *HistoryUsecase) planListings(now time.Time, me uint64, cats map[string]uint32) ([]domain.HistoryListing, error) {
	out := make([]domain.HistoryListing, 0, len(u.data.Listings))
	for i, e := range u.data.Listings {
		s, ok := u.seed[e.SeedItem]
		if !ok {
			return nil, fmt.Errorf("listing[%d]: no seed item %q", i, e.SeedItem)
		}
		l := domain.HistoryListing{
			OwnerID: me, ItemName: s.Name, Condition: domain.Condition(s.Condition), Description: s.Description, Attributes: s.Attributes, ImageObject: s.Image,
			MinPrice: e.MinPrice, NegotiationStyle: domain.NegotiationStyle(e.Style), ShippingMethod: domain.ShippingMethod(e.ShippingMethod),
			ListedAt: now.Add(-time.Duration(e.DaysAgo * 24 * float64(time.Hour))),
		}
		if !l.NegotiationStyle.Valid() || !l.ShippingMethod.Valid() || l.MinPrice < domain.MinPrice || e.DaysAgo <= 0 {
			return nil, fmt.Errorf("listing[%d]: invalid %+v", i, e)
		}
		if cats != nil {
			id, ok := cats[s.Category]
			if !ok {
				return nil, fmt.Errorf("listing[%d]: category must be a leaf: %q", i, s.Category)
			}
			l.CategoryID = id
		}
		out = append(out, l)
	}
	return out, nil
}

func (u *HistoryUsecase) maxDaysAgo() float64 {
	m := 0.0
	for _, t := range u.data.Trades {
		m = math.Max(m, t.DaysAgo)
	}
	return m
}

// plan は、JSON の見本を、決まった日時と会員の ID の取引に直す。cats が nil なら、カテゴリの確かめを飛ばす（起動時の形の確認用）。
func (u *HistoryUsecase) plan(now time.Time, me uint64, partners map[string]uint64, myName string, cats map[string]uint32) ([]domain.HistoryTrade, error) {
	hours := func(base time.Time, h float64) time.Time { return base.Add(time.Duration(h * float64(time.Hour))) }
	var out []domain.HistoryTrade
	for i, e := range u.data.Trades {
		s, ok := u.seed[e.SeedItem]
		if !ok {
			return nil, fmt.Errorf("history[%d]: no seed item %q", i, e.SeedItem)
		}
		p, ok := u.data.Partners[e.Partner]
		if !ok {
			return nil, fmt.Errorf("history[%d]: no partner %q", i, e.Partner)
		}
		partnerID := partners[e.Partner]
		if e.Price < e.MinPrice || e.Price > e.WantMax {
			return nil, fmt.Errorf("history[%d]: price %d out of range %d〜%d", i, e.Price, e.MinPrice, e.WantMax)
		}
		ordered := now.Add(-time.Duration(e.DaysAgo * 24 * float64(time.Hour)))
		t := domain.HistoryTrade{
			ItemName: s.Name, Condition: domain.Condition(s.Condition), Description: s.Description, Attributes: s.Attributes, ImageObject: s.Image,
			MinPrice: e.MinPrice, ShippingMethod: domain.ShippingMethod(e.ShippingMethod),
			WantText: e.Want, WantSummary: e.WantSummary, WantMax: e.WantMax,
			Price: e.Price, Status: domain.OrderStatus(e.Status),
			ListedAt: ordered.Add(-50 * time.Hour), WantedAt: ordered.Add(-70 * time.Hour), OrderedAt: ordered,
		}
		if !t.ShippingMethod.Valid() {
			return nil, fmt.Errorf("history[%d]: shipping method %q", i, e.ShippingMethod)
		}
		if cats != nil {
			id, ok := cats[s.Category]
			if !ok {
				return nil, fmt.Errorf("history[%d]: category must be a leaf: %q", i, s.Category)
			}
			t.CategoryID = id
		}
		var mySide domain.Side
		switch e.Role {
		case "buy":
			t.BuyerID, t.SellerID, mySide = me, partnerID, domain.SideBuyer
			t.ShipTo = domain.DefaultBuyerAddress(myName)
		case "sell":
			t.BuyerID, t.SellerID, mySide = partnerID, me, domain.SideSeller
			t.ShipTo = domain.DefaultBuyerAddress(p.DisplayName)
		default:
			return nil, fmt.Errorf("history[%d]: role %q", i, e.Role)
		}
		switch t.Status {
		case domain.OrderDelivered:
			sh, rc := hours(ordered, e.ShipHours), hours(ordered, e.ReceiveHours)
			t.ShippedAt, t.ReceivedAt = &sh, &rc
		case domain.OrderShipped:
			sh := hours(ordered, e.ShipHours)
			t.ShippedAt = &sh
		case domain.OrderAwaitingShipment:
		default:
			return nil, fmt.Errorf("history[%d]: status %q", i, e.Status)
		}
		if t.ShippedAt != nil && !t.ShippedAt.Before(now) || t.ReceivedAt != nil && !t.ReceivedAt.Before(now) {
			return nil, fmt.Errorf("history[%d]: shipped/received in the future", i)
		}

		// 交渉係のやりとり（購入者が少し低く切り出し、出品者の対案で合意する）
		matched := t.ListedAt.Add(20*time.Hour + 10*time.Minute)
		offer := uint32(math.Floor(float64(e.Price)*0.85/100) * 100)
		if offer < 100 {
			offer = e.Price
		}
		t.Moves = []domain.HistoryMove{
			{Side: domain.SideBuyer, Action: domain.ActOffer, Price: offer, Message: "状態が良さそうなので、購入を考えています。こちらの金額でいかがでしょうか。", At: matched.Add(2 * time.Minute)},
			{Side: domain.SideSeller, Action: domain.ActCounter, Price: e.Price, Message: "ご検討ありがとうございます。状態を考えて、こちらの金額でお願いできればうれしいです。", At: matched.Add(5 * time.Minute)},
			{Side: domain.SideBuyer, Action: domain.ActAccept, Message: "ありがとうございます。この金額でお願いします。", At: matched.Add(8 * time.Minute)},
		}

		// メッセージ
		var lastPartner *time.Time
		for _, m := range e.Messages {
			at := hours(ordered, m.Hours)
			if !at.Before(now) {
				return nil, fmt.Errorf("history[%d]: message in the future", i)
			}
			sender := me
			if m.From == "partner" {
				sender = partnerID
				a := at
				lastPartner = &a
			} else {
				lastPartner = nil
			}
			t.Messages = append(t.Messages, domain.HistoryMessage{SenderID: sender, Body: m.Text, At: at})
		}

		// 評価（受け取ったあと）
		if t.ReceivedAt != nil {
			if e.RatingPartner != nil {
				t.Ratings = append(t.Ratings, domain.HistoryRating{RaterID: partnerID, RateeID: me, Stars: e.RatingPartner.Stars, Comment: e.RatingPartner.Comment, At: t.ReceivedAt.Add(5 * time.Hour)})
			}
			if e.RatingMe != nil {
				t.Ratings = append(t.Ratings, domain.HistoryRating{RaterID: me, RateeID: partnerID, Stars: e.RatingMe.Stars, Comment: e.RatingMe.Comment, At: t.ReceivedAt.Add(8 * time.Hour)})
			}
		}

		// デモ用アカウントのお知らせ（取引中の、相手からの最後のメッセージだけ未読にする）
		inProgress := t.Status != domain.OrderDelivered
		if mySide == domain.SideBuyer {
			t.Notices = append(t.Notices, domain.HistoryNotice{UserID: me, Type: domain.NotifyPurchased, At: ordered, Read: true})
			if t.ShippedAt != nil {
				t.Notices = append(t.Notices, domain.HistoryNotice{UserID: me, Type: domain.NotifyShipped, At: *t.ShippedAt, Read: true})
			}
		} else {
			t.Notices = append(t.Notices, domain.HistoryNotice{UserID: me, Type: domain.NotifySold, At: ordered, Read: true})
			if t.ReceivedAt != nil {
				t.Notices = append(t.Notices, domain.HistoryNotice{UserID: me, Type: domain.NotifyDelivered, At: *t.ReceivedAt, Read: true})
			}
		}
		if inProgress && lastPartner != nil {
			t.Notices = append(t.Notices, domain.HistoryNotice{UserID: me, Type: domain.NotifyMessage, OnConversation: true, At: *lastPartner, Read: false})
		}
		out = append(out, t)
	}
	return out, nil
}
