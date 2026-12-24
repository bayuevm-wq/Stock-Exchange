# Stock-Exchange

Simulator bursa saham: backend Go (matching engine in-memory, REST, WebSocket), web React/Vite, aplikasi Android.
Rencana kerja ada di `docs/RENCANA.md`. Kerjakan hanya tahap yang diminta.

## Perintah

Backend, dari root repo:

- Format: `gofmt -l .` (tidak boleh ada keluaran)
- Cek: `go vet ./...`
- Tes: `go test ./...`. Tes database butuh `TEST_DATABASE_URL`; tanpa itu dilewati.
- Tes data race: `go test -race ./...`. Butuh compiler C; di Windows sering gagal karena itu. Kalau gagal karena compiler, laporkan dan andalkan CI.
- Jalankan: `go run ./cmd/exchange` (port 8080). Wajib `JWT_SECRET` (minimal 32 karakter acak) dan `DATABASE_URL`, kalau tidak server menolak menyala. Di PowerShell:
  `$b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); $env:JWT_SECRET = [Convert]::ToBase64String($b)`
- Simulasi pasar lebih lama: `SIM_DAYS=5 SIM_SEED=1 go test -count=1 -timeout 0 -run '^TestBotsSurviveADay$' -v ./internal/simulation`

Frontend, dari `frontend/`:

- `npm ci`, `npm run build`, `npm run lint`, `npm run dev` (port 5173)

## Peta kode

- `cmd/exchange/main.go`: merangkai semua komponen
- `internal/matching`: satu goroutine per saham, menerima perintah lewat channel
- `internal/book`: order book (AVL tree + FIFO per harga)
- `internal/risk`: saldo, posisi, cek sebelum order
- `internal/store`: migrasi, pemuatan, dan antrean tulis PostgreSQL
- `internal/config`: pengaturan dari environment variable, menolak yang tidak aman
- `internal/api`: handler HTTP, JWT, rate limit
- `internal/websocket`: siaran ke klien
- `internal/simulation`: bot pasar
- `frontend/src/hooks/useWebSocket.ts`, `frontend/src/store/useTradingStore.ts`: aliran data di web

## Aturan

- Order book hanya boleh diubah dari goroutine engine-nya.
- Data yang keluar dari engine lewat event harus salinan, bukan pointer ke objek yang masih diubah engine.
- Event yang memengaruhi saldo atau posisi tidak boleh dibuang. Hanya siaran WebSocket yang boleh.
- Tidak ada angka buatan di tampilan. Kalau data belum ada, tulis "Belum ada data".
- Rahasia hanya dari environment variable. Jangan menulisnya di kode, log, tes, atau README.
- Setiap perbaikan bug disertai tes yang gagal sebelum perbaikan dan lulus sesudahnya.
- Jangan melemahkan, melewati, atau menghapus tes supaya CI hijau.
- README hanya memuat hal yang sudah berjalan dan angka yang sudah diukur.

## Git

- Satu branch dan satu pull request per tahap. Jangan push ke `main`, jangan merge sendiri, jangan force push.
- Commit kecil dengan pesan yang menjelaskan alasannya.
- Isi pull request: apa yang berubah, cara mengujinya, keluaran tes, dan apa yang belum selesai.
- Temuan di luar tahap ditulis di pull request, tidak langsung dikerjakan.
