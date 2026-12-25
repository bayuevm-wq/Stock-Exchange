# Rencana pengembangan Stock-Exchange

Setiap tahap adalah satu pull request. Tahap berikutnya dimulai setelah pull request sebelumnya direview dan di-merge.

| Tahap | Isi | Branch |
|---|---|---|
| 1 | Bersihkan repo dan pasang CI | `tahap-1-ci` |
| 2 | Web tampil dengan data asli | `tahap-2-web-data-asli` |
| 3 | Harga dan jumlah memakai bilangan bulat | `tahap-3-bilangan-bulat` |
| 4A | Saldo aman, order aman, tes risiko | `tahap-4a-saldo-aman` |
| 4B | Rahasia, akun, dan batasan akses | `tahap-4b-keamanan` |
| 5A | Simpan dan pulihkan data di PostgreSQL | `tahap-5a-database` |
| 5B | Riwayat dari database, candle, `/healthz` | `tahap-5b-riwayat` |
| 6A | Ukur kecepatan dan perbarui README | `tahap-6a-benchmark` |
| 6B | Deploy demo | `tahap-6b-deploy` |

Keputusan yang berlaku untuk semua tahap:

- Jumlah saham selalu lembar utuh.
- Uang disimpan sebagai sen dalam `int64`.
- Fitur Android dibekukan sampai tahap 6 selesai, karena format API akan berubah di tahap 3. Sejak tahap 1B proyeknya bisa di-build menjadi APK debug dan diperiksa di CI, tetapi aplikasinya belum diuji berjalan. Tulis status ini di README.

---

## Tahap 1: Bersihkan repo dan pasang CI

**Tujuan:** setiap perubahan berikutnya diperiksa otomatis.

**Pekerjaan**

1. Hapus `exchange.exe` dengan `git rm`. Jangan menulis ulang riwayat Git.
2. Tambah `.gitignore` di root (binary, `.env`, `node_modules`, `dist`, hasil build Android) dan `.dockerignore`.
3. Jalankan `gofmt -w .` sebagai commit tersendiri. Saat ini 7 file belum terformat.
4. Jalankan `go mod tidy`. Semua dependensi saat ini tertulis `// indirect`, termasuk yang dipakai langsung.
5. Buat `.github/workflows/ci.yml` untuk pull request dan push ke `main`:
   - backend: cek `gofmt`, `go vet`, `go build`, `go test -race ./...`
   - frontend: `npm ci`, `npm run build`, `npm run lint`
   - Docker: `docker build` tanpa push
6. Lint frontend punya 26 error. Untuk tahap ini saja, langkah lint boleh `continue-on-error`. Tahap 2 mencabutnya.
7. Jalankan `npm audit fix` tanpa `--force`. Temuan saat ini hanya di dependensi development.

**Selesai jika**

- Job backend, build frontend, dan Docker hijau di pull request.
- `git ls-files` tidak memuat `exchange.exe`.
- Tidak ada perubahan perilaku program.

---

## Tahap 2: Web tampil dengan data asli

**Tujuan:** setelah login, web tampil dan semua angkanya berasal dari server.

**Bug yang sudah dibuktikan**

- Halaman kosong setelah login. `TradingChart.tsx` memanggil `addCandlestickSeries`, `addHistogramSeries`, dan `addLineSeries`, yang sudah tidak ada di `lightweight-charts` 5. Gantinya `chart.addSeries(CandlestickSeries, opsi)`, dan seterusnya. `as any` menyembunyikan error ini dari TypeScript.
- Sebagian besar pesan WebSocket gagal dibaca. `writePump` di `internal/websocket/hub.go` menggabungkan beberapa JSON dalam satu frame.
- Order book tetap berisi AAPL setelah pindah ke MSFT. `onmessage` di `useWebSocket.ts` menyimpan `selectedSymbol` lama.
- Bot menumpuk order, sekitar 460 per saham setelah 40 detik. `clearBotOrders` mengambil order bot dari semua saham lalu membatalkannya di satu saham.
- Kolom ask terbalik. Server mengirim ask dari termurah, tetapi `OrderBook.tsx` menganggap yang terakhir termurah, sehingga spread salah dan yang tampil justru ask terjauh.

