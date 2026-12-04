ALTER TABLE orders
  DROP COLUMN refunded_at,
  DROP COLUMN paid_at,
  DROP COLUMN payment_status;
