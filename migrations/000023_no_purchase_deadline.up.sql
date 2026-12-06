-- 金額がまとまった候補の購入手続きの期限（3日）をなくす（12/7 決定）。
-- まとまった候補は、だれかが買う（ほかの人には sold_out のお知らせ）か、購入者が見送るか、出品・探しものが閉じられるまで残る。
-- いま agreed の交渉の期限を消し、まだ動いていない期限切れの job を取り除く（列と ENUM の値は、前の記録のために残す）。
UPDATE negotiations SET expires_at = NULL WHERE status = 'agreed';
DELETE FROM jobs WHERE type = 'expire_negotiation' AND status IN ('pending','running');