**Pekerjaan: backend**

1. Kirim satu pesan JSON per frame WebSocket.
2. Lacak order bot per bot dan per saham. Order sisa milik bot trend juga harus dibatalkan.
3. Siarkan `market.ticker` dari transaksi asli: harga terakhir, perubahan, tertinggi, terendah, volume. Rentangnya 24 jam terakhir, atau sejak server menyala bila belum 24 jam. Samakan isi `GET /api/market/ticker/{symbol}`, yang kini memakai bid/ask sebagai high/low.
4. Kirim semua ticker saat klien berlangganan, supaya layar tidak menunggu transaksi berikutnya.
5. Candle dibedakan berdasarkan waktu yang dibulatkan ke menit, bukan `Minute()`. Sekarang transaksi tepat satu jam kemudian bisa masuk ke candle lama.
6. Hormati parameter `depth` di endpoint order book. Batasi 1 sampai 20.
7. Hapus endpoint `/api/admin/control`, yang tidak melakukan apa pun dan tidak memeriksa login.

**Pekerjaan: web**

1. Perbaiki ketiga pemanggilan grafik dan hapus `as any` di sekitarnya.
2. Hapus `generateMockCandles`, `generateMockLevels`, `generateMockTrades`, harga bawaan, dan persentase bawaan di `WatchList.tsx`, `App.tsx`, dan `TradeForm.tsx`. Ganti dengan "Belum ada data".
3. Hapus layar 2FA palsu, yang menerima 6 digit apa pun, dan tautan lupa password palsu.
4. Hapus tab admin. Tombol halt dan shock hanya mengubah teks di layar.
5. Hapus tombol timeframe 5m, 15m, dan 1h, yang tidak berefek.
6. Saat saham diganti: berhenti berlangganan saham lama, berlangganan saham baru, dan abaikan pesan saham lama.
7. Perbaiki koneksi ulang: koneksi yang ditutup sengaja (logout, ganti token) tidak boleh menyambung lagi sendiri.
8. Hapus `console.log` yang mencetak alamat WebSocket, karena memuat token.
9. Ganti semua alamat `http://${host}` dengan alamat relatif `/api` dan `/ws`, lalu atur proxy di `vite.config.ts`.
10. Muat ulang portofolio, order aktif, dan riwayat saat pesan `user.orders` masuk.
11. Jika API membalas 401, keluarkan pengguna ke halaman login.
12. Bereskan semua error lint dan cabut `continue-on-error` di CI.

**Tes wajib**

- Go: setiap frame WebSocket adalah satu JSON valid, juga saat banyak pesan datang bersamaan.
- Go: setelah simulator berjalan, jumlah order bot per saham tidak terus bertambah.
- Playwright di CI dengan backend asli: daftar, login, terminal tampil, tidak ada error di konsol. Pindah ke MSFT, lalu semua harga order book ada di kisaran harga MSFT.

**Selesai jika**

- `grep -rn "Math.random\|generateMock" frontend/src` kosong.
- Saat backend dimatikan, halaman tetap tampil dan menulis "Belum ada data".
- Lampirkan tangkapan layar terminal di pull request.

---

## Tahap 3: Harga dan jumlah memakai bilangan bulat

**Tujuan:** tidak ada selisih pembulatan pada uang dan saham.

**Keputusan**

- Harga dan saldo: `int64` dalam sen. Jumlah saham: `int64` lembar.
- Nama kolom JSON uang berakhiran `_cents` (`price_cents`, `stop_price_cents`, `balance_cents`). `quantity` tetap `quantity`.
- Posisi menyimpan total biaya (`cost_basis_cents`), bukan harga rata-rata. Harga rata-rata dihitung saat ditampilkan.
- Saat sebagian posisi dijual, biaya yang keluar = `cost_basis * jumlah_jual / jumlah_posisi`, dibulatkan ke bawah. Penjualan terakhir membawa seluruh sisanya.
- `float64` hanya boleh untuk persentase, metrik, rate limiter, dan pengacak simulator.

