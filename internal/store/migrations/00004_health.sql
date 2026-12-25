-- +goose Up
-- Satu baris yang ditulisi /healthz, untuk membuktikan database bisa ditulisi.
CREATE TABLE health (
    one        BOOLEAN     PRIMARY KEY DEFAULT TRUE CHECK (one),
    checked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO health DEFAULT VALUES;

-- +goose Down
DROP TABLE health;
