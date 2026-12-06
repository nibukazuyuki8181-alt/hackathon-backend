package mysql

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	migratemysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/migrations"
)

// Migrate は、まだ当てていないマイグレーションを順に当てる。何もなければ何もしない。
// 複数のインスタンスが同時に起動しても、golang-migrate がロックを取るので二重には当たらない。
func Migrate(o Options) error {
	db, err := sql.Open("mysql", o.DSN(true))
	if err != nil {
		return fmt.Errorf("open db for migrate: %w", err)
	}
	defer db.Close()

	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	drv, err := migratemysql.WithInstance(db, &migratemysql.Config{})
	if err != nil {
		return fmt.Errorf("migrate driver: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "mysql", drv)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := recoverFailed22(db, m); err != nil {
		return err
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}

// recoverFailed22 は、12/6 に本番で 000022 が失敗したときの印（dirty）を外す。
// 列名 vector が Cloud SQL の MySQL 8.0 では予約語で、最初の CREATE TABLE が文法エラーになったため、何も作られないまま
// version 22・dirty の印だけが残った。印が残ると、直した 000022 も当たらず起動できない。
// 外すのは、version 22 で dirty かつ、000022 が作るもの（embeddings の表、matches.score の列）がどちらも無いときだけ。
// それ以外の dirty は、人が確かめるべきなので、今までどおり m.Up() のエラーで止める。
func recoverFailed22(db *sql.DB, m *migrate.Migrate) error {
	v, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) || err == nil && (!dirty || v != 22) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("migrate version: %w", err)
	}
	var tables, cols int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'embeddings'`).Scan(&tables); err != nil {
		return fmt.Errorf("check embeddings: %w", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'matches' AND column_name = 'score'`).Scan(&cols); err != nil {
		return fmt.Errorf("check matches.score: %w", err)
	}
	if tables != 0 || cols != 0 {
		return nil // 一部が当たっている。自動では直さない
	}
	if err := m.Force(21); err != nil {
		return fmt.Errorf("force 21: %w", err)
	}
	return nil
}