**Pekerjaan**

1. Ubah `internal/model`, `book`, `matching`, `risk`, `api`, dan `simulation`. Kunci harga di AVL tree dan map menjadi `int64`.
2. Bot menghitung harga dalam sen dan jumlah dalam lembar utuh. Bid bot harus selalu di bawah ask-nya.
3. Tolak order di luar batas dengan 400: jumlah 1 sampai 1.000.000 lembar, harga 1 sen sampai $1.000.000. Pastikan harga kali jumlah tidak melampaui `int64`.
4. Tolak kolom JSON yang tidak dikenal, supaya klien lama yang mengirim `price` mendapat error yang jelas.
5. Web: satu modul untuk mengubah teks ke sen dan sen ke teks. Ubah teks ke sen lewat pemisahan string, bukan `parseFloat(x) * 100`. Tombol persen membulatkan lembar ke bawah.
6. Sesuaikan `schema.sql` ke `BIGINT` supaya tahap 5 memakai tipe yang benar.

**Tes wajib**

- `"0.29"` menjadi 29 dan `"1.15"` menjadi 115. `"1.155"`, `"-1"`, dan teks kosong ditolak.
- Beli 3 lembar dengan biaya 1.000 sen, jual satu per satu: total biaya yang keluar tepat 1.000.
- Order dengan jumlah pecahan ditolak dengan 400.

**Selesai jika**

- `grep -rn float64 --include=*.go internal` hanya menyisakan pemakaian yang diizinkan. Tulis daftarnya di pull request.
- Tes Playwright dari tahap 2 tetap lulus.

---

## Tahap 4A: Saldo aman, order aman, tes risiko

**Tujuan:** tidak ada cara membuat saldo atau posisi minus, dan tidak ada yang bisa menyentuh order orang lain.

**Bug yang sudah dibuktikan lewat API**

| Yang dilakukan | Hasil sekarang | Hasil yang benar |
|---|---|---|
| Saldo $10.000, pasang 5 order beli @ $10.000, semua terisi | Saldo -$40.000 | Order ke-2 sampai ke-5 ditolak |
| Order MARKET dengan harga kiriman 0,0001 | Saldo -$1,74 juta | Harga kiriman ditolak dengan 400 |
| Tipe order `NGAWUR` | Dieksekusi seperti order market | 400 |
| Pengguna B membatalkan atau mengubah order A | Berhasil | 404, order A tidak berubah |
| Ubah order sampai langsung terisi penuh | Transaksi hilang, saldo tetap | Transaksi, saldo, dan posisi tercatat |
| Ubah order dengan jumlah -1 | Error, tetapi order asli ikut hilang | 400, order asli tetap ada |
| Pasang jual $1 juta yang tidak laku | Ekuitas naik ke $2 juta | Ekuitas tidak berubah |

**Keputusan**

- Dana dikunci secara atomik saat order diterima, di bawah satu lock yang sama dengan pengecekannya. Saldo punya dua angka: total dan terkunci. Yang boleh dipakai adalah selisihnya. Aturan yang sama berlaku untuk saham.
- LIMIT beli mengunci harga kali jumlah. Kalau terisi lebih murah, selisihnya langsung dilepas.
- MARKET beli memakai batas harga: ask terbaik ditambah 5%, dibulatkan ke atas. Dana dikunci sebesar batas itu, engine tidak boleh melewatinya, dan sisa yang tidak terisi dibatalkan. Kalau tidak ada ask, order ditolak.
- STOP beli tanpa harga limit mengunci harga stop ditambah 5%. Batas itu juga berlaku saat dieksekusi.
- Order jual mengunci lembar saham sejak diterima, termasuk STOP.
- Batal, ditolak, atau sisa yang hangus melepas kuncian tepat satu kali.
- Harga terakhir hanya berubah karena transaksi.
- Order yang akan bertemu order milik pengguna yang sama: sisa order baru dibatalkan.
- Bot mengikuti aturan risiko yang sama. Beri modal awal uang dan saham yang cukup.

