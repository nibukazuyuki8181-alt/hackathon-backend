package mysql

import (
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// デモ用アカウントに取引の履歴の見本を入れる（12/11）。今の画面が読む形で読めること、2回目は入れないことを確かめる。
func TestHistory_FillDemoAccount(t *testing.T) {
	w := newWorld(t)
	demo := w.user("demo")
	if _, err := NewUserRepository(w.db).Create(w.ctx, domain.User{FirebaseUID: "seed:partner-seller@wanted.example", Email: "partner-seller@wanted.example",
		DisplayName: "テスト用の売り手", Role: domain.RoleUser, IsDemo: true}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	uc, err := usecase.NewHistoryUsecase(NewUserRepository(w.db), NewCategoryRepository(w.db), NewHistoryRepository(w.db), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	res, err := uc.Fill(w.ctx, demo.Email)
	if err != nil {
		t.Fatal(err)
	}
	if res.Trades != 11 || res.Partners != 6 || res.Skipped || res.Listings != 6 {
		t.Fatalf("result = %+v", res)
	}

	// 取引の一覧: 終わった8件、発送済み2件、発送待ち1件
	orders, err := NewReviewRepository(w.db).ListOrders(w.ctx, demo.ID)
	if err != nil {
		t.Fatal(err)
	}
	count := map[domain.OrderStatus]int{}
	for _, o := range orders {
		count[o.Status]++
		if o.CreatedAt.After(now) {
			t.Errorf("order %d is in the future", o.ID)
		}
	}
	if len(orders) != 11 || count[domain.OrderDelivered] != 8 || count[domain.OrderShipped] != 2 || count[domain.OrderAwaitingShipment] != 1 {
		t.Fatalf("orders = %d %+v", len(orders), count)
	}

	// 評価は両方がし終えているので公開される（相手からの8件）
	avg, n, err := NewUserRepository(w.db).RatingSummary(w.ctx, demo.ID, now.Add(-domain.RateWindow))
	if err != nil || n != 8 || avg < 4 {
		t.Fatalf("rating summary = %v %d, %v", avg, n, err)
	}

	// 未読のお知らせは、取引中で相手のメッセージが最後の2件だけ
	if n, err := NewNotificationRepository(w.db).Unread(w.ctx, demo.ID); err != nil || n != 2 {
		t.Fatalf("unread = %d, %v", n, err)
	}

	// 発送済みの2件には、自動で受け取り済みにする job が、未来の日時で積まれている
	var jobs int
	if err := w.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = 'auto_complete_order' AND run_after > UTC_TIMESTAMP(3)`).Scan(&jobs); err != nil || jobs != 2 {
		t.Fatalf("auto complete jobs = %d, %v", jobs, err)
	}

	// 相手役の名前を付け替え、デモ用アカウントの登録日を一番古い取引より前にする
	var name string
	if err := w.db.QueryRow(`SELECT display_name FROM users WHERE email = 'partner-seller@wanted.example'`).Scan(&name); err != nil || name != "みほんの売り手" {
		t.Fatalf("partner name = %q, %v", name, err)
	}
	var created time.Time
	if err := w.db.QueryRow(`SELECT created_at FROM users WHERE id = ?`, demo.ID).Scan(&created); err != nil || created.After(now.Add(-88*24*time.Hour)) {
		t.Fatalf("created_at = %v, %v", created, err)
	}

	// 出品中の商品が6件。相手探しの job は積まない（相手役が自動で買って売れてしまわないように）。写真と、過去の日付が付いている
	var active, matchJobs, photos int
	if err := w.db.QueryRow(`SELECT COUNT(*) FROM items WHERE owner_id = ? AND status = 'active' AND created_at < UTC_TIMESTAMP(3) - INTERVAL 12 HOUR`, demo.ID).Scan(&active); err != nil || active != 6 {
		t.Fatalf("active listings = %d, %v", active, err)
	}
	if err := w.db.QueryRow(`SELECT COUNT(*) FROM jobs WHERE type = 'match_item'`).Scan(&matchJobs); err != nil || matchJobs != 0 {
		t.Fatalf("match jobs = %d, %v", matchJobs, err)
	}
	if err := w.db.QueryRow(`SELECT COUNT(*) FROM item_images i JOIN items it ON it.id = i.item_id WHERE it.owner_id = ? AND it.status = 'active'`, demo.ID).Scan(&photos); err != nil || photos != 6 {
		t.Fatalf("listing photos = %d, %v", photos, err)
	}
	// 自分の出品の一覧（売るタブ）に出る
	mine, err := NewItemRepository(w.db).ListByOwner(w.ctx, demo.ID)
	if err != nil {
		t.Fatal(err)
	}
	listed := 0
	for _, it := range mine {
		if it.Status == domain.ItemActive {
			listed++
		}
	}
	if listed != 6 {
		t.Fatalf("listed = %d of %d", listed, len(mine))
	}

	// 2回目は入れない（取引も出品も）
	again, err := uc.Fill(w.ctx, demo.Email)
	if err != nil || !again.Skipped || again.Trades != 0 || again.Listings != 0 {
		t.Fatalf("second fill = %+v, %v", again, err)
	}
}
