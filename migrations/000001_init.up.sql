-- 最初のテーブル一式（docs/ER図とテーブル定義.md）。日時は UTC、金額は円の整数。

CREATE TABLE users (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  firebase_uid  VARCHAR(128) NOT NULL,
  email         VARCHAR(255) NOT NULL,
  display_name  VARCHAR(50)  NOT NULL,
  role          ENUM('user','admin') NOT NULL DEFAULT 'user',
  is_demo       BOOLEAN NOT NULL DEFAULT FALSE,
  created_at    DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uq_users_firebase_uid (firebase_uid)
);

CREATE TABLE categories (
  id                  INT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name                VARCHAR(50) NOT NULL,
  attribute_keys      JSON NOT NULL,
  prompt_label_photo  BOOLEAN NOT NULL DEFAULT FALSE,
  UNIQUE KEY uq_categories_name (name)
);

CREATE TABLE items (
  id                 BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  owner_id           BIGINT UNSIGNED NOT NULL,
  category_id        INT UNSIGNED NOT NULL,
  name               VARCHAR(100) NOT NULL,
  `condition`        ENUM('new','like_new','good','fair','poor','bad') NOT NULL,
  description        TEXT NULL,
  min_price          INT UNSIGNED NOT NULL,
  negotiation_style  ENUM('quick','balanced','firm') NOT NULL DEFAULT 'balanced',
  status             ENUM('active','negotiating','sold','deleted') NOT NULL DEFAULT 'active',
  accept_offers      BOOLEAN NOT NULL DEFAULT TRUE,
  version            INT UNSIGNED NOT NULL DEFAULT 1,
  created_at         DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at         DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  KEY idx_items_market (status, accept_offers, category_id),
  KEY idx_items_owner (owner_id),
  CONSTRAINT fk_items_owner FOREIGN KEY (owner_id) REFERENCES users (id),
  CONSTRAINT fk_items_category FOREIGN KEY (category_id) REFERENCES categories (id)
);

CREATE TABLE item_images (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  item_id      BIGINT UNSIGNED NULL, -- 出品前のアップロードでは NULL。出品時に結び付ける
  owner_id     BIGINT UNSIGNED NOT NULL,
  object_name  VARCHAR(255) NOT NULL,
  kind         ENUM('main','label','damage','accessory') NOT NULL,
  sort_order   TINYINT UNSIGNED NOT NULL DEFAULT 0,
  created_at   DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_item_images_item (item_id),
  CONSTRAINT fk_item_images_item FOREIGN KEY (item_id) REFERENCES items (id),
  CONSTRAINT fk_item_images_owner FOREIGN KEY (owner_id) REFERENCES users (id)
);

CREATE TABLE item_attributes (
  id                   BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  item_id              BIGINT UNSIGNED NOT NULL,
  `key`                VARCHAR(50) NOT NULL,
  value                VARCHAR(255) NULL,
  verification_status  ENUM('unknown','inferred','observed','user_confirmed') NOT NULL,
  source               ENUM('photo','description','user') NULL,
  source_image_id      BIGINT UNSIGNED NULL,
  updated_at           DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  UNIQUE KEY uq_item_attributes (item_id, `key`),
  CONSTRAINT fk_item_attributes_item FOREIGN KEY (item_id) REFERENCES items (id),
  CONSTRAINT fk_item_attributes_image FOREIGN KEY (source_image_id) REFERENCES item_images (id)
);

CREATE TABLE purchase_intents (
  id                    BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id               BIGINT UNSIGNED NOT NULL,
  original_text         TEXT NOT NULL,
  category_id           INT UNSIGNED NOT NULL,
  required_attributes   JSON NOT NULL,
  preferred_attributes  JSON NOT NULL,
  desired_condition     ENUM('new','like_new','good','fair','poor','bad') NOT NULL,
  max_price             INT UNSIGNED NOT NULL,
  negotiation_style     ENUM('quick','balanced','firm') NOT NULL DEFAULT 'balanced',
  status                ENUM('active','negotiating','paused','fulfilled','deleted') NOT NULL DEFAULT 'active',
  created_at            DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at            DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  KEY idx_intents_market (status, category_id),
  KEY idx_intents_user (user_id),
  CONSTRAINT fk_intents_user FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT fk_intents_category FOREIGN KEY (category_id) REFERENCES categories (id)
);