**Kejelasan tambahan**

- Saat balasan order, batal, atau ubah dikirim ke klien, saldo, posisi, dan kuncian sudah final. Penyelesaian transaksi tidak menunggu antrean event. Beli lalu langsung jual selalu berhasil.
- Side selain BUY/SELL dan tipe selain LIMIT/MARKET/STOP ditolak dengan 400. MARKET dengan `price_cents` selain 0 ditolak dengan 400.
- Ubah order: kuncian baru dan lama ditukar secara atomik. Kalau dana untuk order baru kurang, order lama tetap utuh di posisi antreannya.
- Market maker memakai satu akun untuk bid dan ask. Order likuiditas awal ikut dilacak dan dibersihkan di langkah pertama. Setiap bot mendapat saham awal untuk semua simbol.
- Bot dan admin tidak tampil di leaderboard.
- API portofolio menambah `reserved_cents` dan jumlah saham terkunci per posisi. Web menampilkan dana yang bisa dipakai dan dana terkunci secara terpisah, dan tombol persen memakai yang bisa dipakai. Posisi 0 lembar tidak tampil di tabel, tetapi laba terealisasinya tetap dihitung.

**Pekerjaan** (nomor mengikuti daftar Tahap 4 semula)

1. Terapkan penguncian di `internal/risk`.
2. Cek kepemilikan di dalam engine untuk batal dan ubah, termasuk untuk order STOP. Untuk ubah order: validasi dulu, sesuaikan kuncian, baru ganti ordernya.
3. ID order dan transaksi memakai `crypto/rand.Text()`, bukan nomor urut atau waktu.
15. Pesan `market.trades` dan `GET /api/market/trades` tidak boleh membocorkan ID pengguna dan ID order. Sekarang keduanya mengirim `buyer_id`, `seller_id`, `buyer_order_id`, dan `seller_order_id` ke siapa saja.
16. Order yang gagal diubah tetap ada di bursa dan di daftar order aktif. Sekarang ordernya hilang dari bursa tetapi masih tampil aktif. Sejak tahap 3, handler HTTP menolak jumlah dan harga di luar batas sebelum sampai ke engine, tetapi engine masih membatalkan order lama lebih dulu.
17. Order bot tidak disimpan di `openOrders` dan `orderHistory` milik handler API. Sekarang riwayatnya bertambah sekitar 80 per detik tanpa batas.

Nomor 4 dan 5 sudah selesai di tahap 2 dan harus dipertahankan.

**Tes wajib**

- Satu tes per baris di tabel bug, lewat HTTP. Tunjukkan bahwa tes itu gagal sebelum perbaikan.
- Tes unit `internal/risk` untuk setiap jenis order: kunci, terisi sebagian, terisi lebih murah, batal, dan ditolak.
- Tes acak: ribuan order, ubah, dan batal dari banyak pengguna secara bersamaan. Setelah setiap putaran:
  - total uang dan total lembar tiap saham sama dengan awal
  - tidak ada saldo atau posisi minus
  - setelah semua order dibatalkan, tidak ada dana atau saham yang masih terkunci
- `go test -race ./...` bersih, termasuk tes yang membaca API saat engine berjalan.
- Invarian tambahan di tes acak: dana terkunci setiap pengguna selalu sama dengan jumlah kebutuhan semua order aktifnya, begitu juga sahamnya. Pengguna bermodal kecil supaya penolakan benar-benar terjadi, dan seed acak dicetak saat gagal.
- Langkah bot setara 24 jam tanpa menunggu waktu nyata: bid dan ask tetap ada dan tidak ada order bot yang ditolak karena dana atau saham kurang.

**Selesai jika**

- Semua tes di atas lulus di CI.
- Cakupan tes `internal/risk` minimal 90%.

---

