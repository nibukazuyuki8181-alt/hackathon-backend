-- 取引が成立していない会話（とそのメッセージ）を消して、order_id で結ぶ形に戻す。
DELETE m FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE c.order_id IS NULL;
DELETE FROM conversations WHERE order_id IS NULL;
ALTER TABLE conversations
  DROP FOREIGN KEY fk_conversations_negotiation,
  DROP INDEX uq_conversations_negotiation,
  DROP COLUMN negotiation_id,
  MODIFY order_id BIGINT UNSIGNED NOT NULL;
