package db

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"gitlab.com/nauri/katana-id/server/internal/db/generated"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func Connect(ctx context.Context, connString string) (*gendb.Queries, *pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, connString)
	if err != nil {
		return nil, nil, err
	}

	queries := gendb.New(pool)

	slog.Info("database pool ready")

	return queries, pool, nil
}

// RunMigrations brings the database up to this build. One that is already past
// it stays as it is: a newer build was here, and this one is a rollback, or runs
// beside it. So a migration must leave the build before it working.
func RunMigrations(dbURL string) error {
	files, err := iofs.New(migrationsFS, "migrations")
	if err != nil {
		return err
	}

	m, err := migrate.NewWithSourceInstance("iofs", files, dbURL)
	if err != nil {
		return err
	}

	defer m.Close()

	newest, err := newestMigration(files)
	if err != nil {
		return err
	}
	if at, dirty, err := m.Version(); err == nil && !dirty && at > newest {
		slog.Warn("the database is ahead of this build", "database", at, "build", newest)
		return nil
	}

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}

	slog.Info("migrations done")

	return nil
}

func newestMigration(d source.Driver) (uint, error) {
	v, err := d.First()
	for err == nil {
		var next uint
		if next, err = d.Next(v); err == nil {
			v = next
		}
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	return v, nil
}
