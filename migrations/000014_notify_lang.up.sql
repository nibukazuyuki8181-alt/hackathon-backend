-- お知らせのメールの言語（ja / en）。画面の言語とは別に選べる
ALTER TABLE users ADD COLUMN notify_lang VARCHAR(5) NOT NULL DEFAULT 'ja' AFTER email_notify;
