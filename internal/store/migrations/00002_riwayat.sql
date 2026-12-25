-- +goose Up
-- Halaman riwayat diambil terbaru dulu per pengguna. Untuk order indeksnya sudah
-- ada (orders_user); transaksi perlu urutan di indeksnya.
DROP INDEX trades_buyer, trades_seller;
CREATE INDEX trades_buyer ON trades (buyer_id, seq);
CREATE INDEX trades_seller ON trades (seller_id, seq);
-- Nomor urut terbesar dicari saat menyala tanpa membaca seluruh riwayat.
CREATE INDEX orders_closed ON orders (closed_seq);

-- +goose Down
DROP INDEX orders_closed, trades_buyer, trades_seller;
CREATE INDEX trades_buyer ON trades (buyer_id);
CREATE INDEX trades_seller ON trades (seller_id);
