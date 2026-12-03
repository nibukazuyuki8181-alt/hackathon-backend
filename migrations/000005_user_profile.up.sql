-- プロフィール（2026-12-03 追加）: ひとこととアイコン写真。相手に見せてよいのはニックネーム・アイコン・ひとこと・取引の数だけ。
ALTER TABLE users
  ADD COLUMN bio VARCHAR(160) NULL AFTER display_name,
  ADD COLUMN avatar_object VARCHAR(255) NULL AFTER bio;
