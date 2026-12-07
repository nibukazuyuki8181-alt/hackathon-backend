package mysql

import "testing"

// いいね（12/7）: 購入者として交渉した商品だけ付けられる。2回付けても1行。候補の一覧の liked は本人のいいねだけ。
func TestLikeRepository(t *testing.T) {
	w := newWorld(t)
	r := NewLikeRepository(w.db)
	seller, buyer, other := w.user("売る人"), w.user("買う人"), w.user("ほかの人")
	it := w.item(seller, 3000)
	in := w.intent(buyer, 5000)
	negID := w.start(it, in)
	w.agree(negID, 4000)

	for _, c := range []struct {
		user uint64
		want bool
	}{{buyer.ID, true}, {seller.ID, false}, {other.ID, false}} {
		ok, err := r.CanLike(w.ctx, c.user, it.ID)
		if err != nil || ok != c.want {
			t.Errorf("CanLike(user %d) = %v %v, want %v", c.user, ok, err, c.want)
		}
	}

	liked := func(userID uint64) bool {
		t.Helper()
		ok, err := r.Liked(w.ctx, userID, it.ID)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	candLiked := func() bool {
		t.Helper()
		got, err := NewIntentRepository(w.db).Find(w.ctx, in.ID)
		if err != nil || len(got.Candidates) != 1 || got.Candidates[0].ItemID != it.ID {
			t.Fatalf("candidates = %+v %v", got.Candidates, err)
		}
		list, err := NewIntentRepository(w.db).ListByUser(w.ctx, buyer.ID)
		if err != nil || len(list) != 1 || len(list[0].Candidates) != 1 || list[0].Candidates[0].Liked != got.Candidates[0].Liked {
			t.Fatalf("list = %+v %v", list, err)
		}
		return got.Candidates[0].Liked
	}
	if liked(buyer.ID) || candLiked() {
		t.Fatal("liked before Like")
	}
	for i := 0; i < 2; i++ {
		if err := r.Like(w.ctx, buyer.ID, it.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM item_likes WHERE item_id = ?`, it.ID); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	if !liked(buyer.ID) || !candLiked() {
		t.Error("not liked after Like")
	}
	// ほかの人のいいねは、購入者の候補の liked に混ざらない
	if err := r.Unlike(w.ctx, buyer.ID, it.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(`INSERT INTO item_likes (user_id, item_id) VALUES (?, ?)`, other.ID, it.ID); err != nil {
		t.Fatal(err)
	}
	if liked(buyer.ID) || candLiked() {
		t.Error("someone else's like leaked into the buyer's candidates")
	}
	// 外すのも何度でも
	if err := r.Unlike(w.ctx, buyer.ID, it.ID); err != nil {
		t.Fatal(err)
	}
}
