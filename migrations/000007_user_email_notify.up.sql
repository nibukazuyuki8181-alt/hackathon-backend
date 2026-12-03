-- お知らせの設定: メールで知らせるか（アプリ内のお知らせは常に届く）。
ALTER TABLE users ADD COLUMN email_notify BOOLEAN NOT NULL DEFAULT TRUE AFTER avatar_object;
