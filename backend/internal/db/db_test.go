package db

import (
	"path/filepath"
	"testing"
)

func TestOpenMigratesOnceAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "platform.db")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil || n == 0 {
		t.Fatalf("migrations not recorded: n=%d err=%v", n, err)
	}
	if _, err := db.Exec(`INSERT INTO apps (name, clone_url, branch, subdomain, domain, status, created_at, updated_at)
		VALUES ('a','u','main','a','a.x','live',1,1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// Reopening must not re-run migrations (which would fail on CREATE TABLE).
	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT COUNT(*) FROM apps`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("data not persisted: n=%d err=%v", n, err)
	}
}
