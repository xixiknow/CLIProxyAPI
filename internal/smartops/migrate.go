package smartops

import (
	"context"
	_ "embed"
	"errors"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/001.sql
var initial string

//go:embed migrations/002.sql
var budgets string

var migrations = []string{initial, budgets}

func database(ctx context.Context) (*pgxpool.Pool, error) {
	url := os.Getenv("CPA_SMARTOPS_DATABASE_URL")
	if url == "" {
		return nil, errors.New("missing dedicated DSN")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.MaxConns = 12
	return pgxpool.NewWithConfig(ctx, cfg)
}

func Migrate(ctx context.Context) error {
	db, err := database(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(45310461); CREATE TABLE IF NOT EXISTS ops_schema_migrations(version integer PRIMARY KEY, applied_at timestamptz DEFAULT now())`); err != nil {
			return err
		}
		var version int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(version),0) FROM ops_schema_migrations`).Scan(&version); err != nil {
			return err
		}
		if version < 0 || version > len(migrations) {
			return errors.New("incompatible schema")
		}
		for i := version; i < len(migrations); i++ {
			if _, err := tx.Exec(ctx, migrations[i]); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ops_schema_migrations(version) VALUES($1)`, i+1); err != nil {
				return err
			}
		}
		return nil
	})
}
