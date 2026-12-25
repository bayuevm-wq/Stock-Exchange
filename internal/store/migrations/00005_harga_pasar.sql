-- +goose Up
-- Rata-rata harga tertimbang volume tiap menit, untuk memulihkan harga pasar.
-- 0 berarti candle dibuat sebelum kolom ini ada.
ALTER TABLE candles ADD COLUMN vwap_cents BIGINT NOT NULL DEFAULT 0 CHECK (vwap_cents >= 0);

-- +goose Down
ALTER TABLE candles DROP COLUMN vwap_cents;
