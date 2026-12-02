-- 「これ以上なら売る」金額を空欄でも出品できるようにする（2026-12-02 決定）。
-- 空欄なら商品の交渉係はできるだけ高く売る方針で相談し、最後に出品者が金額を確認して決める。
ALTER TABLE items MODIFY min_price INT UNSIGNED NULL;
