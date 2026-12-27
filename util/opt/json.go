package opt

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

var (
	_ json.MarshalerTo     = Option[int]{}
	_ json.UnmarshalerFrom = (*Option[int])(nil)
)

// MarshalJSONTo writes the value itself, or null if there is none. With omitzero, a struct
// field that is None is left out instead.
func (o Option[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !o.ok {
		return enc.WriteToken(jsontext.Null)
	}
	return json.MarshalEncode(enc, &o.value)
}

// UnmarshalJSONFrom reads null as None and anything else as a value. A struct field missing
// from the input is left as it was, so by default it is None too.
func (o *Option[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.Null.Kind() {
		*o = None[T]()
		return dec.SkipValue()
	}
	v := o.value // merge into an existing value, as json does for pointers
	if err := json.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	*o = Some(v)
	return nil
}
