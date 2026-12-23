package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// A rollback starts an older build on a database that a newer one has migrated.
func TestRunMigrationsOnANewerDatabase(t *testing.T) {
	base := os.Getenv("TEST_DB_URL")
	if base == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("katana_migrate_%d", os.Getpid())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name

	if err := RunMigrations(u.String()); err != nil {
		t.Fatalf("an empty database: %v", err)
	}
	if err := RunMigrations(u.String()); err != nil {
		t.Fatalf("one that is up to date: %v", err)
	}
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	set := func(version int, dirty bool) {
		t.Helper()
		if _, err := conn.Exec(ctx, "UPDATE schema_migrations SET version = $1, dirty = $2", version, dirty); err != nil {
			t.Fatal(err)
		}
	}
	set(999, false)
	if err := RunMigrations(u.String()); err != nil {
		t.Fatalf("one from a newer build: %v", err)
	}
	var version int
	if err := conn.QueryRow(ctx, "SELECT version FROM schema_migrations").Scan(&version); err != nil || version != 999 {
		t.Fatalf("version %d, %v: want it left at 999", version, err)
	}
	set(999, true) // the newer build's migration failed half way
	if err := RunMigrations(u.String()); err == nil {
		t.Fatal("started on a half-migrated database")
	}
}
