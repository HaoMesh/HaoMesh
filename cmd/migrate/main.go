package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"

	"nodehub/internal/config"
)

func main() {
	direction := flag.String("direction", "up", "up | down | version | force")
	steps := flag.Int("steps", 1, "number of migrations to roll back when direction=down")
	version := flag.Int("version", -1, "target version when direction=force (schema must already match)")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fatal(err)
	}
	m, err := migrate.New("file://migrations", cfg.DatabaseURL)
	if err != nil {
		fatal(fmt.Errorf("create migrator: %w", err))
	}
	defer func() {
		_, _ = m.Close()
	}()

	switch *direction {
	case "up":
		err = m.Up()
	case "down":
		if *steps < 1 {
			fatal(errors.New("steps must be >= 1"))
		}
		err = m.Steps(-*steps)
	case "version":
		current, dirty, verr := m.Version()
		if errors.Is(verr, migrate.ErrNilVersion) {
			fmt.Println("no migrations applied")
			return
		}
		if verr != nil {
			fatal(verr)
		}
		fmt.Printf("version=%d dirty=%t\n", current, dirty)
		return
	case "force":
		if *version < 0 {
			fatal(errors.New("version must be >= 0 when direction=force"))
		}
		err = m.Force(*version)
	default:
		fatal(fmt.Errorf("unknown direction %q", *direction))
	}

	if errors.Is(err, migrate.ErrNoChange) {
		fmt.Println("no change")
		return
	}
	if err != nil {
		fatal(err)
	}
	fmt.Println("ok")
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
	os.Exit(1)
}
