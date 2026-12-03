-- メッセージを、取引の成立（orders）ではなく、金額がまとまった時点（negotiations が agreed）から使えるようにする。
-- 会話は交渉ごとに1つ。取引が成立したら order_id を入れる。
ALTER TABLE conversations
  ADD COLUMN negotiation_id BIGINT UNSIGNED NULL AFTER id,
  MODIFY order_id BIGINT UNSIGNED NULL;
UPDATE conversations c JOIN orders o ON o.id = c.order_id SET c.negotiation_id = o.negotiation_id;
ALTER TABLE conversations
  MODIFY negotiation_id BIGINT UNSIGNED NOT NULL,
  ADD UNIQUE KEY uq_conversations_negotiation (negotiation_id),
  ADD CONSTRAINT fk_conversations_negotiation FOREIGN KEY (negotiation_id) REFERENCES negotiations (id);
-- いま確認待ちの交渉にも会話を作る
INSERT INTO conversations (negotiation_id, buyer_id, seller_id)
  SELECT n.id, n.buyer_id, n.seller_id FROM negotiations n
  WHERE n.status = 'agreed' AND NOT EXISTS (SELECT 1 FROM conversations c WHERE c.negotiation_id = n.id);
