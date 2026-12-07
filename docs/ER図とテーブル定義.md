# ER図とテーブル定義（MySQL 8.0）

- 文字コードは utf8mb4。ID は `BIGINT UNSIGNED AUTO_INCREMENT`、金額は円の整数 `INT UNSIGNED`、日時は `DATETIME(3)`（UTC）
- テーブルの変更はマイグレーション（golang-migrate）で行う。後から足す列は NULL を許す
- 🔒 は**本人向けのAPIにしか返さない列**。相手側のエージェントのプロンプトにも入れない

## ER図

```mermaid
erDiagram
    users ||--o{ items : "出品する"
    users ||--o{ purchase_intents : "探す"
    categories ||--o{ items : ""
    categories ||--o{ purchase_intents : ""
    items ||--o{ item_images : ""
    items ||--o{ item_attributes : ""
    items ||--o{ item_notes : "A2"
    item_images ||--o{ item_attributes : "読み取り元"
    items ||--o{ matches : ""
    purchase_intents ||--o{ matches : ""
    matches ||--o| negotiations : ""
    negotiations ||--o{ negotiation_messages : ""
    negotiations ||--o| orders : "成立"
    items ||--o| orders : ""
    orders ||--|| conversations : ""
    conversations ||--o{ messages : ""
    users ||--o{ notifications : ""
    users ||--o{ item_likes : "いいね"
    items ||--o{ item_likes : ""
    jobs }o..o{ negotiations : "ref_id"
```

## テーブル定義

### users

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| firebase_uid | VARCHAR(128) | × | UNIQUE |
| email | VARCHAR(255) | × | 🔒 |
| display_name | VARCHAR(50) | × | |
| bio | VARCHAR(160) | ○ | プロフィールのひとこと（12/3 追加。取引の相手にも見せる） |
| avatar_object | VARCHAR(255) | ○ | アイコン写真の Cloud Storage のオブジェクト名（12/3 追加） |
| role | ENUM('user','admin') | × | 既定 user |
| is_demo | BOOLEAN | × | 既定 false。テスト用アカウント（自動承認、メールを送らない） |
| email_notify | BOOLEAN | × | 既定 true。お知らせをメールでも送るか（マイページの「お知らせ」設定） |
| notify_lang | VARCHAR(5) | × | 既定 'ja'。お知らせのメールの言語（ja / en。環境設定の「通知の言語」） |
| family_name / given_name | VARCHAR(30) | ○ | 氏名（000012）。本人の画面にだけ出し、取引の相手にも交渉係にも渡さない |
| family_kana / given_kana | VARCHAR(30) | ○ | フリガナ（カタカナ） |
| birth_date | DATE | ○ | 生年月日 |
| terms_agreed_at | DATETIME(3) | ○ | 利用規約とプライバシーポリシーに同意した日時（会員登録のチェック） |
| created_at | DATETIME(3) | × | |

### categories

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | INT UNSIGNED | × | PK |
| parent_id | INT UNSIGNED | ○ | FK categories（大分類は NULL） |
| name | VARCHAR(50) | × | この段の名前。UNIQUE (parent_id, name) |
| attribute_keys | JSON | × | この段で足す項目のキー一覧（上の分類の項目は引き継ぐ。例: 中分類 `["brand","model"]`、小分類 `["max_output_w","ports"]`） |
| prompt_label_photo | BOOLEAN | × | 型番ラベルの撮影を促すか |
| sort_order | SMALLINT UNSIGNED | × | 同じ段の並び順 |

大分類 > 中分類 > 小分類 の木（一覧は docs/カテゴリ.md、データはマイグレーション 000006）。出品は子のない分類だけ、探しものはどの段でも選べ、その下の出品すべてと組み合わせる。全カテゴリ共通の項目（condition、damage、accessories）はコードの定数。

