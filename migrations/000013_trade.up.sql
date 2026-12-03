-- 取引の画面（配送の状況・手数料と利益・キャンセルの申請）と、マイページの住所・支払い方法。

-- 住所（1人1件。購入が確定したときに取引へ写し取り、出品者に発送先として見せる）
CREATE TABLE user_addresses (
  user_id         BIGINT UNSIGNED NOT NULL PRIMARY KEY,
  recipient_name  VARCHAR(60) NOT NULL,
  postal_code     VARCHAR(8) NOT NULL,
  prefecture      VARCHAR(10) NOT NULL,
  city            VARCHAR(60) NOT NULL,
  street          VARCHAR(100) NOT NULL,
  building        VARCHAR(100) NULL,
  phone           VARCHAR(20) NOT NULL,
  updated_at      DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  CONSTRAINT fk_user_addresses_user FOREIGN KEY (user_id) REFERENCES users (id)
);

-- いつも使う支払い方法。カード番号は持たない（会社名と下4桁の表示名だけ）
ALTER TABLE users
  ADD COLUMN payment_method ENUM('card','convenience','bank','carrier') NULL AFTER email_notify,
  ADD COLUMN payment_label VARCHAR(40) NULL AFTER payment_method;

-- 配送方法と送料の負担（出品のときに選ぶ）
ALTER TABLE items
  ADD COLUMN shipping_method ENUM('undecided','yupacket','nekopos','compact','takkyubin','letterpack','teikei') NOT NULL DEFAULT 'undecided' AFTER negotiation_style,
  ADD COLUMN shipping_payer ENUM('seller','buyer') NOT NULL DEFAULT 'seller' AFTER shipping_method;

-- 取引: 手数料と利益、配送の条件、発送先、受け取り、キャンセルの申請。
-- 取り消した取引は「1つの商品に取引は1件」の決まりから外す（取り消したあと、もう一度売れるように）
ALTER TABLE orders
  MODIFY status ENUM('awaiting_shipment','shipped','delivered','cancelled') NOT NULL DEFAULT 'awaiting_shipment',
  ADD COLUMN fee INT UNSIGNED NOT NULL DEFAULT 0 AFTER price,
  ADD COLUMN profit INT UNSIGNED NOT NULL DEFAULT 0 AFTER fee,
  ADD COLUMN shipping_method VARCHAR(20) NOT NULL DEFAULT 'undecided' AFTER profit,
  ADD COLUMN shipping_payer VARCHAR(10) NOT NULL DEFAULT 'seller' AFTER shipping_method,
  ADD COLUMN payment_method VARCHAR(20) NULL AFTER shipping_payer,
  ADD COLUMN payment_label VARCHAR(40) NULL AFTER payment_method,
  ADD COLUMN ship_to JSON NULL AFTER payment_label,
  ADD COLUMN delivered_at DATETIME(3) NULL AFTER shipped_at,
  ADD COLUMN cancel_requested_by ENUM('buyer','seller') NULL,
  ADD COLUMN cancel_reason VARCHAR(500) NULL,
  ADD COLUMN cancel_requested_at DATETIME(3) NULL,
  ADD COLUMN cancelled_at DATETIME(3) NULL,
  ADD COLUMN live_item_id BIGINT UNSIGNED AS (IF(status = 'cancelled', NULL, item_id)) STORED,
  ADD KEY idx_orders_item (item_id),
  ADD UNIQUE KEY uq_orders_live_item (live_item_id);
ALTER TABLE orders DROP INDEX uq_orders_item;
UPDATE orders SET fee = FLOOR(price * 5 / 100), profit = price - FLOOR(price * 5 / 100);
