# hackathon-backend

UTTCハッカソン（Webコース）で開発している、**交渉型のフリマアプリ**のバックエンドです。（サービス名は未定、仮称 WANTED）

フロントエンド: https://github.com/nibukazuyuki8181-alt/hackathon-frontend

## どんなアプリか

**出品した商品が、自分で買い手を探して金額を相談する。** 商品一覧のないフリマアプリです。

- 出品者は、商品の写真を撮って「これ以上なら売る」金額を入れるだけ。出品した商品は一般には公開されません
- 購入者は、欲しいものを文章で書いて「これ以下なら買う」金額を入れるだけ。商品を探し回る必要はありません
- 出品した商品ごと・探しものごとにエージェントが付き、条件の合う組み合わせが見つかると、エージェント同士が金額を交渉します
- 金額の範囲や取引の成立など、ルールはすべて Go のコードが審判として決めます。人は最後に内容を確認して承認するだけです

## 技術構成

| 領域 | 技術 |
| --- | --- |
| バックエンド | Go（クリーンアーキテクチャ: handler / usecase / domain / repository / worker） |
| フロントエンド | React + TypeScript（[hackathon-frontend](https://github.com/nibukazuyuki8181-alt/hackathon-frontend)） |
| AI | Gemini（Vertex AI）: 写真と説明文の読み取り、探しものの条件への変換、マッチングの採点（Embedding で拾った候補を 0〜100 点で）、交渉 |
| 実行環境 | Cloud Run（バックエンド）、Vercel（フロントエンド） |
| データベース | Cloud SQL（MySQL 8.0）。ローカルは Docker Compose |
| 認証 | Firebase Authentication |
| 画像 | Cloud Storage |
| バックグラウンド処理 | Cloud Scheduler（1分ごとに jobs を処理） |

## 工夫している点（予定）

- 相手の希望金額（これ以上なら売る／これ以下なら買う）は、相手側のエージェントにも画面にも一切渡さない
- エージェントの提示額が範囲外なら Go が却下する。交渉のルールは Go の純粋な関数にしてテストで保証する
- 利用者が書いた文章はデータとして扱い、AIへの命令として解釈させない（プロンプトインジェクション対策）

## ドキュメント

- 設計書: `docs/`（作成中）

## 起動方法

Go 1.27 以上と Docker Desktop が必要です。

```
docker compose up -d --wait db   # ローカルの MySQL を起動（テーブルはサーバーの起動時に作られる）
go run ./cmd/server              # http://localhost:8080/health で {"status":"ok"} が返る
go test ./...                    # テスト（DB を使うテストは飛ばす）
TEST_DB_HOST=127.0.0.1:3306 TEST_DB_PASSWORD=local go test ./...   # DB を使うテストも含める
docker build -t hackathon-backend .   # Cloud Run と同じコンテナを作る
```

| 環境変数 | 既定値 | 意味 |
| --- | --- | --- |
| PORT | 8080 | 待ち受けるポート（Cloud Run が設定する） |
| APP_ENV | local | 実行環境 |
| ALLOWED_ORIGINS | http://localhost:5173 | ブラウザからの呼び出しを許可するフロントエンドのURL（カンマ区切り） |
| DB_USER / DB_PASSWORD / DB_NAME | root / local / hackathon | DB の接続情報（本番のパスワードは Secret Manager） |
| DB_HOST | 127.0.0.1:3306 | ローカルの DB の場所 |
| INSTANCE_CONNECTION_NAME | （なし） | Cloud SQL の接続名。設定すると unix ソケット（/cloudsql/…）でつなぐ |
| MIGRATE_ON_START | true | 起動時にマイグレーションを当てる |
| FIREBASE_PROJECT_ID | GCP のプロジェクトID | IDトークンの検証先 |
| DEMO_EMAILS | （なし） | テスト用アカウントとして扱うメールアドレス（カンマ区切り） |
| GCS_BUCKET | （なし） | 商品写真のバケット。空ならローカルのディスク（LOCAL_IMAGES_DIR）に置き、/local-images/ から配る |
| LOCAL_IMAGES_DIR / PUBLIC_BASE_URL | ./tmp/images / http://localhost:8080 | ローカル開発の写真の置き場所とURL |
| GEMINI_PROJECT / GEMINI_LOCATION / GEMINI_MODEL | GCPのプロジェクト / global / gemini-3.5-flash | Gemini の呼び出し先（ローカルは gcloud の ADC を使う） |
| GEMINI_THINKING_LEVEL / GEMINI_TEMPERATURE / GEMINI_TIMEOUT | low / 0.2 / 45s | Gemini の設定 |

## ディレクトリ構成

```
cmd/server/          起動と依存の組み立て
internal/config/     設定値の読み込み
internal/handler/    HTTP の入出力
internal/usecase/    ユースケース
internal/domain/     エンティティとルール、インターフェース
internal/repository/ DB・外部サービスの実装
internal/worker/     バックグラウンド処理（jobs）
migrations/          DB のマイグレーション（起動時に当てる）
prompts/             Gemini のプロンプト（版番号つき）
docs/                設計書
```
