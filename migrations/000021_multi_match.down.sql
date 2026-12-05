-- 進行中（running / agreed）の交渉がある出品・探しものを、前の「negotiating」の状態に戻す。
UPDATE items i SET i.status = 'negotiating'
 WHERE i.status = 'active' AND EXISTS (SELECT 1 FROM negotiations n WHERE n.item_id = i.id AND n.status IN ('running','agreed'));
UPDATE purchase_intents pi SET pi.status = 'negotiating'
 WHERE pi.status = 'active' AND EXISTS (SELECT 1 FROM negotiations n JOIN matches m ON m.id = n.match_id
       WHERE m.purchase_intent_id = pi.id AND n.status IN ('running','agreed'));
