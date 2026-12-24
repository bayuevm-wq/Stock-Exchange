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
- **Database & Cache**: PostgreSQL, Redis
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

## 🚀 Panduan Menjalankan Aplikasi

Sistem ini sangat mudah dijalankan karena seluruh infrastruktur *backend* dan *database* sudah dikemas menggunakan Docker.

### 1. Menjalankan Backend & Layanan Pendukung
Pastikan Docker sudah terinstal, lalu jalankan perintah berikut di *root* direktori proyek:
```bash
docker-compose up -d --build
```
Layanan yang akan otomatis berjalan:
- **API Server & WebSocket Gateway**: `http://localhost:8080`
- **PostgreSQL**: `localhost:5432`
- **Redis**: `localhost:6379`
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

### 3. Simulasi Pasar
Secara default, variabel lingkungan `SIMULATION_ENABLED=true` diaktifkan di *backend*, sehingga bot akan otomatis mengisi *order book*. Anda bisa langsung melihat pergerakan harga, pesanan yang mengalir di *order book*, dan grafik harga (*candlesticks*) yang bergerak secara *real-time* di *dashboard*.
