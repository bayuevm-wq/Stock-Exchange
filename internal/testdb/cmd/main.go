// Perintah ini membuat atau menghapus database sementara untuk tes E2E.
//
//	go run ./internal/testdb/cmd create  mencetak alamat database baru
//	go run ./internal/testdb/cmd drop    menghapus database di DATABASE_URL
package main

import (
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/antigravity/exchange/internal/testdb"
)

func main() {
	if err := run(os.Args[1:], os.Getenv("TEST_DATABASE_URL")); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, admin string) error {
	switch {
	case admin == "":
		return errors.New("TEST_DATABASE_URL belum diisi")
	case len(args) == 1 && args[0] == "create":
		database, _, err := testdb.Create(admin)
		if err != nil {
			return err
		}
		fmt.Print(database)
		return nil
	case len(args) == 1 && args[0] == "drop":
		// Lewat environment, supaya alamatnya tidak muncul di daftar proses
		// atau di pesan error pemanggil.
		return testdb.Drop(admin, os.Getenv("DATABASE_URL"))
	}
	return errors.New("pakai: create | drop")
}
