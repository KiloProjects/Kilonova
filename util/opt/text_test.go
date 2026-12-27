package opt_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/gorilla/schema"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// The decoders of the legacy API and of the pages need no setup for Option.
func TestForm(t *testing.T) {
	type status string
	type form struct {
		Num     opt.Option[int]             `json:"num"`
		Small   opt.Option[int8]            `json:"small"`
		Uint    opt.Option[uint]            `json:"uint"`
		Float   opt.Option[float64]         `json:"float"`
		Text    opt.Option[string]          `json:"text"`
		Status  opt.Option[status]          `json:"status"`
		Bool    opt.Option[bool]            `json:"bool"`
		Time    opt.Option[time.Time]       `json:"time"`
		Decimal opt.Option[decimal.Decimal] `json:"decimal"`
		List    opt.Option[[]int]           `json:"list"`
	}
	dec := schema.NewDecoder()
	dec.SetAliasTag("json")
	decode := func(query string) (f form, err error) {
		t.Helper()
		values, err := url.ParseQuery(query)
		require.NoError(t, err)
		return f, dec.Decode(&f, values)
	}

	f, err := decode("num=0&small=-5&uint=7&float=1.5&text=a+b&status=done&bool=false&time=2026-01-02T03:04:05Z&decimal=2.5")
	require.NoError(t, err)
	require.Equal(t, form{
		Num: opt.Some(0), Small: opt.Some(int8(-5)), Uint: opt.Some(uint(7)), Float: opt.Some(1.5),
		Text: opt.Some("a b"), Status: opt.Some(status("done")), Bool: opt.Some(false),
		Time: opt.Some(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), Decimal: opt.Some(decimal.RequireFromString("2.5")),
	}, f)

	for _, query := range []string{"", "num=&text=&bool=&time=&list="} {
		f, err = decode(query)
		require.NoError(t, err)
		require.Equal(t, form{}, f)
	}
	f, err = decode("num=1&num=2")
	require.NoError(t, err)
	require.Equal(t, opt.Some(2), f.Num, "the last value wins, as for other fields")

	for _, query := range []string{"num=x", "num=1.5", "num=null", "small=300", "uint=-1", "float=x", "bool=maybe", "bool=on", "time=x", "decimal=x", "list=1"} {
		f, err = decode(query)
		require.Error(t, err, query)
		require.Equal(t, form{}, f, query)
	}
}
