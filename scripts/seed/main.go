package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"gal-launcher-v2/internal/storage"
)

func main() {
	fixture := flag.String("fixture", "", "path to legacy games.json fixture")
	userData := flag.String("userdata", "", "target isolated v2 userData directory")
	flag.Parse()

	if *fixture == "" || *userData == "" {
		fmt.Fprintln(os.Stderr, "usage: seed -fixture <games.json> -userdata <dir>")
		os.Exit(2)
	}

	raw, err := os.ReadFile(*fixture)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read fixture: %v\n", err)
		os.Exit(1)
	}

	tmpLegacy, err := os.MkdirTemp("", "gal-legacy-seed-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "mkdtemp: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpLegacy)

	legacyLib := filepath.Join(tmpLegacy, "library")
	if err := os.MkdirAll(legacyLib, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir legacy: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(legacyLib, "games.json"), raw, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write legacy copy: %v\n", err)
		os.Exit(1)
	}

	dbPath := filepath.Join(*userData, "library", "library.db")
	repo, err := storage.Open(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open db: %v\n", err)
		os.Exit(1)
	}
	defer repo.Close()

	report, err := repo.ImportLegacyUserData(context.Background(), tmpLegacy)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import legacy: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("seeded games=%d shelves=%d totalPlay=%d parity=%v\n",
		report.GamesImported, report.BookshelvesCount, report.TotalPlaySeconds, report.ParityVerified)
}
