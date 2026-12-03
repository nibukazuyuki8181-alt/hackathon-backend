-- 取引のあとの評価（星1〜5）。取引ごとに、購入者と出品者がそれぞれ1回ずつ相手を評価する。
CREATE TABLE ratings (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  order_id    BIGINT UNSIGNED NOT NULL,
  rater_id    BIGINT UNSIGNED NOT NULL,
  ratee_id    BIGINT UNSIGNED NOT NULL,
  stars       TINYINT UNSIGNED NOT NULL,
  comment     VARCHAR(200) NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  UNIQUE KEY uq_ratings_order_rater (order_id, rater_id),
  KEY idx_ratings_ratee (ratee_id),
  CONSTRAINT fk_ratings_order FOREIGN KEY (order_id) REFERENCES orders (id),
  CONSTRAINT fk_ratings_rater FOREIGN KEY (rater_id) REFERENCES users (id),
  CONSTRAINT fk_ratings_ratee FOREIGN KEY (ratee_id) REFERENCES users (id),
  CONSTRAINT chk_ratings_stars CHECK (stars BETWEEN 1 AND 5)
);
