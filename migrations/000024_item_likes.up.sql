-- 候補の商品への「いいね」（12/7 決定）。押した本人にだけ見せる（出品者には見せない。数も出さない）。
-- 1人が1つの商品に1回だけ（主キー）。外したら行を消す。
CREATE TABLE IF NOT EXISTS item_likes (
  user_id     BIGINT UNSIGNED NOT NULL,
  item_id     BIGINT UNSIGNED NOT NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (user_id, item_id),
  KEY idx_item_likes_item (item_id),
  CONSTRAINT fk_item_likes_user FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT fk_item_likes_item FOREIGN KEY (item_id) REFERENCES items (id)
);
