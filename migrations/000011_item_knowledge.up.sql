-- 商品の下調べ（Gemini が Google 検索で調べた、その商品の公開情報の要約）。商品が特定できなければ空。
-- 一致の判定と交渉係に渡し、「中学生が読めるハッピーエンドの小説」のような漠然とした探しものにも合わせられるようにする。
ALTER TABLE items
  ADD COLUMN knowledge TEXT NULL AFTER description,
  ADD COLUMN knowledge_at DATETIME(3) NULL AFTER knowledge,
  ADD KEY idx_items_knowledge (category_id, name, knowledge_at);
ALTER TABLE jobs MODIFY type ENUM('match_item','match_intent','negotiate_turn','expire_negotiation','send_email','summarize_negotiation','research_item','research_seed') NOT NULL;