## Tahap 4B: Rahasia, akun, dan batasan akses

**Pekerjaan** (nomor mengikuti daftar Tahap 4 semula)

6. Kunci JWT dari `JWT_SECRET`, minimal 32 karakter. Server menolak menyala tanpa itu. Kunci lama sudah publik dan tidak boleh dipakai lagi.
7. Hapus akun `admin/admin123`. Akun admin hanya dibuat bila `ADMIN_PASSWORD` diisi.
8. Tambah `.env.example` tanpa nilai rahasia.
9. Token WebSocket dikirim sebagai pesan pertama, bukan di alamat.
10. Batasi asal CORS dan WebSocket lewat environment variable.
11. Batasi ukuran body. Username 3 sampai 30 karakter, password minimal 8.
12. Hash bcrypt dihitung sebelum mengambil lock. Sekarang setiap pendaftaran menahan pemrosesan event.
13. Buat respons error dengan encoder JSON, bukan `fmt.Sprintf`.
14. Buang catatan rate limiter untuk IP yang sudah lama diam.

**Selesai jika**

- Semua tes lulus di CI.
- `grep -rn "admin123\|exchange_super_secret" .` hanya menemukan dokumen ini.

---

## Tahap 5: Simpan data ke PostgreSQL

**Tujuan:** akun, saldo, posisi, order aktif, dan riwayat tetap ada setelah server mati.

Tahap ini dibagi dua pull request: **5A** (simpan dan pulihkan data, branch `tahap-5a-database`) dan **5B** (riwayat dari database, candle, dan `/healthz`).

### Keputusan 5A

Daftar ini menggantikan yang berbeda di bawahnya.

1. Setiap perubahan ledger dimasukkan ke antrean tulis selagi memegang lock ledger yang sama, jadi urutan antrean sama dengan urutan perubahan dan potongan di titik mana pun adalah keadaan yang sah. Penulis menyimpan potongan berurutan dalam satu transaksi database, paling lama tiap 50 ms. Satu perintah boleh terbagi ke dua transaksi database.
2. Menyimpan aman diulang: yang disimpan nilai akhir saldo, posisi, dan order, dan transaksi dengan ID yang sudah ada diabaikan.
3. Database memakai CHECK supaya saldo dan jumlah saham tidak minus, dan indeks unik untuk username huruf kecil.
4. ID pengguna dari database, mulai 1001, tidak pernah dipakai ulang. Klaim ID per proses dihapus, jadi login berlaku setelah restart. `ADMIN_PASSWORD` baru mengganti hash lama. Kalau kosong, admin tidak bisa login dan token admin lama ditolak.
5. Order aktif dipasang lagi menurut nomor urut antrean, dengan jumlah terisi utuh. Order yang diubah tetap di belakang antrean. Order MARKET yang terputus dibatalkan. Kuncian dihitung ulang dari order aktif.
6. Harga terakhir tiap saham disimpan, dan harga acuan bot mulai dari situ.
7. Order bot, saldo bot, dan transaksi antar-bot tidak disimpan. Transaksi pengguna dengan bot disimpan, dengan saldo dan posisi milik penggunanya saja.
8. Satu server per database (advisory lock).
9. Kalau database putus, order baru dibalas 503 sampai antrean tersimpan lagi. Pembatalan tetap jalan. Antrean tidak tumbuh tanpa batas.
10. Tes database memakai database sementara. Tanpa `TEST_DATABASE_URL` tes itu dilewati di lokal dan gagal di CI.
11. Docker Compose tanpa Redis dan `schema.sql`, password dari `.env`, menunggu database sehat, port database tidak dibuka.
12. README menjelaskan cara membuat database dan menjalankan server di PowerShell.

### Pembagian pekerjaan

