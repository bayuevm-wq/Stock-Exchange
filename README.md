# Stock-Exchange: simulator bursa saham

Simulator bursa saham: backend Go (matching engine di memori, REST, WebSocket), web React, dan PostgreSQL. Lima saham tetap (AAPL, MSFT, GOOG, AMZN, TSLA) dengan bot yang membuat pasar. Bukan uang atau saham sungguhan.

## Fitur

- Order LIMIT, MARKET, dan STOP (dengan atau tanpa harga limit). Order LIMIT bisa dibatalkan dan diubah; STOP hanya bisa dibatalkan. Ubah order hanya lewat API.
- Pencocokan prioritas harga lalu waktu, satu goroutine per saham, order book AVL tree dengan antrean FIFO per harga.
- Dana dan saham dikunci sebelum order berlaku; saldo dan posisi tidak bisa minus. Order tidak bertemu order milik sendiri.
- Pagar harga 5% dari harga pasar (lihat di bawah).
- WebSocket untuk order book, transaksi, candle, ticker, dan perubahan order sendiri.
- Web: daftar dan login, grafik candle 1 menit dengan volume dan rata-rata bergerak, order book, transaksi terakhir, form order, portofolio dan order aktif, riwayat, dan leaderboard.
- Penyimpanan PostgreSQL dan pemulihan sesudah server mati.
- Metrik Prometheus di `/metrics` dan pemeriksaan `/healthz`.

## Status Android

Aplikasi Android (Kotlin, Jetpack Compose) bisa di-build menjadi APK debug dan diperiksa di CI, tetapi **tidak cocok dengan format API sekarang** (uang dalam sen, kolom berakhiran `_cents`) dan **belum pernah diuji berjalan**. Pengembangannya dibekukan sampai tahap 6 selesai.

## Keterbatasan

- **Harga bot bisa ditebak.** Harga acuan bot selalu ditarik ke harga awalnya (AAPL $175, MSFT $415, GOOG $170, AMZN $180, TSLA $175), makin kuat makin jauh. Membeli saat harga jauh di bawah harga awal dan menjual saat di atasnya cenderung untung.
- **Penyimpanan adalah batas throughput.** Di mesin ukur, di atas kira-kira 6.000–10.000 order per detik antrean tulis penuh dan order baru dibalas 503 sampai tersusul (lihat tabel).
- **Engine melambat mengikuti jumlah level harga.** Tiap perubahan book menyalin semua level untuk snapshot.
- **Likuiditas bot terbatas.** Order MARKET yang deras bisa ditolak karena tidak ada ask, atau tidak terisi.
- Satu proses dan satu database; order book ada di memori, jadi tidak bisa dijalankan lebih dari satu instance.
- Belum ada HTTPS. Di belakang proxy, rate limiter akan melihat semua pengguna sebagai satu alamat.
- `/metrics` terbuka tanpa login. Compose membuka Prometheus dan Grafana (password `admin`), dan Grafana belum punya sumber data atau dashboard. Jangan dipasang di internet apa adanya.

## Hasil Ukur

Diukur 25 Desember 2026 di satu laptop: Intel Core i5-12450H (8 core, 12 thread), RAM 16 GB, Windows 11, daya terhubung ke listrik, Go 1.26.0, PostgreSQL 18.3 lokal dengan pengaturan bawaan `initdb`. Klien, server, dan database ada di mesin yang sama, tanpa `-race`. Angka di Linux atau mesin lain akan berbeda. Semua perintah dijalankan dari akar repo.

### Latensi engine (commit `2820afa`)

```
go run ./cmd/bench engine
```

20.000 sampel per baris. Book berisi order 1 lembar, separuh beli dan separuh jual, 10 order per level harga (book 100.000 = 5.000 level per sisi). Jumlah order tetap selama pengukuran: pemulihannya tidak ikut diukur. "Dalam engine" adalah pemrosesan di goroutine engine; "sampai balasan" adalah `PlaceOrder` atau `CancelOrder` termasuk antrean channel. Ledger asli dipakai, database tidak.

Dalam mikrodetik:

| Operasi | Book | Dalam engine p50 | p99 | maks | Sampai balasan p50 | p99 | maks |
|---|---|---|---|---|---|---|---|
| Order masuk, tidak cocok | 1.000 | 2,0 | 16 | 216 | 2,6 | 14 | 1.369 |
| Satu pasangan cocok | 1.000 | 3,5 | 24 | 12.728 | 3,9 | 21 | 290 |
| Pembatalan | 1.000 | 1,9 | 13 | 1.294 | 2,5 | 13 | 215 |
| Order masuk, tidak cocok | 100.000 | 110 | 738 | 6.495 | 110 | 722 | 10.409 |
| Satu pasangan cocok | 100.000 | 110 | 738 | 6.472 | 113 | 724 | 6.571 |
| Pembatalan | 100.000 | 108 | 718 | 6.649 | 113 | 718 | 9.416 |

Book 100.000 order sekitar 50 kali lebih lambat karena snapshot menelusuri seluruh level (10.000 level) pada tiap perubahan. p99 dan maksimum diduga dipengaruhi garbage collector dan penjadwalan Windows; belum dibuktikan dengan profil.

### Dari klien HTTP sampai balasan (commit `55b7fd0`)

```powershell
$env:TEST_DATABASE_URL = "postgres://postgres@localhost:5432/postgres?sslmode=disable"
go run ./cmd/bench http
```

```bash
TEST_DATABASE_URL="postgres://postgres@localhost:5432/postgres?sslmode=disable" go run ./cmd/bench http
```

Password boleh lewat `PGPASSWORD`. Program ini menjalankan server asli dengan bot di database sementara yang dibuatnya sendiri (tidak membaca `DATABASE_URL`), 30 detik per baris sesudah pemanasan 5 detik. Tiap klien mengirim order berikutnya sesudah balasan sebelumnya datang. Rate limiter server tidak diubah: permintaan disebar ke 1.000 alamat loopback. Saldo pengguna benchmark dibuat $10 miliar supaya tidak habis.

Latensi dan order/detik hanya menghitung `POST /api/orders` yang berhasil. "Gagal" adalah balasan yang bukan sukses.

**LIMIT yang menunggu di book, lalu dibatalkan** (pembatalannya tidak masuk latensi):

| Klien | p50 ms | p99 ms | maks ms | order/detik | berhasil | gagal | sebab gagal |
|---|---|---|---|---|---|---|---|
| 1 | 0,140 | 0,364 | 40,7 | 3.215 | 96.449 | 0 | |
| 10 | 0,343 | 1,692 | 47,3 | 10.078 | 302.338 | 139.953 | 503 |
| 50 | 1,355 | 6,168 | 55,6 | 8.056 | 241.695 | 523.682 | 503 |

**MARKET 1 lembar, beli dan jual bergantian** (yang terisi disimpan sebagai transaksi):

| Klien | p50 ms | p99 ms | maks ms | order/detik | berhasil | gagal | sebab gagal | diterima tetapi tidak terisi |
|---|---|---|---|---|---|---|---|---|
| 1 | 0,153 | 0,458 | 36,0 | 5.450 | 163.513 | 1.446 | 400, tidak ada ask | 0 |
| 10 | 0,397 | 2,027 | 37,3 | 6.753 | 202.591 | 559.466 | 469.170 × 503, 90.296 × tidak ada ask | 66.771 |
| 50 | 2,036 | 11,058 | 51,8 | 6.323 | 189.703 | 559.362 | 497.731 × 503, 61.631 × tidak ada ask | 54.395 |

Pada 10 dan 50 klien antrean tulis mencapai batasnya (20.000 perubahan, atau perubahan tertua sudah 1 detik), jadi server menolak order dengan 503. Penolakan jauh lebih murah daripada order yang diterima, dan klien langsung mencoba lagi, sehingga jumlah gagalnya besar. Dugaan penyebabnya: satu goroutine penulis dengan satu koneksi database tidak mengimbangi laju order; belum diprofil.

### Biaya pencatatan metrik (commit `2820afa`)

```
go run ./cmd/bench overhead -count=5
```

