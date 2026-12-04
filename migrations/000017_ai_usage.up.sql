-- 写真の読み取り（/items/analyze）と探しものの文章の読み取り（/intents/parse）の、1人あたりの1日の回数。
-- Gemini を呼ぶ口に上限を付けるために数える（日付は UTC）。
CREATE TABLE ai_usage (
  user_id     BIGINT UNSIGNED NOT NULL,
  kind        VARCHAR(20) NOT NULL,
  day         DATE NOT NULL,
  count       INT UNSIGNED NOT NULL DEFAULT 0,
  updated_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (user_id, kind, day),
  CONSTRAINT fk_ai_usage_user FOREIGN KEY (user_id) REFERENCES users (id)
);