| Butir di bawah | 5A | 5B |
|---|---|---|
| Migrasi, akun, saldo, posisi, order, transaksi, pemulihan (pekerjaan 1, 2) | ya | |
| Database tidak bisa dihubungi, mati normal (pekerjaan 5, 6) | ya | |
| Riwayat dari database dengan pagination (pekerjaan 3) | | ya |
| Candle 1 menit (pekerjaan 4) | | ya |
| `/healthz` dan healthcheck aplikasi (pekerjaan 7) | | ya |
| Semua "Tes wajib", Docker Compose | ya | |

### Keputusan awal

- PostgreSQL dengan `pgx/v5`. Migrasi disimpan di repo, ditanam ke binary dengan `embed`, dan dijalankan saat server menyala lewat `goose`.
- Redis dihapus dari Docker Compose dan README karena tidak dipakai.
- Engine tetap di memori dan tidak menunggu database. Satu goroutine penulis menyimpan perubahan sesuai urutan perubahan saldo.
- Penulis menyimpan per kelompok, paling lama setiap 50 ms. Semua perubahan dari satu perintah masuk transaksi database yang sama. Konsekuensinya: saat server mati mendadak, paling banyak sekitar 50 ms terakhir hilang, tetapi datanya tetap konsisten. Tulis ini di README.
- Pendaftaran akun ditulis langsung dan menunggu database.
- Bot punya baris di tabel `users` dengan tanda `is_bot`, supaya transaksi dengan pengguna bisa disimpan. Order bot, saldo bot, dan transaksi antar-bot tidak disimpan.
- Karena order bot tidak disimpan, hapus foreign key `trades.buyer_order_id` dan `trades.seller_order_id`.
- Dana terkunci dihitung ulang dari order aktif saat menyala, tidak disimpan terpisah.
- ID pengguna tidak pernah dipakai ulang, juga setelah server menyala ulang atau akun dihapus. Pakai identity atau sequence dari database.
- Hapus klaim `boot_id` di token (ditambahkan di tahap 2). Akun sudah tersimpan, jadi token tetap berlaku setelah restart. Pemeriksaan bahwa ID dan username cocok dengan akun yang ada tetap dipertahankan.

**Pekerjaan**

1. Buat `internal/store` dengan interface kecil, supaya tes lain tidak butuh database.
2. Saat menyala: jalankan migrasi, muat pengguna, saldo, dan posisi, pasang kembali order aktif sesuai urutan aslinya, baru nyalakan bot dan terima permintaan. Order STOP ikut dipulihkan.
3. Riwayat order dan transaksi dibaca dari database dengan pagination.
4. Simpan candle 1 menit yang sudah selesai.
5. Kalau database tidak bisa dihubungi saat menyala, server berhenti dengan pesan jelas. Kalau putus saat berjalan, penulis mencoba lagi dan order baru dibalas 503 sampai pulih.
6. Saat dimatikan normal: tolak order baru, hentikan bot, habiskan antrean tulis, baru keluar.
7. Tambah `GET /healthz` yang memeriksa database, dan healthcheck di Docker Compose.

**Tes wajib, dengan PostgreSQL asli di CI**

- Buat akun, beli saham, pasang satu order LIMIT dan satu STOP, matikan server secara normal, nyalakan lagi: saldo, posisi, kedua order, dan riwayat sama persis.
- Skenario yang sama dengan `kill -9` satu detik setelah order terakhir.
- `kill -9` di tengah banyak transaksi: setelah menyala, saldo dan posisi setiap pengguna cocok dengan jumlah transaksinya.
- Dana terkunci setelah menyala sama dengan jumlah order beli yang aktif.
- Migrasi bisa dijalankan dua kali tanpa error.

**Selesai jika**

- Semua tes lulus di CI.
- `docker compose up --build` dari folder bersih langsung berfungsi.

### Keputusan 5B: harga pasar dan pagar harga

Ditambahkan sesudah review PR #8. Pagar 5% dari harga transaksi terakhir bisa dipakai dua akun untuk menghentikan pasar dengan satu lembar.

