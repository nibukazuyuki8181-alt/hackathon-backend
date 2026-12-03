-- 000006 を戻す。分類の木の出品・探しものは、元の7カテゴリのどれか（合わなければ「その他」）に戻す。
INSERT INTO categories (id, name, attribute_keys, prompt_label_photo) VALUES
  (1, '充電器・モバイルバッテリー', JSON_ARRAY('brand','model','max_output_w','ports','capacity_mah'), TRUE),
  (2, 'イヤホン・ヘッドホン', JSON_ARRAY('brand','model','connection','noise_cancelling'), TRUE),
  (3, 'カメラ', JSON_ARRAY('brand','model','lens_included','sensor_size'), TRUE),
  (4, 'PC周辺機器', JSON_ARRAY('brand','model','connection','device_type'), TRUE),
  (5, 'スマートフォン・タブレット', JSON_ARRAY('brand','model','storage_gb'), TRUE),
  (6, 'バッグ', JSON_ARRAY('brand','capacity_l','color','material'), FALSE),
  (7, 'その他', JSON_ARRAY('brand','color'), FALSE);
UPDATE items SET category_id = 1 WHERE category_id IN (105, 106, 107, 108, 109);
UPDATE items SET category_id = 2 WHERE category_id IN (110, 111, 112, 113);
UPDATE items SET category_id = 3 WHERE category_id IN (114, 115, 116, 117, 118, 119);
UPDATE items SET category_id = 4 WHERE category_id IN (120, 121, 122, 123, 124, 125, 126);
UPDATE items SET category_id = 5 WHERE category_id IN (101, 102, 103, 104);
UPDATE items SET category_id = 6 WHERE category_id IN (179, 180, 181, 182, 183, 184);
UPDATE items SET category_id = 7 WHERE category_id >= 100;
UPDATE purchase_intents SET category_id = 1 WHERE category_id IN (105, 106, 107, 108, 109);
UPDATE purchase_intents SET category_id = 2 WHERE category_id IN (110, 111, 112, 113);
UPDATE purchase_intents SET category_id = 3 WHERE category_id IN (114, 115, 116, 117, 118, 119);
UPDATE purchase_intents SET category_id = 4 WHERE category_id IN (120, 121, 122, 123, 124, 125, 126);
UPDATE purchase_intents SET category_id = 5 WHERE category_id IN (101, 102, 103, 104);
UPDATE purchase_intents SET category_id = 6 WHERE category_id IN (179, 180, 181, 182, 183, 184);
UPDATE purchase_intents SET category_id = 7 WHERE category_id >= 100;
DELETE FROM categories WHERE parent_id IS NOT NULL ORDER BY id DESC;
DELETE FROM categories WHERE id >= 100;
ALTER TABLE categories DROP FOREIGN KEY fk_categories_parent, DROP INDEX uq_categories_parent_name,
  DROP COLUMN sort_order, DROP COLUMN parent_id, ADD UNIQUE KEY uq_categories_name (name);
