// Package mysql は、domain の repository インターフェースを MySQL で実装する。
package mysql

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	driver "github.com/go-sql-driver/mysql"
)

// Options は DB への接続設定。
type Options struct {
	User     string
	Password string
	Name     string
	// Host はローカル用（例 127.0.0.1:3306）。InstanceConnectionName があればそちらを使う
	Host string
	// InstanceConnectionName は Cloud SQL の接続名。Cloud Run では /cloudsql/接続名 の unix ソケットでつなぐ
	InstanceConnectionName string
}

// DSN は接続文字列を作る。multiStatements はマイグレーションのときだけ true にする。
func (o Options) DSN(multiStatements bool) string {
	c := driver.NewConfig()
	c.User = o.User
	c.Passwd = o.Password
	c.DBName = o.Name
	if o.InstanceConnectionName != "" {
		c.Net = "unix"
		c.Addr = "/cloudsql/" + o.InstanceConnectionName
	} else {
		c.Net = "tcp"
		c.Addr = o.Host
	}
	c.ParseTime = true
	c.Loc = time.UTC
	c.Collation = "utf8mb4_0900_ai_ci"
	c.MultiStatements = multiStatements
	c.Params = map[string]string{"time_zone": "'+00:00'"}
	return c.FormatDSN()
}

// Open は DB に接続する。Cloud SQL の最小構成は同時接続数が少ないので、接続数を絞る。
func Open(o Options) (*sql.DB, error) {
	db, err := sql.Open("mysql", o.DSN(false))
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

// isDuplicate は、一意制約の違反（MySQL のエラー 1062）かどうか。
func isDuplicate(err error) bool {
	var me *driver.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// isDeadlock は、デッドロックで取り消されたか（MySQL が片方のトランザクションを取り消す。やり直せば通る）。
func isDeadlock(err error) bool {
	var me *driver.MySQLError
	return errors.As(err, &me) && me.Number == 1213
}
