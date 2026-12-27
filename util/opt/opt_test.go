package opt_test

import (
	"strconv"
	"testing"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/stretchr/testify/require"
)

func TestSome(t *testing.T) {
	o := opt.Some(0) // a present zero value is not None
	v, ok := o.Get()
	require.True(t, ok)
	require.True(t, o.IsSome())
	require.Zero(t, v)
	require.Equal(t, 0, o.Or(5))
	require.Equal(t, opt.Some("0"), o.Map(strconv.Itoa))
	require.Equal(t, "some 0", o.Match(
		func() string { t.Error("none called"); return "" },
		func(v int) string { return "some " + strconv.Itoa(v) },
	))
	calls := 0
	o.IfSome(func(int) { calls++ })
	require.Equal(t, 1, calls)

	p := o.AsPtr()
	require.NotNil(t, p)
	*p = 7
	require.Equal(t, opt.Some(0), o, "AsPtr points to a copy")
}

func TestNone(t *testing.T) {
	var o opt.Option[int]
	require.Equal(t, opt.None[int](), o)
	_, ok := o.Get()
	require.False(t, ok)
	require.False(t, o.IsSome())
	require.Equal(t, 5, o.Or(5))
	require.Nil(t, o.AsPtr())
	require.Equal(t, opt.None[string](), o.Map(func(int) string { t.Error("Map called f"); return "" }))
	o.IfSome(func(int) { t.Error("IfSome called f") })
	require.Equal(t, "none", o.Match(
		func() string { return "none" },
		func(int) string { t.Error("some called"); return "" },
	))
}

func TestMapErr(t *testing.T) {
	v, err := opt.Some("3").MapErr(strconv.Atoi)
	require.NoError(t, err)
	require.Equal(t, opt.Some(3), v)

	v, err = opt.Some("x").MapErr(strconv.Atoi)
	require.ErrorIs(t, err, strconv.ErrSyntax)
	require.Equal(t, opt.None[int](), v)

	v, err = opt.None[string]().MapErr(func(string) (int, error) { t.Error("MapErr called f"); return 0, nil })
	require.NoError(t, err)
	require.Equal(t, opt.None[int](), v)
}

func TestFrom(t *testing.T) {
	require.Equal(t, opt.Some(3), opt.FromErr(strconv.Atoi("3")))
	// ParseInt returns the largest value along with its range error
	require.Equal(t, opt.None[int64](), opt.FromErr(strconv.ParseInt("999", 10, 8)))
	require.Equal(t, opt.Some(3), opt.FromOK(3, true))
	require.Equal(t, opt.None[int](), opt.FromOK(3, false))
}