Latensi p50 di dalam engine dengan dan tanpa metrik, 50.000 pasang sampel per jalan, 5 jalan:

| Operasi | Book 1.000 | Book 100.000 |
|---|---|---|
| Order masuk | +3,7% sampai +4,3% (sekitar +0,08 µs) | +0,2% sampai +0,3% |
| Pasangan cocok | +2,6% sampai +3,0% (sekitar +0,09 µs) | +0,2% sampai +0,3% |
| Pembatalan | +4,6% sampai +4,9% (sekitar +0,09 µs) | +0,3% sampai +0,4% |

### Menyala ulang dan halaman riwayat (commit `55b7fd0`)

```
go test -count=3 -v -run LongHistory ./cmd/exchange
```

Perlu `TEST_DATABASE_URL`. Isinya 100.000 order selesai, 100.000 transaksi, dan candle 30 hari untuk lima saham. Rentang dari 3 jalan:

| | tanpa riwayat | dengan riwayat |
|---|---|---|
| Waktu sampai siap melayani | 0,28–0,30 d | 0,21–0,42 d |
| Heap Go | 3,9–4,1 MB | 6,1–7,4 MB |
| Memori proses (RSS) | 20,7–21,4 MB | 24,5–25,6 MB |

Satu halaman riwayat (50 atau 100 baris, pertama maupun terdalam): median 0,7–1,3 ms, terlama 2,4 ms. Waktu menyala berubah-ubah antar jalan lebih besar daripada pengaruh riwayatnya.

## Metrik

| Metrik | Isi |
|---|---|
| `exchange_matching_latency_seconds` | Lama engine memproses, per `symbol` dan `operation` (`place`, `cancel`, `modify`, `quote` = satu kuotasi market maker), tanpa waktu antre. Bucket mulai 1 µs. |
| `exchange_active_orders` | Order yang menunggu di book, per `symbol` dan `side`. STOP yang belum terpicu tidak ada di book, jadi tidak dihitung. |
| `exchange_websocket_connections` | Koneksi WebSocket terbuka. Koneksi yang hilang tanpa penutupan TCP baru dilepas sesudah sekitar 60 detik. |
| `exchange_db_write_queue_length` | Perubahan yang belum ditulis ke database. |
| `exchange_db_write_queue_oldest_age_seconds` | Usia perubahan tertua di antrean itu. |
| `exchange_order_placements_total`, `exchange_trade_executions_total` | Jumlah order diterima dan transaksi. |

## Teknologi

Go 1.26, React 19, TypeScript, Vite, Tailwind CSS, Zustand, Lightweight Charts, PostgreSQL (pgx, migrasi goose), Prometheus, Grafana, Docker Compose.

## 🛡️ Pagar Harga

- **Harga pasar** tiap saham adalah rata-rata harga tertimbang volume dari transaksi 5 menit terakhir. Kalau 5 menit tidak ada transaksi, nilai terakhirnya dipakai.
- Order yang mengambil likuiditas (MARKET, LIMIT, maupun STOP yang terpicu): pembeli tidak terisi di atas harga pasar + 5%, penjual tidak terisi di bawah harga pasar - 5%. Sisanya dibatalkan. Harga yang menguntungkan pemesan selalu boleh.
- Order LIMIT baru atau yang diubah dibalas 400 kalau harga belinya di atas +5% atau harga jualnya di bawah -5%. Bid sangat rendah dan ask sangat tinggi boleh menunggu.
- STOP dengan harga limit tidak diperiksa saat dipasang. Kalau saat terpicu harga limitnya di luar pagar, yang bisa diisi di dalam pagar diisi dan sisanya dibatalkan.
- Order MARKET beli juga dibatasi ask terbaik + 5% (dana yang dikunci).
- Harga acuan bot hanya mengikuti transaksi yang melibatkan bot. Bot selain market maker tidak terisi lebih dari 1% dari harga acuan itu.
- Market maker mengganti semua kuotasinya dalam satu perintah engine. Kuotasinya tidak ditolak pagar, supaya perdagangan tidak berhenti kalau harga pasar menjauh dari harga acuan bot.

