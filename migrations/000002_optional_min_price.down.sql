UPDATE items SET min_price = 300 WHERE min_price IS NULL;
ALTER TABLE items MODIFY min_price INT UNSIGNED NOT NULL;
