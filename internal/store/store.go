// Package store menyimpan akun dan ledger ke PostgreSQL. Engine tetap di memori
// dan tidak menunggu database; lihat Writer.
//
// Satu koneksi khusus memegang advisory lock selama server hidup dan dipakai
// untuk semua penulisan ledger. Server kedua ditolak, dan transaksi terakhir
// server yang dibunuh pasti sudah selesai sebelum penggantinya memuat data.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrLocked = errors.New("database ini sedang dipakai server lain; hanya satu server per database")
	// ErrStale: server lain sempat menulis, jadi keadaan di memori sudah basi.
	ErrStale = errors.New("server lain sudah memakai database ini sesudah server ini menyala")
)

const (
	lockKey        = 0x53544F434B455843 // "STOCKEXC"
	connectTimeout = 5 * time.Second
	// lockWait memberi waktu database melepas lock server yang baru saja mati.
	lockWait = 3 * time.Second
)

type Store struct {
	pool   *pgxpool.Pool
	config *pgx.ConnConfig
	// conn memegang advisory lock. Sesudah Open hanya dipakai goroutine Writer.
	conn  *pgx.Conn
	epoch int64
}

// Open menyambung, mengambil lock, dan menjalankan migrasi. Pesan error tidak
// memuat alamat database.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL tidak bisa dibaca; contoh: postgres://postgres@localhost:5432/exchange?sslmode=disable")
	}
	poolConfig.ConnConfig.ConnectTimeout = connectTimeout

	lockConfig := poolConfig.ConnConfig.Copy()
	// Supaya database cepat melepas lock bila jaringan ke server ini putus.
	lockConfig.RuntimeParams["tcp_keepalives_idle"] = "10"
	lockConfig.RuntimeParams["tcp_keepalives_interval"] = "5"
	lockConfig.RuntimeParams["tcp_keepalives_count"] = "3"

	s := &Store{config: lockConfig}
	deadline := time.Now().Add(lockWait)
	for {
		s.conn, err = lockedConn(ctx, lockConfig)
		if !errors.Is(err, ErrLocked) || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if errors.Is(err, ErrLocked) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("database tidak bisa dihubungi: %s", Describe(err))
	}

	if err := migrate(ctx, lockConfig); err != nil {
		s.conn.Close(ctx)
		return nil, fmt.Errorf("migrasi database gagal: %s", Describe(err))
	}
	err = s.conn.QueryRow(ctx, `UPDATE server_epoch SET epoch = epoch + 1 RETURNING epoch`).Scan(&s.epoch)
	if err == nil {
		s.pool, err = pgxpool.NewWithConfig(ctx, poolConfig)
	}
	if err != nil {
		s.conn.Close(ctx)
		return nil, fmt.Errorf("database tidak bisa disiapkan: %s", Describe(err))
	}
	return s, nil
}

// Close melepas lock.
func (s *Store) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	s.pool.Close()
	if s.conn != nil {
		s.conn.Close(ctx)
	}
}

func lockedConn(ctx context.Context, config *pgx.ConnConfig) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, int64(lockKey)).Scan(&locked); err != nil {
		conn.Close(ctx)
		return nil, err
	}
	if !locked {
		conn.Close(ctx)
		return nil, ErrLocked
	}
	return conn, nil
}

func migrate(ctx context.Context, config *pgx.ConnConfig) error {
	db := stdlib.OpenDB(*config)
	defer db.Close()
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

// Describe meringkas error database tanpa alamat, nama pengguna, atau password.
func Describe(err error) string {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, ErrStale), errors.Is(err, ErrLocked):
		return err.Error()
	case errors.As(err, &pgErr):
		hint := map[string]string{"28P01": "password salah", "28000": "login ditolak", "3D000": "database belum dibuat"}[pgErr.Code]
		if hint == "" {
			hint = pgErr.ConstraintName
		}
		return fmt.Sprintf("PostgreSQL menolak (SQLSTATE %s %s)", pgErr.Code, hint)
	case errors.Is(err, context.DeadlineExceeded):
		return "waktu habis"
	default:
		return "koneksi gagal atau terputus"
	}
}

// ----------------------------------------------------------------------------
// Akun
// ----------------------------------------------------------------------------

const uniqueViolation = "23505"

// CreateUser menulis akun baru dan menunggu database.
func (s *Store) CreateUser(ctx context.Context, username, passwordHash string, balanceCents int64) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (username, password_hash, balance_cents) VALUES ($1, $2, $3) RETURNING id`,
		username, passwordHash, balanceCents).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return 0, model.ErrUsernameTaken
	}
	return id, err
}

// FindUser mencari akun pengguna biasa tanpa membedakan huruf besar.
func (s *Store) FindUser(ctx context.Context, username string) (model.User, error) {
	var u model.User
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, password_hash, balance_cents FROM users
		 WHERE lower(username) = lower($1) AND NOT is_bot AND NOT is_admin`, username).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.BalanceCents)
	return u, err
}

// SyncSystemUsers menyiapkan baris bot (supaya transaksinya dengan pengguna bisa
// disimpan) dan admin. Password admin yang baru mengganti hash lama; hash kosong
// berarti admin tidak bisa login. admin.ID tanpa baris dan tanpa hash dilewati.
func (s *Store) SyncSystemUsers(ctx context.Context, bots []model.User, admin model.User) error {
	for _, bot := range bots {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO users (id, username, balance_cents, is_bot) VALUES ($1, $2, 0, TRUE) ON CONFLICT (id) DO NOTHING`,
			bot.ID, bot.Username); err != nil {
			return err
		}
	}
	if admin.PasswordHash == "" {
		_, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = '' WHERE id = $1 AND is_admin`, admin.ID)
		return err
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO users (id, username, password_hash, balance_cents, is_admin) VALUES ($1, $2, $3, $4, TRUE)
		 ON CONFLICT (id) DO UPDATE SET password_hash = EXCLUDED.password_hash`,
		admin.ID, admin.Username, admin.PasswordHash, admin.BalanceCents)
	return err
}
