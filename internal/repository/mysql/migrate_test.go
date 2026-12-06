package mysql

import (
	"os"
	"testing"
)

// 12/6 に本番で起きたこと: 000022 の最初の文が失敗し、何も作られないまま version 22・dirty の印だけが残った。
// 次の起動で印が外れ、直した 000022 が当たること。一部が当たっている dirty は、自動では直さないこと。
func TestMigrate_RecoversFailed22(t *testing.T) {
	db := testDB(t) // 最後まで当たった状態
	o := Options{User: "root", Password: os.Getenv("TEST_DB_PASSWORD"), Name: "hackathon_test", Host: os.Getenv("TEST_DB_HOST")}
	// 000022 が当たる前の状態に戻し、印だけを残す
	for _, q := range []string{
		"DROP TABLE embeddings",
		"ALTER TABLE matches DROP COLUMN score, DROP COLUMN similarity",
		"UPDATE schema_migrations SET version = 22, dirty = 1",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := Migrate(o); err != nil {
		t.Fatalf("migrate after a failed 22: %v", err)
	}
	var v, dirty int
	if err := db.QueryRow("SELECT version, dirty FROM schema_migrations").Scan(&v, &dirty); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = db.QueryRow("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'embeddings' AND column_name = 'vec'").Scan(&n)
	if v < 22 || dirty != 0 || n != 1 {
		t.Fatalf("version %d dirty %d embeddings.vec %d, want >=22, 0, 1", v, dirty, n)
	}

	// 一部が当たっている dirty（embeddings はある）は、自動では外さず、起動を止める
	if _, err := db.Exec("UPDATE schema_migrations SET version = 22, dirty = 1"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(o); err == nil {
		t.Fatal("a dirty 22 with embeddings present must not be forced")
	}
	_, _ = db.Exec("UPDATE schema_migrations SET dirty = 0")
}
