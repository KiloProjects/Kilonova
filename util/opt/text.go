package opt

import (
	"encoding"
	"fmt"
	"reflect"
	"strconv"
)

var _ encoding.TextUnmarshaler = (*Option[int])(nil)

// UnmarshalText lets gorilla/schema decode query strings and forms. Empty text is None, for
// strings too. T must be a string, a number, a bool or an [encoding.TextUnmarshaler]; use a
// plain slice instead of an Option for a list, because only its last value would arrive here.
//
// Use a plain bool for a checkbox: an unchecked one sends nothing, which would be None and not
// false. The "on" that a checked one sends by default is an error here, to expose the mistake.
func (o *Option[T]) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*o = None[T]()
		return nil
	}
	var v T
	if err := parseText(&v, text); err != nil {
		return err
	}
	*o = Some(v)
	return nil
}

func parseText(dst any, text []byte) error {
	if u, ok := dst.(encoding.TextUnmarshaler); ok {
		return u.UnmarshalText(text)
	}
	s, v := string(text), reflect.ValueOf(dst).Elem()
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		v.SetBool(b)
		return err
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(s, 10, v.Type().Bits())
		v.SetInt(n)
		return err
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(s, 10, v.Type().Bits())
		v.SetUint(n)
		return err
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(s, v.Type().Bits())
		v.SetFloat(f)
		return err
	default:
		return fmt.Errorf("cannot decode text into %s", v.Type())
	}
	return nil
}
