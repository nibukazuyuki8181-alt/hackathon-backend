-- 購入者側の交渉係の質問（ask）で、どの項目について聞いたか（ask_key）を残す。
-- これまで保存していなかったので、次の1手を考えるときに、何を聞かれたのかが交渉係に伝わらなかった。
ALTER TABLE negotiation_messages ADD COLUMN ask_key VARCHAR(50) NULL AFTER price;
