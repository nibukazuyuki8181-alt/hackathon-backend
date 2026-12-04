-- 取引の安全のルール（04_要件一覧/取引の安全のルール.md）。

-- S1 代金の預かり（モック）: 支払われた代金は運営が預かり（held）、購入者が受け取ると出品者の売上になる（released）。
--    取り消しが成立したら購入者に返す（refunded）。
-- S2 取引の自動完了: 発送から一定の日数（既定 9日）たつと、自動で受け取り済みにする日時。
-- S3 発送の期限: 購入の確定から一定の日数（既定 7日）。
-- S4 取り消しの申請の理由（not_shipped / not_as_described / mistake / other）。
ALTER TABLE orders
  ADD COLUMN payout_status ENUM('held','released','refunded') NOT NULL DEFAULT 'held' AFTER refunded_at,
  ADD COLUMN ship_deadline DATETIME(3) NULL AFTER payout_status,
  ADD COLUMN auto_complete_at DATETIME(3) NULL AFTER ship_deadline,
  ADD COLUMN cancel_reason_code VARCHAR(20) NULL AFTER cancel_reason;
-- すでにある取引: 受け取り済みは売上になった、取り消したものは返した、それ以外は預かっている
UPDATE orders SET payout_status = CASE status WHEN 'delivered' THEN 'released' WHEN 'cancelled' THEN 'refunded' ELSE 'held' END;
UPDATE orders SET ship_deadline = created_at + INTERVAL 7 DAY WHERE ship_deadline IS NULL;
UPDATE orders SET auto_complete_at = shipped_at + INTERVAL 9 DAY WHERE status = 'shipped' AND shipped_at IS NOT NULL;
UPDATE orders SET cancel_reason_code = 'other' WHERE cancel_requested_by IS NOT NULL AND cancel_reason_code IS NULL;

-- S2: 自動完了の仕事。いま発送済みの取引にも積む
ALTER TABLE jobs MODIFY type ENUM('match_item','match_intent','negotiate_turn','expire_negotiation','send_email','summarize_negotiation','research_item','research_seed','auto_complete_order') NOT NULL;
INSERT INTO jobs (type, ref_id, run_after)
  SELECT 'auto_complete_order', id, auto_complete_at FROM orders WHERE status = 'shipped' AND auto_complete_at IS NOT NULL;

-- S6 通報（運営が確認する記録）と、相手を避ける設定（エージェントは、避けている相手を交渉の相手にしない）
CREATE TABLE reports (
  id           BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  reporter_id  BIGINT UNSIGNED NOT NULL,
  target_type  ENUM('order','negotiation','conversation') NOT NULL,
  target_id    BIGINT UNSIGNED NOT NULL,
  reason_code  VARCHAR(20) NOT NULL,
  note         VARCHAR(500) NULL,
  created_at   DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  KEY idx_reports_target (target_type, target_id),
  KEY idx_reports_reporter (reporter_id, created_at),
  CONSTRAINT fk_reports_reporter FOREIGN KEY (reporter_id) REFERENCES users (id)
);

CREATE TABLE user_blocks (
  blocker_id  BIGINT UNSIGNED NOT NULL,
  blocked_id  BIGINT UNSIGNED NOT NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (blocker_id, blocked_id),
  KEY idx_user_blocks_blocked (blocked_id),
  CONSTRAINT fk_user_blocks_blocker FOREIGN KEY (blocker_id) REFERENCES users (id),
  CONSTRAINT fk_user_blocks_blocked FOREIGN KEY (blocked_id) REFERENCES users (id)
);
