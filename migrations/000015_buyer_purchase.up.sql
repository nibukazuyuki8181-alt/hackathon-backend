-- 12/4 決定: 交渉がまとまったあとの承認は購入者だけ。購入者の承認＝購入＋支払い（決済はモック）。
-- 取引に支払いの状態を足す。取り消しが成立したら返金済みにする。
ALTER TABLE orders
  ADD COLUMN payment_status ENUM('paid','refunded') NOT NULL DEFAULT 'paid' AFTER payment_label,
  ADD COLUMN paid_at DATETIME(3) NULL AFTER payment_status,
  ADD COLUMN refunded_at DATETIME(3) NULL AFTER paid_at;
-- すでにある取引は、成立した時点で支払い済み・取り消した時点で返金済みとして扱う
UPDATE orders SET paid_at = created_at WHERE paid_at IS NULL;
UPDATE orders SET payment_status = 'refunded', refunded_at = COALESCE(cancelled_at, created_at) WHERE status = 'cancelled';
-- いま確認待ちの交渉は、出品者の承認が済んだものとして扱う（出品者の承認はなくなった）
UPDATE negotiations SET seller_approved_at = COALESCE(seller_approved_at, last_activity_at) WHERE status = 'agreed';
