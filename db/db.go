package db

import (
	"context"
	"fmt"

	"github.com/KiloProjects/kilonova/domain/user/userpg"
	"github.com/KiloProjects/kilonova/infra/postgres"
	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	conn     *pgxpool.Pool
	userRepo *userpg.Repository
}

// Deprecated: It's just a placeholder for old behavior
func Get[T any](conn postgres.Reader, ctx context.Context, dest *T, query string, args ...any) error {
	rows, _ := conn.Query(ctx, query, args...)
	val, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[T])
	if err != nil {
		return err
	}
	*dest = val
	return nil
}

// Deprecated: use postgres.CollectPtr
func Select[T any](conn postgres.Reader, ctx context.Context, dest *[]*T, query string, args ...any) error {
	vals, err := postgres.CollectPtr[T](ctx, conn, query, args...)
	if err != nil {
		return err
	}
	*dest = vals
	return nil
}

func NewPSQL(conn *postgres.DB) *DB {
	return &DB{conn.Pool(), userpg.NewRepository(conn)}
}

func FormatLimitOffset(limit int, offset int) string {
	if limit > 0 && offset > 0 {
		return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset)
	}

	if limit > 0 {
		return fmt.Sprintf("LIMIT %d", limit)
	}

	if offset > 0 {
		return fmt.Sprintf("OFFSET %d", offset)
	}

	return ""
}

func toSingular[T1, T2 any](ctx context.Context, filter T1, f func(ctx context.Context, filter T1) ([]*T2, error)) (opt.Option[T2], error) {
	many, err := f(ctx, filter)
	if err != nil || len(many) == 0 {
		return opt.None[T2](), err
	}
	return opt.Some(*many[0]), nil
}

// convertRow applies a conversion that runs queries of its own, and so may fail, to a looked-up row.
func convertRow[R, T any](ctx context.Context, row opt.Option[R], err error, convert func(context.Context, *R) (*T, error)) (opt.Option[T], error) {
	if err != nil {
		return opt.None[T](), err
	}
	return row.MapErr(func(r R) (T, error) {
		v, err := convert(ctx, &r)
		if err != nil {
			var zero T
			return zero, err
		}
		return *v, nil
	})
}
