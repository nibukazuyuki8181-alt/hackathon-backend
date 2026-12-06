-- マッチングの候補選びを「Embedding で広く拾う → Gemini の採点で絞る」の2段にする（12/6 決定）。
-- embeddings: 出品・探しものを文章にして作ったベクトル（float32 のリトルエンディアンの並び）。
--   text_hash は、もとの文章とモデルから作った印（変わっていなければ作り直さない）。
CREATE TABLE embeddings (
  kind        ENUM('item','intent') NOT NULL,
  ref_id      BIGINT UNSIGNED NOT NULL,
  text_hash   CHAR(64) NOT NULL,
  dims        SMALLINT UNSIGNED NOT NULL,
  vec         MEDIUMBLOB NOT NULL, -- 列名は vector にしない（Cloud SQL の MySQL 8.0 では VECTOR 型の予約語）
  updated_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (kind, ref_id)
);

-- matches.score: 採点の点数（0〜100）。similarity: 1段目の類似度（記録用）。前の方式で判定した行は NULL。
ALTER TABLE matches
  ADD COLUMN score TINYINT UNSIGNED NULL AFTER status,
  ADD COLUMN similarity FLOAT NULL AFTER score;
