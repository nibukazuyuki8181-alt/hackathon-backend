DELETE FROM orders WHERE status = 'cancelled';
ALTER TABLE orders ADD UNIQUE KEY uq_orders_item (item_id);
ALTER TABLE orders
  DROP INDEX uq_orders_live_item, DROP INDEX idx_orders_item, DROP COLUMN live_item_id,
  DROP COLUMN cancelled_at, DROP COLUMN cancel_requested_at, DROP COLUMN cancel_reason, DROP COLUMN cancel_requested_by,
  DROP COLUMN delivered_at, DROP COLUMN ship_to, DROP COLUMN payment_label, DROP COLUMN payment_method,
  DROP COLUMN shipping_payer, DROP COLUMN shipping_method, DROP COLUMN profit, DROP COLUMN fee;
UPDATE orders SET status = 'shipped' WHERE status = 'delivered';
ALTER TABLE orders MODIFY status ENUM('awaiting_shipment','shipped') NOT NULL DEFAULT 'awaiting_shipment';
ALTER TABLE items DROP COLUMN shipping_payer, DROP COLUMN shipping_method;
ALTER TABLE users DROP COLUMN payment_label, DROP COLUMN payment_method;
DROP TABLE user_addresses;