### items（出品）

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| owner_id | BIGINT UNSIGNED | × | FK users |
| category_id | INT UNSIGNED | × | FK categories |
| name | VARCHAR(100) | × | |
| condition | ENUM('new','like_new','good','fair','poor','bad') | × | 新品・未使用 〜 全体的に状態が悪い |
| description | TEXT | ○ | 出品者の自由記述 |
| min_price | INT UNSIGNED | ○ | 🔒 これ以上なら売る。12/4 から必須（API で空欄を受け付けない）。NULL は、それより前に空欄で登録された出品だけで、金額を決めるまでマッチングの候補から外す |
| negotiation_style | ENUM('quick','balanced','firm') | × | 既定 balanced。🔒（相手側に渡さない） |
| status | ENUM('active','negotiating','sold','deleted') | × | negotiating は 12/5 から入れない（交渉中も active。進行中の交渉の数で表す） |
| accept_offers | BOOLEAN | × | 売却の打診を受けるか |
| version | INT UNSIGNED | × | 楽観ロック用 |
| created_at / updated_at | DATETIME(3) | × | |

INDEX (status, accept_offers, category_id)、INDEX (owner_id)

### item_images

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| item_id | BIGINT UNSIGNED | ○ | FK items。出品前にアップロードした写真は NULL で、出品のときに結び付ける |
| owner_id | BIGINT UNSIGNED | × | FK users。アップロードした人（他人の写真を出品に使えないようにする） |
| object_name | VARCHAR(255) | × | Cloud Storage のオブジェクト名（公開URLは持たない。表示時に署名付きURLを作る） |
| kind | ENUM('main','label','damage','accessory') | × | |
| sort_order | TINYINT UNSIGNED | × | |
| created_at | DATETIME(3) | × | |

### item_attributes

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| item_id | BIGINT UNSIGNED | × | FK items |
| key | VARCHAR(50) | × | 共通項目＋カテゴリの項目 |
| value | VARCHAR(255) | ○ | 未確認なら NULL |
| verification_status | ENUM('unknown','inferred','observed','user_confirmed') | × | |
| source | ENUM('photo','description','user') | ○ | |
| source_image_id | BIGINT UNSIGNED | ○ | FK item_images |
| updated_at | DATETIME(3) | × | |

UNIQUE (item_id, key)

### item_notes（A2：商品の記憶と持ち主へのお願い）

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| item_id | BIGINT UNSIGNED | × | FK items |
| kind | ENUM('negotiation_summary','request') | × | |
| body | JSON | × | summary: {result, last_offer, reason_keys}、request: {template_id, keys} |
| negotiation_id | BIGINT UNSIGNED | ○ | FK negotiations |
| resolved_at | DATETIME(3) | ○ | お願いに対応した／見送った日時 |
| created_at | DATETIME(3) | × | |

全体が🔒（出品者本人と、その商品のエージェントだけが使う）。INDEX (item_id, kind, resolved_at)

### purchase_intents（探しもの）

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| user_id | BIGINT UNSIGNED | × | FK users |
| original_text | TEXT | × | 🔒 購入者が書いた文章 |
| category_id | INT UNSIGNED | × | FK categories |
| required_attributes | JSON | × | `{"criteria":[{"key":"max_output_w","op":"gte","value":"65"}],"summary":"…"}`（12/2 に形を決定。op は eq/gte/lte/contains） |
| preferred_attributes | JSON | × | `[{"key":…,"op":…,"value":…}]` |
| desired_condition | ENUM(items.condition と同じ) | × | これ以上の状態 |
| max_price | INT UNSIGNED | × | 🔒 これ以下なら買う |
| negotiation_style | ENUM('quick','balanced','firm') | × | 🔒 |
| status | ENUM('active','negotiating','paused','fulfilled','deleted') | × | negotiating は 12/5 から入れない（候補が並んでいても active） |
| created_at / updated_at | DATETIME(3) | × | |

INDEX (status, category_id)、INDEX (user_id)

### matches

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| item_id | BIGINT UNSIGNED | × | FK items |
| purchase_intent_id | BIGINT UNSIGNED | × | FK purchase_intents |
| status | ENUM('match','possible','no_match','no_overlap','closed') | × | closed は不成立で終わった組み合わせ（再マッチングしない）。12/6 から、採点が基準点（MATCH_MIN_SCORE）に届かない組み合わせも no_match |
| score | TINYINT UNSIGNED | ○ | 採点（0〜100。12/6〜）。Go のふるいで決めた判定・前の方式の判定は NULL |
| similarity | FLOAT | ○ | 1段目（Embedding）のコサイン類似度（記録用）。分類の木から補った相手は 0 |
| unconfirmed_keys | JSON | × | |
| reason | VARCHAR(500) | ○ | Gemini の採点の理由（記録用。画面には出さない） |
| created_at | DATETIME(3) | × | |