1. Harga pasar adalah rata-rata harga tertimbang volume dari transaksi 5 menit terakhir. Kalau 5 menit tidak ada transaksi, nilai terakhirnya dipakai. Sesudah menyala ulang dipulihkan dari candle, atau dari harga terakhir kalau tidak ada candle.
2. Pagar 5% dihitung dari harga pasar dan satu arah: pembeli tidak terisi di atas +5%, penjual tidak terisi di bawah -5%. Harga yang menguntungkan pemesan selalu boleh.
3. Pagar berlaku untuk semua order yang mengambil likuiditas, termasuk LIMIT.
4. Order LIMIT baru atau yang diubah dibalas 400 kalau harga belinya di atas +5% atau harga jualnya di bawah -5%. Kuotasi market maker tidak ditolak (tetapi tetap dipagari saat mengambil likuiditas), karena kalau harga pasar menjauh dari harga acuan bot, penolakan itu menghentikan perdagangan selamanya.
5. STOP dengan harga limit tidak diperiksa saat dipasang. Saat terpicu, yang di dalam pagar terisi. Kalau harga limitnya di luar pagar, sisanya dibatalkan.
6. Harga acuan bot hanya mengikuti transaksi yang melibatkan bot.

Batas yang diketahui: harga pasar hanya seberat volume di jendelanya. Kalau bot mati, atau tepat sesudah menyala ulang dari data yang lebih tua dari 5 menit, beberapa transaksi kecil antar-pengguna bisa menggesernya.

---

## Tahap 6A: Ukur kecepatan dan perbarui README

**Pekerjaan**

1. Pisahkan benchmark: satu order masuk tanpa cocok, satu pasangan cocok, dan pembatalan, pada order book berisi 1.000 dan 100.000 order.
2. Ukur latensi p50, p99, dan maksimum di dua titik: di dalam engine, dan dari klien HTTP sampai balasan dengan database aktif.
3. Perbaiki metrik Prometheus:
   - latensi engine tidak pernah dicatat, dan bucket terkecilnya 5 ms, terlalu kasar
   - jumlah koneksi WebSocket selalu mendekati nol, karena dikurangi segera setelah koneksi dibuka
   - jumlah order aktif tidak pernah diisi
4. Tulis ulang README:
   - hapus "latensi ultra-rendah" dan "berkinerja tinggi"
   - tabel hasil ukur beserta CPU, versi Go, tanggal, dan perintah untuk mengulangnya
   - fitur yang benar-benar ada, keterbatasan, dan status Android

**Selesai jika**

- Setiap angka di README bisa diulang dengan perintah yang tertulis di sana.

---

## Tahap 6B: Deploy demo

**Keputusan yang diambil pemilik repo sebelum mulai:** tempat hosting dan nama domain.

Tempatnya harus bisa menjalankan satu proses yang selalu hidup, mendukung WebSocket, dan menyediakan PostgreSQL. Hosting serverless tidak cocok karena order book ada di memori. Jangan menjalankan lebih dari satu instance.

**Pekerjaan**

1. Satu image Docker: build web, tanam hasilnya ke server Go, dan sajikan dari alamat yang sama. Jalankan sebagai pengguna non-root.
2. Buat `docker-compose.prod.yml`: aplikasi, PostgreSQL, dan Caddy untuk HTTPS. Hanya port 80 dan 443 yang terbuka. PostgreSQL, Prometheus, dan Grafana tidak boleh bisa diakses dari internet.
3. `/metrics` tidak boleh terbuka untuk umum.
4. Di belakang proxy, semua pengguna terlihat memakai satu IP. Rate limiter harus membaca IP asli, dan hanya memercayai header dari proxy sendiri. Batas untuk login dan pendaftaran dibuat lebih ketat.
5. Tampilkan keterangan di web: "Simulasi. Bukan uang atau saham sungguhan."
6. Tulis langkah deploy, backup database, dan rollback di `docs/DEPLOY.md`.

**Selesai jika**

- Daftar, login, beli, dan jual berhasil dari HP lewat HTTPS.
- Data tetap ada setelah server di-restart.
- Memasang versi baru tidak menghapus data.
- Tidak ada rahasia di repo atau di dalam image.
