// Package migrations は、DB のマイグレーション（golang-migrate の SQL ファイル）をバイナリに埋め込む。
// 起動時に未適用のものを順に当てる（internal/repository/mysql.Migrate）。
package migrations

import "embed"

// FS はマイグレーションの SQL ファイル。
//
//go:embed *.sql
var FS embed.FS