UNIQUE (item_id, purchase_intent_id)

### embeddings（12/6〜）

マッチングの候補を拾うためのベクトル。出品は「商品名・分類・項目・説明・下調べの要約」、探しものは「原文・まとめ・分類・条件」を文章にして作る（どちらも非公開の金額は入れず、文中の金額は伏せる）。件数が少ないので、Go で総当たりのコサイン類似度を計算する。

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| kind | ENUM('item','intent') | × | PK |
| ref_id | BIGINT UNSIGNED | × | PK（items.id か purchase_intents.id。外部キーは張らない） |
| text_hash | CHAR(64) | × | もとの文章とモデル名から作った印。同じなら作り直さない |
| dims | SMALLINT UNSIGNED | × | 次元 |
| vec | MEDIUMBLOB | × | float32 のリトルエンディアンの並び |
| updated_at | DATETIME(3) | × | |

### item_likes（いいね。000024。12/7〜）

探すタブの候補の商品に付ける「いいね」。押した本人にだけ見せる（出品者には見せない。数も出さない）。付けられるのは、購入者として交渉したことのある商品だけ。外したら行を消す。

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| user_id | BIGINT UNSIGNED | × | PK, FK users |
| item_id | BIGINT UNSIGNED | × | PK, FK items（INDEX） |
| created_at | DATETIME(3) | × | |

### negotiations

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| match_id | BIGINT UNSIGNED | × | FK matches、UNIQUE |
| item_id / buyer_id / seller_id | BIGINT UNSIGNED | × | FK |
| status | ENUM('running','agreed','failed','completed','declined','expired','cancelled') | × | |
| round | TINYINT UNSIGNED | × | 往復数 |
| max_rounds | TINYINT UNSIGNED | × | 開始時の設定値（やり直しで +2） |
| next_turn | ENUM('buyer','seller') | ○ | |
| agreed_price | INT UNSIGNED | ○ | |
| agreement_reason | VARCHAR(500) | ○ | |
| buyer_approved_at / seller_approved_at | DATETIME(3) | ○ | |
| buyer_redo_used / seller_redo_used | BOOLEAN | × | |
| last_activity_at | DATETIME(3) | × | |
| expires_at | DATETIME(3) | ○ | 使わない（12/7 に購入手続きの期限をなくした。いつも NULL） |
| created_at | DATETIME(3) | × | |

INDEX (item_id, status)、INDEX (buyer_id, status)、INDEX (seller_id, status)、INDEX (status, expires_at)

### negotiation_messages

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| negotiation_id | BIGINT UNSIGNED | × | FK negotiations |
| role | ENUM('buyer_agent','seller_agent','buyer_user','seller_user') | × | |
| action | ENUM('offer','counteroffer','ask','answer','accept','reject','instruct') | × | |
| price | INT UNSIGNED | ○ | |
| message | VARCHAR(500) | ○ | 金額を含まない（Go で検証） |
| reason | VARCHAR(500) | ○ | |
| prompt_version | VARCHAR(20) | ○ | |
| created_at | DATETIME(3) | × | |

`*_user` の行（人の指示）は🔒。指示した本人と、その側のエージェントにしか渡さない。

### orders

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| item_id | BIGINT UNSIGNED | × | FK items、**UNIQUE（二重購入の防止）** |
| buyer_id / seller_id | BIGINT UNSIGNED | × | FK users |
| price | INT UNSIGNED | × | 合意金額 |
| negotiation_id | BIGINT UNSIGNED | × | FK negotiations |
| status | ENUM('awaiting_shipment','shipped') | × | |
| created_at | DATETIME(3) | × | |
| shipped_at | DATETIME(3) | ○ | |

### conversations / messages

| テーブル | 列 | 備考 |
| --- | --- | --- |
| conversations | id, negotiation_id（UNIQUE, FK negotiations）, order_id（NULL可, FK orders）, buyer_id, seller_id, created_at | 金額がまとまった2人の会話（交渉ごとに1つ。000008 で変更）。金額がまとまった時点で作り、取引が成立したら order_id を入れる。まとまらずに終わった交渉（見送り・取消・不成立。期限切れは 12/7 より前の記録だけ）の会話は読むだけ |
| messages | id, conversation_id（FK）, sender_id（FK users）, body VARCHAR(1000), created_at | INDEX (conversation_id, created_at) |

