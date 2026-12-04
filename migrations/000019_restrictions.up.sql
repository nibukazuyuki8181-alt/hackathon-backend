-- 出品禁止物のルール。
-- 「確かめてから出品」の分類で出品したことを残す（どの分類で、いつ出品者が「当てはまらないことを確かめました」と答えたか）。
-- 電池を内蔵する製品（battery）は確かめを求めないので、restriction_code だけが入る。
ALTER TABLE items
  ADD COLUMN restriction_code VARCHAR(30) NULL AFTER accept_offers,
  ADD COLUMN restriction_confirmed_at DATETIME(3) NULL AFTER restriction_code;
-- 写真の読み取り（/items/analyze）のときの AI の判定を、読み取った写真に残す。
-- 出品（POST /items）のとき、サーバー側でもう一度判定するのに使う（画面から送られてくる値は信用しない）。
ALTER TABLE item_images
  ADD COLUMN restriction_code VARCHAR(30) NULL AFTER kind,
  ADD COLUMN restriction_certainty VARCHAR(10) NULL AFTER restriction_code;
