-- 出品の下書き。フォームの内容をそのまま JSON で持つ（写真は item_images に item_id NULL のまま残る）。
CREATE TABLE item_drafts (
  id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  owner_id    BIGINT UNSIGNED NOT NULL,
  data        JSON NOT NULL,
  created_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at  DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  KEY idx_item_drafts_owner (owner_id, updated_at),
  CONSTRAINT fk_item_drafts_owner FOREIGN KEY (owner_id) REFERENCES users (id)
);