### ratings（取引のあとの評価。000010。12/4 にいったんやめ、12/5 に戻した）

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| order_id | BIGINT UNSIGNED | × | FK orders。UNIQUE (order_id, rater_id) で1人1回 |
| rater_id / ratee_id | BIGINT UNSIGNED | × | FK users。評価した人・された人。INDEX (ratee_id) |
| stars | TINYINT UNSIGNED | × | 1〜5（CHECK） |
| comment | VARCHAR(200) | ○ | ひとこと |
| created_at | DATETIME(3) | × | |

評価できるのは、取引が終わってから14日間、当事者がそれぞれ1回。公開するのは、その取引で両方が評価し終えたときか、受け取りから14日たったとき。プロフィールには、公開された評価の平均（小数第1位）・件数・新しい5件と、成立した取引の数を出す。

### items に足した列（000011）

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| knowledge | TEXT | ○ | 下調べ。その商品の公開情報の要約（Gemini ＋ Google 検索）。特定できなければ NULL |
| knowledge_at | DATETIME(3) | ○ | 下調べした日時。INDEX (category_id, name, knowledge_at) で使い回しを探す |

jobs.type に research_item（出品の下調べ）と research_seed（相手役の出品の下調べ。後回し）を足した。

### 取引の画面・住所・支払い方法（000013）

- user_addresses: user_id（PK, FK users）, recipient_name, postal_code, prefecture, city, street, building, phone。1人1件
- users に payment_method（card / convenience / bank / carrier）と payment_label（例「VISA ・・・・1234」）。カード番号は持たない
- items に shipping_method（undecided / yupacket / nekopos / compact / takkyubin / letterpack / teikei）と shipping_payer（seller / buyer＝着払い）
- orders の status に delivered（受け取った）と cancelled を足し、fee・profit（販売手数料5%と販売利益）、shipping_method・shipping_payer、payment_method・payment_label、ship_to（購入が確定したときの購入者の住所 JSON）、delivered_at、cancel_requested_by・cancel_reason・cancel_requested_at・cancelled_at を足した
- 「1つの商品に取引は1件」は、生成列 live_item_id（取り消した取引は NULL）の UNIQUE で守る。取り消したあとは、もう一度売れる
- 配送の状況の「発送中」「配達中」は、shipped_at からの時間（SHIPPING_STEP ごと）で決める。配送会社とはつながない

### item_drafts（出品の下書き。000009。12/4 から使っていない。テーブルは残す）

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| owner_id | BIGINT UNSIGNED | × | FK users。INDEX (owner_id, updated_at) |
| data | JSON | × | 出品フォームの内容（形はフロントエンドが決める。サーバーが読むのは name と photos[].image_id だけ） |
| created_at / updated_at | DATETIME(3) | × | |


### notifications

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| user_id | BIGINT UNSIGNED | × | FK users |
| type | VARCHAR(40) | × | buyer_found / agreed / redo_requested / completed / failed / expired / shipped / item_request |
| ref_id | BIGINT UNSIGNED | ○ | 交渉・取引・お願いのID |
| read_at | DATETIME(3) | ○ | |
| emailed_at | DATETIME(3) | ○ | 二重送信の防止 |
| created_at | DATETIME(3) | × | |

INDEX (user_id, read_at)

### jobs

| 列 | 型 | NULL | 備考 |
| --- | --- | --- | --- |
| id | BIGINT UNSIGNED | × | PK |
| type | ENUM('match_item','match_intent','negotiate_turn','expire_negotiation','send_email','summarize_negotiation') | × | summarize は A2 |
| ref_id | BIGINT UNSIGNED | × | |
| status | ENUM('pending','running','done','failed') | × | |
| attempts | TINYINT UNSIGNED | × | |
| run_after | DATETIME(3) | × | |
| locked_until | DATETIME(3) | ○ | 処理中のリース |
| last_error | VARCHAR(500) | ○ | |
| created_at | DATETIME(3) | × | |

INDEX (status, run_after)。取り出しは `SELECT … FOR UPDATE SKIP LOCKED`。
