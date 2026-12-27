package postgres

import (
	"context"
	"errors"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/jackc/pgx/v5"
)

// Optional turns the result of reading one row into an Option: no row is None, and any other
// error is returned. It takes the call itself: Optional(pgx.CollectOneRow(rows, scan)).
func Optional[T any](v T, err error) (opt.Option[T], error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return opt.None[T](), nil
	}
	return opt.FromErr(v, err), err
}

type SquirrelQuery interface {
	ToSql() (string, []any, error)
}

func (db *DB) Query(ctx context.Context, qb SquirrelQuery) (pgx.Rows, error) {
	sql, args, err := qb.ToSql()
	if err != nil {
		return nil, err
	}
	return db.conn.Query(ctx, sql, args...)
}

func (db *DB) QueryRow(ctx context.Context, qb SquirrelQuery) pgx.Row {
	sql, args, err := qb.ToSql()
	if err != nil {
		panic("invalid squirrel query: " + err.Error())
	}
	return db.conn.QueryRow(ctx, sql, args...)
}
