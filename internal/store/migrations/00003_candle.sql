-- +goose Up
-- Candle 1 menit, termasuk yang sedang berjalan. Volumenya mencakup transaksi
-- antar-bot, yang tidak ada di tabel trades.
CREATE TABLE candles (
    symbol      TEXT        NOT NULL,
    minute      TIMESTAMPTZ NOT NULL,
    open_cents  BIGINT      NOT NULL CHECK (open_cents > 0),
    high_cents  BIGINT      NOT NULL CHECK (high_cents >= low_cents),
    low_cents   BIGINT      NOT NULL CHECK (low_cents > 0),
    close_cents BIGINT      NOT NULL CHECK (close_cents > 0),
    volume      BIGINT      NOT NULL CHECK (volume > 0),
    PRIMARY KEY (symbol, minute)
);

-- +goose Down
DROP TABLE candles;
