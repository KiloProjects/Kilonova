package opt_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KiloProjects/kilonova/util/opt"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

type humaBody struct {
	Num    opt.Option[int]       `json:"num,omitzero" minimum:"1"`
	Text   opt.Option[string]    `json:"text"`
	Struct opt.Option[inner]     `json:"struct,omitzero"`
	List   opt.Option[[]inner]   `json:"list,omitzero"`
	Time   opt.Option[time.Time] `json:"time,omitzero"`
	Any    opt.Option[any]       `json:"any,omitzero"`
}

func TestHuma(t *testing.T) {
	type input struct {
		Page opt.Option[int]    `query:"page" minimum:"1"`
		IDs  opt.Option[[]int]  `query:"ids"`
		Name opt.Option[string] `header:"X-Name"`
		Body humaBody
	}
	type output struct{ Body humaBody }
	r := chi.NewRouter()
	api := humachi.New(r, huma.DefaultConfig("test", "1"))
	var got input
	huma.Register(api, huma.Operation{OperationID: "echo", Method: http.MethodPost, Path: "/echo"}, func(_ context.Context, in *input) (*output, error) {
		got = *in
		return &output{in.Body}, nil
	})
	do := func(status int, query, body string) string {
		t.Helper()
		got = input{}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/echo"+query, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s", w.Body)
		return w.Body.String()
	}

	res := do(200, "", `{"text":null}`)
	require.Equal(t, input{}, got)
	require.Contains(t, res, `"text":null`)
	require.NotContains(t, res, `"num"`)

	const full = `"num":5,"text":"","struct":{"name":"x"},"list":[{"name":"y"}],"time":"2026-01-02T03:04:05Z","any":1`
	res = do(200, "?page=2&ids=3,4", "{"+full+"}")
	require.Contains(t, res, full)
	require.Equal(t, opt.Some(2), got.Page)
	require.Equal(t, opt.Some([]int{3, 4}), got.IDs)
	require.Equal(t, opt.None[string](), got.Name)
	require.Equal(t, opt.Some(inner{"x"}), got.Body.Struct)

	do(200, "", `{"num":null,"text":null,"struct":null,"list":null,"time":null,"any":null}`)
	require.Equal(t, input{}, got)
	do(200, "?page=", `{"text":null}`)
	require.Equal(t, opt.None[int](), got.Page)

	// Validation sees through the Option.
	for _, body := range []string{
		`{}`, `{"text":5}`, `{"text":null,"num":0}`, `{"text":null,"num":"x"}`, `{"text":null,"num":{}}`,
		`{"text":null,"struct":{}}`, `{"text":null,"struct":"x"}`, `{"text":null,"struct":{"name":"x","other":1}}`,
		`{"text":null,"list":[{}]}`, `{"text":null,"time":"x"}`,
	} {
		do(422, "", body)
	}
	do(422, "?page=0", `{"text":null}`)
	do(422, "?page=x", `{"text":null}`)

	schema := api.OpenAPI().Components.Schemas.Map()["HumaBody"].Properties
	delete(schema, "$schema") // added by huma
	props, err := json.Marshal(schema)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"num": {"type": ["integer", "null"], "format": "int64", "minimum": 1},
		"text": {"type": ["string", "null"]},
		"struct": {"anyOf": [{"$ref": "#/components/schemas/Inner"}, {"type": "null"}]},
		"list": {"type": ["array", "null"], "items": {"$ref": "#/components/schemas/Inner"}},
		"time": {"type": ["string", "null"], "format": "date-time"},
		"any": {}
	}`, string(props))
}
