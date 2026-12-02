package mysql

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// testDB は、TEST_DB_HOST が設定されているときだけ本物の MySQL でテストする。
// ローカル: docker compose up -d db のあと TEST_DB_HOST=127.0.0.1:3306 go test ./...
func testDB(t *testing.T) *sql.DB {
	t.Helper()
	host := os.Getenv("TEST_DB_HOST")
	if host == "" {
		t.Skip("TEST_DB_HOST が未設定なので DB のテストを飛ばす")
	}
	o := Options{User: "root", Password: os.Getenv("TEST_DB_PASSWORD"), Name: "hackathon_test", Host: host}
	admin, err := sql.Open("mysql", Options{User: o.User, Password: o.Password, Host: host}.DSN(false))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	for _, q := range []string{"DROP DATABASE IF EXISTS hackathon_test", "CREATE DATABASE hackathon_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"} {
		if _, err := admin.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(o); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(o); err != nil { // 2回目は何もしない
		t.Fatalf("second migrate: %v", err)
	}
	db, err := Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMigrate_SeedsCategories(t *testing.T) {
	db := testDB(t)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM categories`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 7 {
		t.Errorf("categories = %d, want 7", n)
	}
}

func TestUserRepository(t *testing.T) {
	db := testDB(t)
	r := NewUserRepository(db)
	ctx := context.Background()

	if _, err := r.FindByFirebaseUID(ctx, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	u, err := r.Create(ctx, domain.User{FirebaseUID: "u1", Email: "a@example.com", DisplayName: "たろう", Role: domain.RoleUser, IsDemo: true})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == 0 || u.DisplayName != "たろう" || !u.IsDemo || u.CreatedAt.IsZero() {
		t.Errorf("created = %+v", u)
	}
	if _, err := r.Create(ctx, domain.User{FirebaseUID: "u1", Email: "b@example.com", DisplayName: "x", Role: domain.RoleUser}); !errors.Is(err, domain.ErrDuplicate) {
		t.Errorf("duplicate err = %v", err)
	}
	got, err := r.FindByFirebaseUID(ctx, "u1")
	if err != nil || got.ID != u.ID || got.Email != "a@example.com" {
		t.Errorf("found = %+v, %v", got, err)
	}
	other, _ := r.Create(ctx, domain.User{FirebaseUID: "u2", Email: "c@example.com", DisplayName: "y", Role: domain.RoleUser})
	if err := r.MarkDemo(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.FindByFirebaseUID(ctx, "u2"); !got.IsDemo {
		t.Errorf("MarkDemo did not set is_demo")
	}
}
