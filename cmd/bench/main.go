// Perintah bench mengulang pengukuran di README. Jalankan dari akar repo:
//
//	go run ./cmd/bench engine    latensi engine pada book 1.000 dan 100.000 order
//	go run ./cmd/bench overhead  tambahan latensi karena pencatatan metrik
//	go run ./cmd/bench http      latensi dari klien HTTP sampai balasan
//
// "http" perlu TEST_DATABASE_URL, alamat PostgreSQL yang boleh membuat database.
// Database sementara dibuat dan dihapus sendiri; DATABASE_URL tidak pernah
// dibaca.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		log.Fatal("pakai: go run ./cmd/bench engine|overhead|http")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	describe()
	var err error
	switch os.Args[1] {
	case "engine":
		err = goBench(ctx, "BenchmarkLatency", "20000x", os.Args[2:])
	case "overhead":
		err = goBench(ctx, "BenchmarkMetricOverhead", "50000x", os.Args[2:])
	case "http":
		err = benchHTTP(ctx, os.Args[2:])
	default:
		err = fmt.Errorf("perintah tidak dikenal: %s", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}

// describe mencetak versi yang menentukan angka.
func describe() {
	commit := "tidak diketahui"
	if out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output(); err == nil {
		commit = strings.TrimSpace(string(out))
		if status, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output(); err == nil && len(status) > 0 {
			commit += " (ada perubahan belum di-commit)"
		}
	}
	fmt.Printf("commit %s, %s, %s/%s, %d thread\n", commit, runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
}

// goBench menjalankan benchmark engine. Argumen tambahan diteruskan ke go test,
// misalnya -count=5.
func goBench(ctx context.Context, name, iterations string, extra []string) error {
	args := append([]string{"test", "-run=NONE", "-bench=" + name, "-benchtime=" + iterations, "-timeout=0"}, extra...)
	cmd := exec.CommandContext(ctx, "go", append(args, "./internal/matching")...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
