package postgres_test

import (
	"net/netip"
	"testing"
	"time"
	"uuid"

	"github.com/KiloProjects/kilonova/internal/testdb"
	"github.com/KiloProjects/kilonova/util/opt"
	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

type mood string

type optionRow struct {
	ID      int                         `db:"id"`
	Num     opt.Option[int]             `db:"num"`
	Text    opt.Option[string]          `db:"txt"`
	Mood    opt.Option[mood]            `db:"mood"`
	Bool    opt.Option[bool]            `db:"bool"`
	Time    opt.Option[time.Time]       `db:"time"`
	Decimal opt.Option[decimal.Decimal] `db:"dec"`
	UUID    opt.Option[uuid.UUID]       `db:"uuid"`
	IP      opt.Option[netip.Addr]      `db:"ip"`
	List    opt.Option[[]int]           `db:"list"`
	JSON    opt.Option[map[string]int]  `db:"-"`
}

func TestOptionColumns(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Open(t, "kn_postgres_option", 1).Pool()
	_, err := pool.Exec(ctx, `CREATE TYPE mood AS ENUM ('good', 'bad');
		CREATE TABLE things (id int, num bigint, txt text, mood mood, bool boolean, time timestamptz, dec numeric, uuid uuid, ip inet, list int[], json jsonb)`)
	require.NoError(t, err)

	full := optionRow{
		ID: 1, Num: opt.Some(0), Text: opt.Some(""), Mood: opt.Some(mood("bad")), Bool: opt.Some(false),
		Time: opt.Some(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), Decimal: opt.Some(decimal.RequireFromString("1.50")),
		UUID: opt.Some(uuid.NewV7()), IP: opt.Some(netip.MustParseAddr("1.2.3.4")), List: opt.Some([]int{1, 2}),
		JSON: opt.Some(map[string]int{"a": 1}),
	}
	empty := optionRow{ID: 2}
	for _, r := range []optionRow{full, empty} {
		_, err := pool.Exec(ctx, "INSERT INTO things VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)",
			r.ID, r.Num, r.Text, r.Mood, r.Bool, r.Time, r.Decimal, r.UUID, r.IP, r.List, r.JSON)
		require.NoError(t, err)
	}
	var nulls int
	require.NoError(t, pool.QueryRow(ctx, "SELECT num_nulls(num, txt, mood, bool, time, dec, uuid, ip, list, json) FROM things WHERE id = 2").Scan(&nulls))
	require.Equal(t, 10, nulls, "None is SQL NULL, also in a jsonb column")

	rows, _ := pool.Query(ctx, "SELECT id, num, txt, mood, bool, time, dec, uuid, ip, list FROM things ORDER BY id")
	got, err := pgx.CollectRows(rows, pgx.RowToStructByName[optionRow])
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, empty, got[1])
	// Compared by value: the time zone and the decimal's representation may differ
	utc := func(v time.Time) time.Time { return v.UTC() }
	require.Equal(t, full.Time, got[0].Time.Map(utc))
	require.Equal(t, full.Decimal.Map(decimal.Decimal.String), got[0].Decimal.Map(decimal.Decimal.String))
	got[0].Time, got[0].Decimal, got[0].JSON = full.Time, full.Decimal, full.JSON
	require.Equal(t, full, got[0])

	// pgx's JSON codec comes before the hook that Option uses, and it refuses NULL.
	var doc opt.Option[map[string]int]
	require.NoError(t, pool.QueryRow(ctx, "SELECT json FROM things WHERE id = 1").Scan(&doc))
	require.Equal(t, full.JSON, doc)
	require.ErrorContains(t, pool.QueryRow(ctx, "SELECT json FROM things WHERE id = 2").Scan(&doc), "cannot scan NULL")

	// A NULL clears an Option that already has a value.
	num := opt.Some(5)
	require.NoError(t, pool.QueryRow(ctx, "SELECT num FROM things WHERE id = 2").Scan(&num))
	require.Equal(t, opt.None[int](), num)
	var small opt.Option[int8]
	require.Error(t, pool.QueryRow(ctx, "SELECT 1000").Scan(&small))
	require.Equal(t, opt.None[int8](), small)

	query, args, err := sq.Eq{"num": opt.None[int](), "txt": opt.Some("x")}.ToSql()
	require.NoError(t, err)
	require.Equal(t, "num IS NULL AND txt = ?", query)
	require.Len(t, args, 1)
	_, err = pool.CopyFrom(ctx, pgx.Identifier{"things"}, []string{"id", "num"}, pgx.CopyFromRows([][]any{{3, opt.Some(9)}, {4, opt.None[int]()}}))
	require.NoError(t, err)
	require.NoError(t, pool.QueryRow(ctx, "SELECT num FROM things WHERE id = 3").Scan(&num))
	require.Equal(t, opt.Some(9), num)
}