**Batasnya:** harga pasar hanya seberat volume di jendelanya. Selagi bot berjalan jendelanya selalu berisi. Tanpa bot, atau tepat sesudah menyala ulang dari data yang lebih tua dari 5 menit, transaksi kecil antar-pengguna bisa menggeser harga pasar; dalam tes, 6 transaksi (63 lembar) sesudah 6 menit sepi menggesernya sekitar 16% ke atas atau 14% ke bawah (`go test -count=1 -v -run BotsKeepTradingFar ./internal/simulation`).

## 🔐 Akun dan Batasan Akses

- Username 3 sampai 30 karakter: huruf, angka, titik, garis bawah, atau strip. Unik tanpa membedakan huruf besar dan kecil. `admin` dan `sim_bot_*` tidak bisa didaftarkan.
- Password minimal 8 karakter dan paling banyak 72 byte (batas bcrypt).
- WebSocket: hanya topik dan saham yang dikenal yang diterima, paling banyak 20 pesan per detik (lonjakan 60) per koneksi. Koneksi yang melanggar 20 kali ditutup.
- WebSocket: kanal publik tidak perlu login. Untuk kanal pribadi, pesan pertama `{"action":"auth","token":"..."}`. Token di alamat diabaikan.
- Isi permintaan paling besar 16 KB.
- REST: paling banyak 50 permintaan per detik (lonjakan 100) per alamat IP; lebih dari itu dibalas 429.
- Login berlaku 24 jam, juga sesudah server menyala ulang. Mengganti `ADMIN_PASSWORD` tidak mencabut token admin yang sudah dibuat; mengosongkannya mencabut.

## 💾 Penyimpanan Data

Disimpan di PostgreSQL: akun, saldo, posisi, order pengguna (aktif dan riwayat), transaksi yang melibatkan pengguna, dan harga terakhir tiap saham. Sesudah menyala ulang, order aktif antre lagi sesuai urutan semula.

- Engine tidak menunggu database. Perubahan ditulis tiap paling lama 50 ms, jadi kalau server mati mendadak, kira-kira 50 ms terakhir bisa hilang. Data yang tersimpan tetap konsisten: saldo dan posisi selalu cocok dengan transaksinya. Order yang terpotong di tengah jalan dituntaskan saat menyala (order MARKET dibatalkan sisanya).
- Kalau database putus, order baru, ubah order, dan pendaftaran dibalas 503, dan bot berhenti sementara. Pembatalan tetap jalan.
- Mati normal (Ctrl+C atau SIGTERM) menyimpan semua perubahan sebelum keluar.
- Hanya satu server per database.

Juga disimpan: candle 1 menit (beserta rata-rata harga tertimbang volumenya, untuk memulihkan harga pasar), termasuk yang sedang berjalan, dalam transaksi database yang sama dengan transaksinya. Candle disimpan 30 hari; yang lebih lama dihapus saat menyala dan tiap jam. Sesudah menyala ulang, candle menit berjalan dilanjutkan, grafik memuat sampai 500 candle terakhir, dan ticker 24 jam (perubahan, tertinggi, terendah, volume) dihitung dari candle tersimpan.

Belum disimpan: order, saldo, dan transaksi antar-bot. Jadi sesudah menyala ulang, daftar transaksi terakhir hanya berisi transaksi pengguna sampai ada transaksi baru.

## 📜 Riwayat

- `GET /api/orders/history` (order yang sudah selesai) dan `GET /api/trades/history` (transaksi sendiri, tanpa lawannya). Keduanya perlu login dan dibaca dari database, terbaru dulu.
- Balasannya `{"items": [...], "next_cursor": "..."}`. Halaman berikutnya: `?cursor=<next_cursor>`; `null` berarti habis. `?limit=` bawaannya 50, paling banyak 100.
- Sebelum menjawab, server menunggu perubahan yang sudah terjadi tersimpan, jadi order yang baru selesai selalu ada. Kalau lebih dari 1 detik, balasannya 503.

## ❤️ Pemeriksaan Kesehatan

