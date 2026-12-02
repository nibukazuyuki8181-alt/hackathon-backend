// Package prompts は、Gemini に渡すプロンプトのテンプレートをバイナリに埋め込む。
// ファイル名に版番号を付け、変えるときは新しい版のファイルを作る（docs/変更が効く構成.md）。
package prompts

import "embed"

// FS はプロンプトのテンプレート。
//
//go:embed *.txt
var FS embed.FS
