package postgres

import (
	"context"
	"errors"
	"iter"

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

// Collect reads every row of a query into a struct per row. Columns and fields are matched by
// name, and one without the other is an error. No rows is an empty slice, never pgx.ErrNoRows.
func Collect[T any](ctx context.Context, r Reader, query string, args ...any) ([]T, error) {
	rows, _ := r.Query(ctx, query, args...)
	return pgx.CollectRows(rows, pgx.RowToStructByName[T])
}

// CollectPtr is Collect for code that passes its rows around as pointers.
func CollectPtr[T any](ctx context.Context, r Reader, query string, args ...any) ([]*T, error) {
	rows, _ := r.Query(ctx, query, args...)
	return pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[T])
}

// Stream is Collect one row at a time; it ends at the first error. The query runs when the loop
// starts, and in a transaction nothing else can run on r until the loop ends.
func Stream[T any](ctx context.Context, r Reader, query string) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		rows, _ := r.Query(ctx, query)
		defer rows.Close()
		for rows.Next() {
			v, err := pgx.RowToStructByName[T](rows)
			if !yield(v, err) || err != nil {
				return
			}
		}
		if err := rows.Err(); err != nil {
			var zero T
			yield(zero, err)
		}
	}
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
