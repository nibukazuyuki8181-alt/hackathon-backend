DROP TABLE user_blocks;
DROP TABLE reports;
DELETE FROM jobs WHERE type = 'auto_complete_order';
ALTER TABLE jobs MODIFY type ENUM('match_item','match_intent','negotiate_turn','expire_negotiation','send_email','summarize_negotiation','research_item','research_seed') NOT NULL;
ALTER TABLE orders DROP COLUMN cancel_reason_code, DROP COLUMN auto_complete_at, DROP COLUMN ship_deadline, DROP COLUMN payout_status;