CREATE TABLE matches (
  id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  item_id             BIGINT UNSIGNED NOT NULL,
  purchase_intent_id  BIGINT UNSIGNED NOT NULL,
  status              ENUM('match','possible','no_match','no_overlap','closed') NOT NULL,
  unconfirmed_keys    JSON NOT NULL,
  reason              VARCHAR(500) NULL,
  created_at          DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uq_matches_pair (item_id, purchase_intent_id),
  CONSTRAINT fk_matches_item FOREIGN KEY (item_id) REFERENCES items (id),
  CONSTRAINT fk_matches_intent FOREIGN KEY (purchase_intent_id) REFERENCES purchase_intents (id)
);

CREATE TABLE negotiations (
  id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  match_id            BIGINT UNSIGNED NOT NULL,
  item_id             BIGINT UNSIGNED NOT NULL,
  buyer_id            BIGINT UNSIGNED NOT NULL,
  seller_id           BIGINT UNSIGNED NOT NULL,
  status              ENUM('running','agreed','failed','completed','declined','expired','cancelled') NOT NULL DEFAULT 'running',
  round               TINYINT UNSIGNED NOT NULL DEFAULT 0,
  max_rounds          TINYINT UNSIGNED NOT NULL,
  next_turn           ENUM('buyer','seller') NULL,
  agreed_price        INT UNSIGNED NULL,
  agreement_reason    VARCHAR(500) NULL,
  buyer_approved_at   DATETIME(3) NULL,
  seller_approved_at  DATETIME(3) NULL,
  buyer_redo_used     BOOLEAN NOT NULL DEFAULT FALSE,
  seller_redo_used    BOOLEAN NOT NULL DEFAULT FALSE,
  last_activity_at    DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  expires_at          DATETIME(3) NULL,
  created_at          DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uq_negotiations_match (match_id),
  KEY idx_negotiations_item (item_id, status),
  KEY idx_negotiations_buyer (buyer_id, status),
  KEY idx_negotiations_seller (seller_id, status),
  KEY idx_negotiations_expiry (status, expires_at),
  CONSTRAINT fk_negotiations_match FOREIGN KEY (match_id) REFERENCES matches (id),
  CONSTRAINT fk_negotiations_item FOREIGN KEY (item_id) REFERENCES items (id),
  CONSTRAINT fk_negotiations_buyer FOREIGN KEY (buyer_id) REFERENCES users (id),
  CONSTRAINT fk_negotiations_seller FOREIGN KEY (seller_id) REFERENCES users (id)
);

CREATE TABLE negotiation_messages (
  id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  negotiation_id  BIGINT UNSIGNED NOT NULL,
  role            ENUM('buyer_agent','seller_agent','buyer_user','seller_user') NOT NULL,
  action          ENUM('offer','counteroffer','ask','answer','accept','reject','instruct') NOT NULL,
  price           INT UNSIGNED NULL,
  message         VARCHAR(500) NULL,
  reason          VARCHAR(500) NULL,
  prompt_version  VARCHAR(20) NULL,
  created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_negotiation_messages (negotiation_id, id),
  CONSTRAINT fk_negotiation_messages FOREIGN KEY (negotiation_id) REFERENCES negotiations (id)
);

CREATE TABLE item_notes (
  id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  item_id         BIGINT UNSIGNED NOT NULL,
  kind            ENUM('negotiation_summary','request') NOT NULL,
  body            JSON NOT NULL,
  negotiation_id  BIGINT UNSIGNED NULL,
  resolved_at     DATETIME(3) NULL,
  created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_item_notes (item_id, kind, resolved_at),
  CONSTRAINT fk_item_notes_item FOREIGN KEY (item_id) REFERENCES items (id),
  CONSTRAINT fk_item_notes_negotiation FOREIGN KEY (negotiation_id) REFERENCES negotiations (id)
);

