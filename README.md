# Real-Time Stock Exchange System 📈

Sistem bursa saham real-time dengan arsitektur berkinerja tinggi. Proyek ini dilengkapi dengan mesin pencocokan pesanan (matching engine), bot trading (market maker), pemrosesan order book dengan struktur data AVL Tree, serta dashboard frontend yang interaktif dan pemantauan metrik secara langsung.

## 🌟 Fitur Utama

- **Matching Engine Berkinerja Tinggi**: Mesin pencocokan pesanan (Order Matching Engine) in-memory untuk latensi ultra-rendah.
- **Real-Time Data**: Menggunakan WebSocket untuk menyiarkan perubahan Order Book, pembaruan harga (Ticker), dan eksekusi transaksi (Trades) secara langsung ke klien.
- **Market Simulator**: Terdapat bot otomatis yang menyimulasikan pergerakan pasar dan membuat order book selalu aktif.
- **Risk & Portfolio Management**: Validasi saldo dan posisi aset pengguna secara *real-time* sebelum pesanan diproses.
- **Monitoring**: Integrasi langsung dengan Prometheus dan Grafana untuk metrik performa (koneksi aktif, latensi transaksi, dll).
- **Frontend & Mobile**: Dilengkapi dengan Web Dashboard berbasis React (Vite) dan aplikasi Android asli (Kotlin).

> **Status Android:** aplikasinya bisa di-build menjadi APK debug dan diperiksa di CI, tetapi untuk sementara tidak cocok dengan format API yang baru (uang dalam sen, kolom berakhiran `_cents`). Aplikasinya juga belum diuji berjalan.

## 🛠️ Tech Stack

- **Backend**: Golang (Go 1.22+ dengan ServeMux)
- **Frontend**: React 19, TypeScript, Vite, Tailwind CSS, Zustand, Lightweight Charts
- **Mobile**: Android (Kotlin, Jetpack Compose)
- **Database**: PostgreSQL 16 (pgx, migrasi goose)
- **Monitoring**: Prometheus, Grafana
- **Infrastruktur**: Docker & Docker Compose

## ⚙️ Cara Kerjanya (How It Works)

Arsitektur aplikasi ini dibangun dengan konsep *event-driven* yang memisahkan antara proses komputasi berat dan IO jaringan untuk memastikan performa maksimal:

1. **Order Masuk**: Pengguna melakukan transaksi beli/jual (Limit Order atau Market Order) melalui HTTP REST API yang dilindungi dengan JWT Authentication. Rate limiter mencegah *spam request*.
2. **Risk Assessment**: Komponen `PortfolioManager` memvalidasi ketersediaan dana (untuk beli) atau aset (untuk jual). Jika valid, pesanan diterima dan dana/aset terkait akan dikunci sementara (*hold*).
3. **Matching Engine**: Pesanan diteruskan ke `EngineCoordinator` secara *asynchronous* melalui Go Channels. Pesanan masuk ke dalam **OrderBook** yang diimplementasikan menggunakan struktur data **AVL Tree**. Struktur ini memastikan proses pencarian, penyisipan, dan penghapusan pesanan memiliki kompleksitas algoritma yang efisien yaitu O(log N).
4. **Eksekusi Transaksi (Trade)**: Jika ada kecocokan antara harga beli (Bid) tertinggi dan jual (Ask) terendah, mesin akan mengeksekusi pesanan dan mencatat `Trade` (Transaksi).
5. **Event Distributor**: Setiap kali terjadi transaksi atau perubahan pada Order Book, sistem akan mendistribusikan *event* tersebut ke komponen WebSocket (*Hub*). Websocket secara instan menyiarkan (*broadcast*) pembaruan tersebut ke seluruh klien Web/Mobile yang terhubung.
6. **Market Simulator (Bot)**: Untuk menjaga agar kondisi pasar selalu memiliki likuiditas (simulasi yang hidup), `Simulator` berjalan di latar belakang menggunakan *goroutines*. Bot ini terus menempatkan dan membatalkan pesanan secara dinamis berdasarkan algoritma.
7. **Pemantauan Metrik**: Metrik sistem seperti koneksi aktif dan jumlah pesanan yang dieksekusi terus diukur dan disajikan melalui endpoint `/metrics` untuk Prometheus.

## 🛡️ Pagar Harga

- **Harga pasar** tiap saham adalah rata-rata harga tertimbang volume dari transaksi 5 menit terakhir. Kalau 5 menit tidak ada transaksi, nilai terakhirnya dipakai.
- Order yang mengambil likuiditas (MARKET, LIMIT, maupun STOP yang terpicu): pembeli tidak terisi di atas harga pasar + 5%, penjual tidak terisi di bawah harga pasar - 5%. Sisanya dibatalkan. Harga yang menguntungkan pemesan selalu boleh.
- Order LIMIT baru atau yang diubah dibalas 400 kalau harga belinya di atas +5% atau harga jualnya di bawah -5%. Bid sangat rendah dan ask sangat tinggi boleh menunggu.
- STOP dengan harga limit tidak diperiksa saat dipasang. Kalau saat terpicu harga limitnya di luar pagar, yang bisa diisi di dalam pagar diisi dan sisanya dibatalkan.
- Order MARKET beli juga dibatasi ask terbaik + 5% (dana yang dikunci).
- Harga acuan bot hanya mengikuti transaksi yang melibatkan bot. Bot selain market maker tidak terisi lebih dari 1% dari harga acuan itu.
- Market maker mengganti semua kuotasinya dalam satu perintah engine. Kuotasinya tidak ditolak pagar, supaya perdagangan tidak berhenti kalau harga pasar menjauh dari harga acuan bot.

**Batasnya:** harga pasar hanya seberat volume di jendelanya. Selagi bot berjalan jendelanya selalu berisi. Tanpa bot, atau tepat sesudah menyala ulang dari data yang lebih tua dari 5 menit, transaksi kecil antar-pengguna bisa menggeser harga pasar; dalam tes, 6 transaksi (63 lembar) sesudah 6 menit sepi menggesernya sekitar 16%.

## 🔐 Akun dan Batasan Akses

- Username 3 sampai 30 karakter: huruf, angka, titik, garis bawah, atau strip. Unik tanpa membedakan huruf besar dan kecil. `admin` dan `sim_bot_*` tidak bisa didaftarkan.
- Password minimal 8 karakter dan paling banyak 72 byte (batas bcrypt).
- WebSocket: hanya topik dan saham yang dikenal yang diterima, paling banyak 20 pesan per detik (lonjakan 60) per koneksi. Koneksi yang melanggar 20 kali ditutup.
- WebSocket: kanal publik tidak perlu login. Untuk kanal pribadi, pesan pertama `{"action":"auth","token":"..."}`. Token di alamat diabaikan.
- Isi permintaan paling besar 16 KB.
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

Diukur di satu mesin Windows 11 dengan PostgreSQL 18 lokal (`go test -v -run LongHistory ./cmd/exchange`): 100.000 order selesai, 100.000 transaksi, dan candle 30 hari untuk lima saham.

| | tanpa riwayat | dengan riwayat |
|---|---|---|
| Waktu sampai siap melayani | 0,56 d | 0,64 d |
| Heap Go | 4,0 MB | 6,1 MB |
| Memori proses (RSS) | 20,1 MB | 25,0 MB |

Satu halaman riwayat (50 atau 100 baris, pertama maupun terdalam): median 3–4 ms, terlama 7 ms dari 20 permintaan.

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
