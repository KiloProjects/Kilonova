package opt_test

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

type inner struct {
	Name string `json:"name"`
}

type document struct {
	Num     opt.Option[int]             `json:"num"`
	Text    opt.Option[string]          `json:"text"`
	Struct  opt.Option[inner]           `json:"struct"`
	List    opt.Option[[]int]           `json:"list"`
	Time    opt.Option[time.Time]       `json:"time"`
	Decimal opt.Option[decimal.Decimal] `json:"decimal"`
	Omitted opt.Option[int]             `json:"omitted,omitzero"`
}

// The codebase uses encoding/json, so both versions must behave the same.
func TestJSON(t *testing.T) {
	for name, codec := range map[string]struct {
		marshal   func(any) ([]byte, error)
		unmarshal func([]byte, any) error
	}{
		"v1": {json.Marshal, json.Unmarshal},
		"v2": {func(v any) ([]byte, error) { return jsonv2.Marshal(v) }, func(b []byte, v any) error { return jsonv2.Unmarshal(b, v) }},
	} {
		t.Run(name, func(t *testing.T) {
			full := document{
				Num: opt.Some(0), Text: opt.Some(""), Struct: opt.Some(inner{"x"}), List: opt.Some([]int{1}),
				Time: opt.Some(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), Decimal: opt.Some(decimal.RequireFromString("1.5")),
				Omitted: opt.Some(0),
			}
			for want, doc := range map[string]document{
				`{"num":null,"text":null,"struct":null,"list":null,"time":null,"decimal":null}`:                                  {},
				`{"num":0,"text":"","struct":{"name":"x"},"list":[1],"time":"2026-01-02T03:04:05Z","decimal":"1.5","omitted":0}`: full,
			} {
				data, err := codec.marshal(doc)
				require.NoError(t, err)
				require.Equal(t, want, string(data))
				var got document
				require.NoError(t, codec.unmarshal(data, &got))
				require.Equal(t, doc, got)
			}

			got := full
			require.NoError(t, codec.unmarshal([]byte(`{"num":null}`), &got))
			require.Equal(t, opt.None[int](), got.Num, "null clears")
			require.Equal(t, full.Text, got.Text, "a missing field is left alone")

			got = document{}
			require.Error(t, codec.unmarshal([]byte(`{"num":"x"}`), &got))
			require.Equal(t, opt.None[int](), got.Num)
			require.Error(t, codec.unmarshal([]byte(`{"num":`), &got))
		})
	}
}

// Options of the caller, such as the legacy API's rejection of unknown fields, reach the value.
func TestJSONOptions(t *testing.T) {
	dec := json.NewDecoder(strings.NewReader(`{"struct":{"name":"x","other":1}}`))
	dec.DisallowUnknownFields()
	require.ErrorContains(t, dec.Decode(new(document)), "other")
}
