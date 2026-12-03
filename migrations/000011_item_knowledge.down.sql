DELETE FROM jobs WHERE type IN ('research_item', 'research_seed');
ALTER TABLE jobs MODIFY type ENUM('match_item','match_intent','negotiate_turn','expire_negotiation','send_email','summarize_negotiation') NOT NULL;
ALTER TABLE items DROP KEY idx_items_knowledge, DROP COLUMN knowledge_at, DROP COLUMN knowledge;
