package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func main() {
	// Default points to the SQL files embedded inside the Go module
	// (internal/migrations/sql). The same files are also //go:embed'd into
	// the backend binary, so the explicit CLI and the auto-boot runner
	// always operate on the same version of the schema.
	dir := flag.String("dir", "internal/migrations/sql", "migrations directory")
	cmd := flag.String("cmd", "up", "up | down | version")
	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "Postgres DSN")
	flag.Parse()

	if *dsn == "" {
		*dsn = fmt.Sprintf(
			"postgres://%s:%s@%s:%s/%s?sslmode=disable",
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_HOST"),
			os.Getenv("DB_PORT"),
			os.Getenv("DB_NAME"),
		)
	}

	m, err := migrate.New(fmt.Sprintf("file://%s", *dir), *dsn)
	if err != nil {
		log.Fatal(err)
	}
	switch *cmd {
	case "up":
		err = m.Up()
	case "down":
		err = m.Down()
	case "version":
		v, dirty, _ := m.Version()
		fmt.Printf("version=%d dirty=%v\n", v, dirty)
		return
	}
	if err != nil && err != migrate.ErrNoChange {
		log.Fatal(err)
	}
	fmt.Println("OK")
}
