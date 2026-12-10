# hackathon-backend

UTTCハッカソン（Webコース）で開発した、交渉型のフリマアプリ **wanted** のバックエンドです。

> **出品した商品が、自分で買い手を探す。**

- アプリ: https://hackathon-frontend-rho-azure.vercel.app （スマホで開くのがおすすめ。ログイン画面の「デモ用アカウントで試す」で、登録なしで使えます）
- フロントエンド: https://github.com/nibukazuyuki8181-alt/hackathon-frontend
- 設計書: [docs/](docs/README.md)（ER図・状態遷移・API の仕様・画面遷移）

## どんなアプリか

商品一覧のないフリマアプリです。

- **出品者**は、商品の写真を撮って「これ以上なら売る」金額を入れるだけです。出品した商品は一般には公開されません。
- **購入者**は、欲しいものを文章（または音声）で伝えて「これ以下なら買う」金額を入れるだけです。商品を探し回る必要はありません。
- 出品した商品ごと・探しものごとに AI のエージェントが付きます。条件の合う組み合わせが見つかると、エージェント同士が金額を交渉します。
- 1つの探しものは最大9件、1つの商品は最大9人と同時に交渉します。金額がまとまった候補は、購入者の「探す」タブに写真つきで並びます。購入者が「購入手続きへ」を押すと売買が成立します。いちばん早く買った人が買え、出品者は売れるまで購入者の金額を知りません。
- 決済はモックです（実際のお金は動きません）。

## 工夫した点

### AI に決めさせず、Go のコードが審判をする

- 相手の希望金額（これ以上なら売る／これ以下なら買う）は、相手側のエージェントのプロンプトにも、相手の画面・お知らせ・メールにも一切渡しません。
- 交渉係（Gemini）の発言は、Go の純粋な関数が審判します。範囲外の提示額・往復数の超過・発言の中の数字は却下し、合意の成立も Go が決めます。
- 利用者が書いた文章は区切ってデータとして渡し、AI への命令として解釈させません（プロンプトインジェクション対策）。

### 2段のマッチング

1. 出品と探しものを文章にして Embedding（gemini-embedding-001）にし、コサイン類似度の上位20件を分類をまたいで拾います。
2. 状態・金額の重なりを Go でふるい、軽いモデルが 0〜100 点で採点します。75点以上の相手とだけ、点数の高い順に交渉を始めます。

出品すると、商品が特定できた場合（型番・書名など）は Gemini が Google 検索で公開情報を調べてまとめ（下調べ）、採点・交渉・購入者への商品の説明に使います。

### 同時に操作されても壊れない

- 行ロックの順番（出品 → 探しもの → 交渉）をそろえ、一意制約と、デッドロック時のやり直しで、同じ商品が二重に売れないようにしています。交渉の枠の上限も、両方をロックした中で数えます。
- 同時購入・枠の上限には並行テストがあります。CI（GitHub Actions）で MySQL を立て、`go test -race` で回しています。
- AI の呼び出し・メール送信などは jobs テーブルに積み、`SELECT … FOR UPDATE SKIP LOCKED` で取り出して処理します。失敗したらやり直し、混んでいるときは後に回します。

### 取引の安全

- 出品禁止物（32分類）を、写真と文章から判定します。
- 代金の預かり、発送の期限（7日）、受け取りの自動完了、取り消しと返金の申請、通報を用意しています。
- メッセージで連絡先の交換やアプリ外での支払いの話が出たら、送る前に止めます。

## 構成

```mermaid
flowchart LR
  U[スマホのブラウザ] --> FE[Vercel<br/>React + TypeScript]
  FE -->|Firebase の IDトークン| BE[Cloud Run<br/>Go]
  U -.ログイン.-> FA[Firebase Authentication]
  BE --> DB[(Cloud SQL<br/>MySQL 8.0)]
  BE --> GCS[Cloud Storage<br/>商品写真]
  BE --> AI[Vertex AI<br/>Gemini・Embedding]
  SCH[Cloud Scheduler<br/>1分ごと] -->|OIDC| BE
  BE --> MAIL[SMTP<br/>メール通知]
```

| 領域 | 技術 |
| --- | --- |
| 言語・構成 | Go。handler → usecase → domain ← repository の向きで依存させる（domain は外部のパッケージを import しない） |
| データベース | Cloud SQL（MySQL 8.0）。マイグレーションは golang-migrate で、起動時に当てる |
| 認証 | Firebase Authentication（IDトークンを検証） |
| AI | Gemini（Vertex AI, `gemini-3.5-flash` と軽い判定用の `gemini-3.1-flash-lite`）、Embedding（`gemini-embedding-001`） |
| バックグラウンド処理 | jobs テーブル。Cloud Scheduler が1分ごとに `/internal/tick` を呼び、画面の定期更新のついでにも進める |
| デプロイ | main へのマージで Cloud Build がコンテナを作り、Cloud Run に出す |

## 起動方法

Go 1.27 以上と Docker Desktop が必要です。Gemini を使う機能は、gcloud のアプリケーションのデフォルト認証情報（ADC）で Vertex AI を呼びます。

