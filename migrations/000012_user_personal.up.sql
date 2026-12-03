-- 会員登録で集める本人の情報（取引の相手にも交渉係にも渡さない）と、利用規約・プライバシーポリシーへの同意の日時。
ALTER TABLE users
  ADD COLUMN family_name VARCHAR(30) NULL AFTER display_name,
  ADD COLUMN given_name VARCHAR(30) NULL AFTER family_name,
  ADD COLUMN family_kana VARCHAR(30) NULL AFTER given_name,
  ADD COLUMN given_kana VARCHAR(30) NULL AFTER family_kana,
  ADD COLUMN birth_date DATE NULL AFTER given_kana,
  ADD COLUMN terms_agreed_at DATETIME(3) NULL AFTER birth_date;
