package opt

import (
	"database/sql/driver"

	"github.com/jackc/pgx/v5/pgtype"
)

var _ driver.Valuer = Option[int]{}

// Value makes None NULL in a query argument. It returns the value as it is, for pgx to encode
// like any other argument of its type; other database drivers may not accept that.
//
// In a squirrel condition such as sq.Eq, None becomes IS NULL. It does not skip the condition.
func (o Option[T]) Value() (driver.Value, error) {
	if !o.ok {
		return nil, nil
	}
	return o.value, nil
}

// RegisterPgx lets a connection scan columns into Options, with NULL as None and values as pgx
// scans them into a T. The exception is a json or jsonb column that is NULL, which pgx refuses to
// scan: use a pointer there.
func RegisterPgx(m *pgtype.Map) {
	m.TryWrapScanPlanFuncs = append([]pgtype.TryWrapScanPlanFunc{wrapScan}, m.TryWrapScanPlanFuncs...)
}

type scanTarget interface {
	newValue() any // a *T
	setValue(any)  // from newValue, or None if nil
}

func (o *Option[T]) newValue() any { return new(T) }

func (o *Option[T]) setValue(v any) {
	if v == nil {
		*o = None[T]()
		return
	}
	*o = Some(*v.(*T))
}

func wrapScan(target any) (pgtype.WrappedScanPlanNextSetter, any, bool) {
	t, ok := target.(scanTarget)
	if !ok {
		return nil, nil, false
	}
	return &scanPlan{}, t.newValue(), true
}

type scanPlan struct{ next pgtype.ScanPlan }

func (p *scanPlan) SetNext(next pgtype.ScanPlan) { p.next = next }

func (p *scanPlan) Scan(src []byte, dst any) error {
	t := dst.(scanTarget)
	if src == nil {
		t.setValue(nil)
		return nil
	}
	v := t.newValue()
	if err := p.next.Scan(src, v); err != nil {
		return err
	}
	t.setValue(v)
	return nil
}
