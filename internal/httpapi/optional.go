package httpapi

import "encoding/json"

// optional is a JSON field of a PATCH body that tells a missing field (keep the
// value) from null (clear it) and from a value.
type optional[T any] struct {
	set   bool
	value *T
}

func (o *optional[T]) UnmarshalJSON(b []byte) error {
	o.set = true
	if string(b) == "null" {
		return nil
	}
	o.value = new(T)
	return json.Unmarshal(b, o.value)
}

// ptr returns nil for a missing field, and else a pointer to the value, which is
// itself nil for null.
func (o optional[T]) ptr() **T {
	if !o.set {
		return nil
	}
	return &o.value
}

// null reports whether the field was sent as JSON null.
func (o optional[T]) null() bool { return o.set && o.value == nil }

// or returns the value, or def when the field was missing.
func (o optional[T]) or(def T) T {
	if o.value == nil {
		return def
	}
	return *o.value
}