```
docker compose up -d --wait db   # ローカルの MySQL を起動（テーブルはサーバーの起動時に作られる）
go run ./cmd/server              # http://localhost:8080/health で {"status":"ok"} が返る
go test ./...                    # テスト（DB を使うテストは飛ばす）
TEST_DB_HOST=127.0.0.1:3306 TEST_DB_PASSWORD=local go test ./...   # DB を使うテストも含める
docker build -t hackathon-backend .   # Cloud Run と同じコンテナを作る
```

### 主な環境変数

すべての設定値と既定値は [internal/config/config.go](internal/config/config.go) にあります。

| 環境変数 | 既定値 | 意味 |
| --- | --- | --- |
| PORT | 8080 | 待ち受けるポート（Cloud Run が設定する） |
| ALLOWED_ORIGINS / APP_BASE_URL | http://localhost:5173 | 呼び出しを許可するフロントエンドの URL と、メールに載せるアプリの URL |
| DB_USER / DB_PASSWORD / DB_NAME / DB_HOST | root / local / hackathon / 127.0.0.1:3306 | DB の接続情報（本番のパスワードは Secret Manager） |
| INSTANCE_CONNECTION_NAME | （なし） | Cloud SQL の接続名。設定すると unix ソケットでつなぐ |
| MIGRATE_ON_START | true | 起動時にマイグレーションを当てる |
| FIREBASE_PROJECT_ID | GCP のプロジェクト | IDトークンの検証先 |
| REQUIRE_EMAIL_VERIFIED | true | メールアドレスの確認が済んでいない人に、アプリの機能を使わせない |
| DEMO_EMAILS | （なし） | デモ用アカウントとして扱うメールアドレス（カンマ区切り） |
| GCS_BUCKET | （なし） | 商品写真のバケット。空ならローカルのディスク（LOCAL_IMAGES_DIR）に置く |
| GEMINI_PROJECT / GEMINI_LOCATION / GEMINI_MODEL / GEMINI_MODEL_LIGHT | GCP のプロジェクト / global / gemini-3.5-flash / gemini-3.1-flash-lite | Gemini の呼び出し先 |
| GEMINI_TIMEOUT | 45s | Gemini の1回の呼び出しの上限 |
| INTENT_MAX_PARALLEL / ITEM_MAX_PARALLEL | 9 / 9 | 1つの探しもの・1つの出品が同時に交渉する相手の数 |
| MAX_CONCURRENT_NEGOTIATIONS | 60 | 全体で同時に進める交渉の数 |
| MATCH_MIN_SCORE | 75 | 交渉を始める採点の下限 |
| SMTP_HOST / SMTP_PORT / SMTP_USER / SMTP_PASSWORD / MAIL_FROM | （なし） / 587 | メール通知の送信設定。SMTP_HOST が空なら、メールは送らずにログに出す |
| FEATURE_EMAIL / FEATURE_RESEARCH / FEATURE_DEMO_AUTO_APPROVE | true | メール通知・下調べ・デモ用の相手役の自動購入を止めるスイッチ |
| TICK_AUDIENCE / TICK_SERVICE_ACCOUNT | （なし） | `/internal/*` を呼べる Cloud Scheduler の OIDC トークンの検証。設定がなければ `/internal/*` は閉じる |

## デモ用のデータ

- 相手役の出品（約800件・AI で作った商品写真つき）と探しもの（107件）は、[scripts/](scripts/) の Python で作り、`POST /internal/seed`（Cloud Scheduler の `wanted-seed` を手動で実行）で作り直します。
- 作り直すと、相手役との進行中の交渉は取り消されます。そのあと、新しい出品の下調べに1〜2時間かかります。

## 交渉の自動評価

本番と同じ交渉の処理（Go の審判と Gemini の交渉係）で、決めた組み合わせの交渉をまとめて回し、成立率・範囲外の合意・非公開の金額の漏れ・審判が止めた提示・合意した金額の位置を集計します。DB の代わりにメモリを使うので、本番には触りません。

```
go run ./cmd/evalnego              # scripts/eval/scenarios.json の組み合わせを、決めた回数ずつ回す
go run ./cmd/evalnego -repeat 1 -only narrow
go run ./cmd/evalnego -merge a.json,b.json   # 分けて回した結果（-only ごとなど）を、1つの表にまとめ直す
```

結果は [docs/eval/](docs/eval/) に、表（Markdown）とすべてのやりとり（JSON）で残します。

## ディレクトリ構成

```
cmd/server/          起動と依存の組み立て
cmd/evalnego/        交渉の自動評価
internal/config/     設定値の読み込み
internal/handler/    HTTP の入出力
internal/usecase/    ユースケース
internal/domain/     エンティティとルール（交渉の審判・メッセージの安全など）、インターフェース
internal/repository/ DB（mysql）・Gemini・画像・メールの実装
internal/worker/     バックグラウンド処理（jobs）
migrations/          DB のマイグレーション（起動時に当てる）
prompts/             Gemini のプロンプト（版番号つき。どの版で生成したかを記録するため、古い版も残す）
scripts/             デモ用データの生成と、交渉の自動評価の組み合わせ
docs/                設計書
```
