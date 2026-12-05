-- 交渉は1人ずつ、をやめて、複数の相手と同時に進める（12/5 決定）。
-- 出品・探しものの「negotiating」の状態で相手を排他するのをやめ、空き枠は進行中（running / agreed）の交渉の数で判定する。
-- 状態の値（ENUM の negotiating）は残すが、もう入れない。すでに negotiating の行は、募集中（active）に戻す。
UPDATE items SET status = 'active' WHERE status = 'negotiating';
UPDATE purchase_intents SET status = 'active' WHERE status = 'negotiating';
