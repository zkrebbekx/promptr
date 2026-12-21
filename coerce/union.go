package coerce

import (
	"errors"
	"reflect"

	"github.com/zkrebbekx/promptr/internal/xerr"
)

// The errors that Resolve and ResolveInto return. Test for them with
// errors.Is.
var (
	// ErrNoUnionMatch means that no candidate type fits the output.
	ErrNoUnionMatch = errors.New("coerce: no union candidate matched output")
	// ErrNotUnionMember means that the candidate type that fits the output
	// does not implement the union interface.
	ErrNotUnionMember = errors.New("coerce: candidate does not implement the target union interface")
)

// Union resolves loosely-structured output into one of several candidate types
// — the discriminated-union / "classify into one of N shapes" case that JSON
// schemas express with oneOf and that sumx expresses with a sealed interface.
// Register the candidate shapes once, then resolve repeatedly.
//
//	u := coerce.NewUnion(Search{}, Reply{}, Escalate{})
//	act, err := coerce.ResolveInto[Action](modelText, u)
type Union struct {
	candidates []reflect.Type
}

// NewUnion builds a resolver from zero values of each candidate type.
func NewUnion(samples ...any) *Union {
	u := &Union{}
	for _, s := range samples {
		u.candidates = append(u.candidates, reflect.TypeOf(s))
	}
	return u
}

// NewUnionTypes builds a resolver directly from reflect.Types — the type-level
// analogue of NewUnion, for callers that already hold the candidate types (e.g.
// the playground builds them dynamically from a schema) rather than values.
func NewUnionTypes(types ...reflect.Type) *Union {
	u := &Union{}
	u.candidates = append(u.candidates, types...)
	return u
}

// Resolve parses raw, picks the best-fitting candidate, coerces into it, and
// returns the value as any together with the chosen type. It is the non-generic
// counterpart to ResolveInto, for callers that have no static union interface to
// resolve into (only reflect.Types).
func (u *Union) Resolve(raw string) (any, reflect.Type, error) {
	n, _ := parseTolerant(raw)
	rt, ok := u.bestFit(n)
	if !ok {
		return nil, nil, ErrNoUnionMatch
	}
	rv, err := coerceNode(n, rt)
	if err != nil {
		return nil, rt, err
	}
	return rv.Interface(), rt, nil
}

// ResolveInto parses raw, picks the best-fitting candidate, coerces into it,
// and returns it as the union interface I.
func ResolveInto[I any](raw string, u *Union) (I, error) {
	var zero I
	n, _ := parseTolerant(raw)
	rt, ok := u.bestFit(n)
	if !ok {
		return zero, ErrNoUnionMatch
	}
	rv, err := coerceNode(n, rt)
	if err != nil {
		return zero, err
	}
	if out, ok := reflect.TypeAssert[I](rv); ok {
		return out, nil
	}
	// The interface may be satisfied by the pointer receiver set.
	pv := reflect.New(rt)
	pv.Elem().Set(rv)
	if out, ok := reflect.TypeAssert[I](pv); ok {
		return out, nil
	}
	return zero, xerr.New(ErrNotUnionMember, "coerce: %s does not implement the target union interface", rt)
}

// bestFit chooses the candidate type whose shape most closely matches the
// parsed object. An explicit discriminator field (type/kind/action) naming a
// candidate short-circuits the scoring.
func (u *Union) bestFit(n node) (reflect.Type, bool) {
	if len(u.candidates) == 0 {
		return nil, false
	}
	if n.kind != kObj {
		return u.candidates[0], true // nothing to score against; first wins
	}

	keys := make(map[string]bool, len(n.obj))
	disc := ""
	for _, f := range n.obj {
		nk := normKey(f.key)
		keys[nk] = true
		if nk == "type" || nk == "kind" || nk == "action" {
			disc = normKey(f.val.asString())
		}
	}

	best := -1.0
	var bestT reflect.Type
	for _, ct := range u.candidates {
		st := ct
		if st.Kind() == reflect.Pointer {
			st = st.Elem()
		}
		if st.Kind() != reflect.Struct {
			continue
		}
		if disc != "" && normKey(st.Name()) == disc {
			return ct, true
		}
		if s := scoreStruct(st, keys); s > best {
			best, bestT = s, ct
		}
	}
	if bestT == nil {
		return nil, false
	}
	return bestT, true
}

// scoreStruct rewards a candidate both for explaining the object's keys
// (coverage) and for having its own fields satisfied (presence), so the type
// that best mutually fits the data wins.
func scoreStruct(t reflect.Type, keys map[string]bool) float64 {
	total, matched := 0, 0
	for sf := range t.Fields() {
		if sf.PkgPath != "" {
			continue
		}
		total++
		if keys[normKey(fieldName(sf))] || keys[normKey(sf.Name)] {
			matched++
		}
	}
	if total == 0 {
		return 0
	}
	present := float64(matched) / float64(total)
	coverage := 0.0
	if len(keys) > 0 {
		coverage = float64(matched) / float64(len(keys))
	}
	return present + coverage
}
