package opt

import (
	"reflect"

	"github.com/danielgtaylor/huma/v2"
)

var (
	_ huma.SchemaProvider = Option[int]{}
	_ huma.ParamWrapper   = (*Option[int])(nil)
	_ huma.ParamReactor   = (*Option[int])(nil)
)

// Schema describes the Option in OpenAPI as its value or null, as it is in JSON. Validation tags
// on the field work for scalars and lists. The default tag does not: huma panics when the
// operation is registered. Defaults and resolvers inside a struct T are not applied either.
func (o Option[T]) Schema(r huma.Registry) *huma.Schema {
	s := r.Schema(reflect.TypeFor[T](), true, "Optional")
	switch {
	case s.Ref != "":
		// huma has no nullable references
		return &huma.Schema{AnyOf: []*huma.Schema{s, {Type: huma.TypeNull}}}
	case s.Type != "": // a schema without a type accepts null already
		s.Nullable = true
	}
	return s
}

// Receiver and OnParamSet let huma read a query, header or path parameter into the Option. A
// parameter that is missing or empty is None.
func (o *Option[T]) Receiver() reflect.Value {
	return reflect.ValueOf(&o.value).Elem()
}

func (o *Option[T]) OnParamSet(isSet bool, _ any) {
	o.ok = isSet
}
