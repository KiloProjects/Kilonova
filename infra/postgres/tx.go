package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Reader is the connection a repository method takes when it only reads: the pool, a single
// connection or a transaction. It shows intent, but does not prove it, because Query can run
// INSERT ... RETURNING. A method that writes that way must take a Writer.
type Reader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Writer is the connection a repository method takes when it writes. It cannot begin a transaction:
// services do that, with ReadWrite.
type Writer interface {
	Reader
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	CopyFrom(ctx context.Context, table pgx.Identifier, columns []string, src pgx.CopyFromSource) (int64, error)
}

var (
	_ Writer = (*pgxpool.Pool)(nil)
	_ Writer = (*pgx.Conn)(nil)
	_ Writer = (pgx.Tx)(nil)
)

// ReadWrite runs fn in a transaction, which is committed if fn returns a nil error and rolled back
// if it returns an error or panics. fn receives ctx and req, and its response is returned only
// after the commit; on any error the response is the zero value.
//
// fn runs once and must use only tx: the pool is another connection, outside the transaction.
// Side effects such as cache drops or mail belong after ReadWrite returns.
func (db *DB) ReadWrite[Req, Resp any](ctx context.Context, req Req, fn func(ctx context.Context, tx Writer, req Req) (Resp, error)) (Resp, error) {
	return inTx(ctx, db, pgx.TxOptions{}, func(tx pgx.Tx) (Resp, error) { return fn(ctx, tx, req) })
}

// ReadWriteExec is ReadWrite for a unit of work that has no response.
func (db *DB) ReadWriteExec[Req any](ctx context.Context, req Req, fn func(ctx context.Context, tx Writer, req Req) error) error {
	_, err := db.ReadWrite(ctx, req, func(ctx context.Context, tx Writer, req Req) (struct{}, error) {
		return struct{}{}, fn(ctx, tx, req)
	})
	return err
}

// ReadOnly runs fn in a transaction where all queries see the database as of the first one, and
// where Postgres rejects writes. Otherwise it works as ReadWrite does.
func (db *DB) ReadOnly[Req, Resp any](ctx context.Context, req Req, fn func(ctx context.Context, tx Reader, req Req) (Resp, error)) (Resp, error) {
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return inTx(ctx, db, opts, func(tx pgx.Tx) (Resp, error) { return fn(ctx, readOnlyTx{tx}, req) })
}

func inTx[Resp any](ctx context.Context, db *DB, opts pgx.TxOptions, fn func(tx pgx.Tx) (Resp, error)) (Resp, error) {
	var resp Resp
	err := pgx.BeginTxFunc(ctx, db.conn, opts, func(tx pgx.Tx) (err error) {
		resp, err = fn(tx)
		return err
	})
	if err != nil {
		// Also when the commit is what failed: the response describes changes that were not kept.
		var zero Resp
		return zero, err
	}
	return resp, nil
}

// readOnlyTx hides the other methods of the transaction, also from type assertions.
type readOnlyTx struct{ tx pgx.Tx }

func (r readOnlyTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return r.tx.Query(ctx, sql, args...)
}

func (r readOnlyTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return r.tx.QueryRow(ctx, sql, args...)
}
