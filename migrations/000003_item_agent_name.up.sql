-- 商品ごとのエージェントの名前（2026-12-02 決定）。持ち主の画面にだけ出し、Gemini には渡さない。
ALTER TABLE items ADD COLUMN agent_name VARCHAR(12) NULL AFTER negotiation_style;