CREATE TABLE orders (
  id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  item_id         BIGINT UNSIGNED NOT NULL,
  buyer_id        BIGINT UNSIGNED NOT NULL,
  seller_id       BIGINT UNSIGNED NOT NULL,
  price           INT UNSIGNED NOT NULL,
  negotiation_id  BIGINT UNSIGNED NOT NULL,
  status          ENUM('awaiting_shipment','shipped') NOT NULL DEFAULT 'awaiting_shipment',
  created_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  shipped_at      DATETIME(3) NULL,
  UNIQUE KEY uq_orders_item (item_id), -- 二重購入の防止
  KEY idx_orders_buyer (buyer_id),
  KEY idx_orders_seller (seller_id),
  CONSTRAINT fk_orders_item FOREIGN KEY (item_id) REFERENCES items (id),
  CONSTRAINT fk_orders_buyer FOREIGN KEY (buyer_id) REFERENCES users (id),
  CONSTRAINT fk_orders_seller FOREIGN KEY (seller_id) REFERENCES users (id),
  CONSTRAINT fk_orders_negotiation FOREIGN KEY (negotiation_id) REFERENCES negotiations (id)
);

CREATE TABLE conversations (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  order_id    BIGINT UNSIGNED NOT NULL,
  buyer_id    BIGINT UNSIGNED NOT NULL,
  seller_id   BIGINT UNSIGNED NOT NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uq_conversations_order (order_id),
  CONSTRAINT fk_conversations_order FOREIGN KEY (order_id) REFERENCES orders (id),
  CONSTRAINT fk_conversations_buyer FOREIGN KEY (buyer_id) REFERENCES users (id),
  CONSTRAINT fk_conversations_seller FOREIGN KEY (seller_id) REFERENCES users (id)
);

CREATE TABLE messages (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  conversation_id  BIGINT UNSIGNED NOT NULL,
  sender_id        BIGINT UNSIGNED NOT NULL,
  body             VARCHAR(1000) NOT NULL,
  created_at       DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_messages (conversation_id, created_at),
  CONSTRAINT fk_messages_conversation FOREIGN KEY (conversation_id) REFERENCES conversations (id),
  CONSTRAINT fk_messages_sender FOREIGN KEY (sender_id) REFERENCES users (id)
);

CREATE TABLE notifications (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id     BIGINT UNSIGNED NOT NULL,
  type        VARCHAR(40) NOT NULL,
  ref_id      BIGINT UNSIGNED NULL,
  read_at     DATETIME(3) NULL,
  emailed_at  DATETIME(3) NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_notifications_user (user_id, read_at),
  CONSTRAINT fk_notifications_user FOREIGN KEY (user_id) REFERENCES users (id)
);

CREATE TABLE jobs (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  type          ENUM('match_item','match_intent','negotiate_turn','expire_negotiation','send_email','summarize_negotiation') NOT NULL,
  ref_id        BIGINT UNSIGNED NOT NULL,
  status        ENUM('pending','running','done','failed') NOT NULL DEFAULT 'pending',
  attempts      TINYINT UNSIGNED NOT NULL DEFAULT 0,
  run_after     DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  locked_until  DATETIME(3) NULL,
  last_error    VARCHAR(500) NULL,
  created_at    DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_jobs_queue (status, run_after)
);

-- カテゴリの初期データ。項目のキーは英語、画面の表示名はフロントエンドの文言ファイルで持つ。
-- 全カテゴリ共通の項目（condition, damage, accessories）はコードの定数。
INSERT INTO categories (name, attribute_keys, prompt_label_photo) VALUES
  ('充電器・モバイルバッテリー', JSON_ARRAY('brand','model','max_output_w','ports','capacity_mah'), TRUE),
  ('イヤホン・ヘッドホン',       JSON_ARRAY('brand','model','connection','noise_cancelling'), TRUE),
  ('カメラ',                     JSON_ARRAY('brand','model','lens_included','sensor_size'), TRUE),
  ('PC周辺機器',                 JSON_ARRAY('brand','model','connection','device_type'), TRUE),
  ('スマートフォン・タブレット', JSON_ARRAY('brand','model','storage_gb'), TRUE),
  ('バッグ',                     JSON_ARRAY('brand','capacity_l','color','material'), FALSE),
  ('その他',                     JSON_ARRAY('brand','color'), FALSE);