`GET /healthz` membalas 200 `{"status":"ok"}` kalau database bisa ditulisi dan semua engine menjawab, selain itu 503 `{"status":"unavailable"}` tanpa rincian. Docker Compose memakainya sebagai healthcheck aplikasi.

## 🚀 Panduan Menjalankan Aplikasi

### 0. Membuat `JWT_SECRET`

Server menolak menyala tanpa `JWT_SECRET` berisi minimal 32 karakter. Buat nilai acak sendiri dan jangan menaruhnya di Git. Di PowerShell:

```powershell
$bytes = New-Object byte[] 32
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
$env:JWT_SECRET = [Convert]::ToBase64String($bytes)
```

Di Linux atau macOS: `export JWT_SECRET="$(openssl rand -base64 32)"`.

| Variable | Wajib | Isi |
|---|---|---|
| `JWT_SECRET` | ya | minimal 32 karakter acak |
| `DATABASE_URL` | ya | alamat PostgreSQL; password boleh di dalamnya atau lewat `PGPASSWORD` |
| `HOST` | tidak | alamat yang didengarkan; kosong berarti semua antarmuka |
| `ADMIN_PASSWORD` | tidak | minimal 12 karakter; akun `admin` hanya dibuat kalau diisi |
| `ALLOWED_ORIGINS` | tidak | asal lain yang boleh memakai API dan WebSocket, dipisah koma; kosong berarti hanya asal yang sama |
| `PORT` | tidak | bawaan 8080 |
| `SIMULATION_ENABLED` | tidak | `false` mematikan bot |

### 1a. Menjalankan backend tanpa Docker

Perlu PostgreSQL 16 atau lebih baru yang sedang berjalan. Buat database sekali saja (`psql` ada di folder `bin` PostgreSQL):

```powershell
$env:PGPASSWORD = Read-Host "Password user postgres"
psql -h localhost -U postgres -c "CREATE DATABASE exchange"
```

Lalu di terminal yang sama dengan langkah 0, dari *root* proyek:

```powershell
$env:DATABASE_URL = "postgres://postgres@localhost:5432/exchange?sslmode=disable"
go run ./cmd/exchange
```

Tabel dibuat sendiri saat server menyala. Hentikan dengan Ctrl+C.

### 1b. Atau dengan Docker Compose

Compose membaca `JWT_SECRET` dan `POSTGRES_PASSWORD` dari berkas `.env` (contoh: `.env.example`) dan gagal dengan pesan jelas kalau belum ada. Membuat `.env` sesudah langkah 0 di PowerShell:

```powershell
$db = New-Object byte[] 24
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($db)
"JWT_SECRET=$env:JWT_SECRET", "POSTGRES_PASSWORD=$([Convert]::ToBase64String($db))" | Out-File -Encoding ascii .env
docker compose up -d --build
```
Layanan yang akan otomatis berjalan:
- **API Server & WebSocket Gateway**: `http://localhost:8080`
- **PostgreSQL**: hanya di dalam jaringan Compose, portnya tidak dibuka
- **Prometheus**: `http://localhost:9090`
- **Grafana**: `http://localhost:3000`

### 2. Menjalankan Frontend (Web Dashboard)
Buka terminal baru, navigasikan ke direktori `frontend` dan jalankan:
```bash
cd frontend
npm install
npm run dev
```
Buka *browser* dan akses dashboard di `http://localhost:5173`.

### Tes database

Isi `TEST_DATABASE_URL` dengan alamat PostgreSQL yang boleh membuat database (misalnya database `postgres`). Tes membuat dan menghapus database sementaranya sendiri. Tanpa variabel ini tes database dilewati (di CI gagal). Tes E2E di `frontend/` juga memerlukannya.

### 3. Simulasi Pasar
Secara default, variabel lingkungan `SIMULATION_ENABLED=true` diaktifkan di *backend*, sehingga bot akan otomatis mengisi *order book*. Anda bisa langsung melihat pergerakan harga, pesanan yang mengalir di *order book*, dan grafik harga (*candlesticks*) yang bergerak secara *real-time* di *dashboard*.
