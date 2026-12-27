// Package opt has a type for values that may be absent.
//
// Use an [Option] where absence is part of the meaning, such as a lookup that may find
// nothing. Use a pointer for identity, for mutation or to avoid a copy.
//
// Prefer [Option.Get], which can handle both cases with early returns. The other methods are
// for short expressions.
//
// In JSON and in huma's request and response types, None is null; a huma query, header or path
// parameter that is missing or empty is None, and so is a form value decoded by
// gorilla/schema. In a query argument or a scanned column, None is NULL.
package opt

// Option is a value of type T, or nothing. The zero Option is None.
type Option[T any] struct {
	value T
	ok    bool
}

func Some[T any](v T) Option[T] {
	return Option[T]{value: v, ok: true}
}

func None[T any]() Option[T] {
	return Option[T]{}
}

// FromOK is Some(v) if ok, else None. It takes a whole call: opt.FromOK(os.LookupEnv(name)).
func FromOK[T any](v T, ok bool) Option[T] {
	if !ok {
		return None[T]()
	}
	return Some(v)
}

// FromErr is None on any error, which it drops: opt.FromErr(strconv.Atoi(s)).Or(1).
//
// It is for pure conversions, where every error means that there is no usable value. Never
// wrap a database, file or network call: its failure would pass for absence. Database rows
// go through postgres.Optional.
func FromErr[T any](v T, err error) Option[T] {
	return FromOK(v, err == nil)
}

// Get returns the value and whether there is one.
func (o Option[T]) Get() (T, bool) {
	return o.value, o.ok
}

// IsSome reports whether there is a value, for when the value itself does not matter. To use it
// as well, call Get.
func (o Option[T]) IsSome() bool {
	return o.ok
}

// Or returns the value, or fallback if there is none.
func (o Option[T]) Or(fallback T) T {
	if !o.ok {
		return fallback
	}
	return o.value
}

// AsPtr returns a pointer to a copy of the value, or nil if there is none. It is for passing
// the value to code that uses pointers for optional values.
func (o Option[T]) AsPtr() *T {
	if !o.ok {
		return nil
	}
	return &o.value
}

// Map applies f to the value, if there is one.
func (o Option[T]) Map[U any](f func(T) U) Option[U] {
	if !o.ok {
		return None[U]()
	}
	return Some(f(o.value))
}

// MapErr is [Option.Map] for an f that can fail. The result is None if f fails, and without an
// error if there was no value.
func (o Option[T]) MapErr[U any](f func(T) (U, error)) (Option[U], error) {
	if !o.ok {
		return None[U](), nil
	}
	v, err := f(o.value)
	return FromErr(v, err), err
}

// IfSome calls f with the value, if there is one.
func (o Option[T]) IfSome(f func(T)) {
	if o.ok {
		f(o.value)
	}
}

// Match returns some(value), or none() if there is no value. Only that function is called.
func (o Option[T]) Match[U any](none func() U, some func(T) U) U {
	if !o.ok {
		return none()
	}
	return some(o.value)
}
