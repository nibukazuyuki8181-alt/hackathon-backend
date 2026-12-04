-- 一致・一致の可能性ありの判定を、Gemini を呼び直さずに候補として使い直せるように、
-- 交渉相手の並べ方に使う「あればうれしい条件の一致数」も残す。
ALTER TABLE matches ADD COLUMN preferred_hits TINYINT UNSIGNED NOT NULL DEFAULT 0 AFTER unconfirmed_keys;
