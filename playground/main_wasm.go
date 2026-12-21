//go:build js && wasm

// Command playground is the WASM backend for the promptr web playground. It
// exposes three functions to JavaScript:
//
//	promptrGenerate(src)  -> { go, err }   compile .promptr source to Go
//	promptrFormat(src)    -> { src, err }  canonically format .promptr source
//	promptrParse(raw, src) -> { json, err } schema-aligned tolerant parse
//
// All run fully client-side — no API calls — so the page is a self-contained
// demo of the compiler, the canonical formatter, and the schema-aligned parser
// kernel.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/zkrebbekx/promptr/codegen"
	"github.com/zkrebbekx/promptr/coerce"
	"github.com/zkrebbekx/promptr/dsl"
)

// keyErr is the result key of an error message, and msgNoInput the message
// for a call without input.
const (
	keyErr     = "err"
	msgNoInput = "no input"
)

func generate(_ js.Value, args []js.Value) any {
	res := map[string]any{"go": "", "tests": "", keyErr: ""}
	if len(args) < 1 {
		res[keyErr] = msgNoInput
		return js.ValueOf(res)
	}
	f, perr := dsl.Parse(args[0].String())
	out, gerr := codegen.Generate("app", f)
	res["go"] = string(out)
	// `test` blocks compile to a sibling _test.go; surface it too so the live-test
	// feature is visible in the playground.
	if tests, terr := codegen.GenerateTests("app", f); terr == nil && tests != nil {
		res["tests"] = string(tests)
	}
	switch {
	case perr != nil:
		res[keyErr] = perr.Error()
	case gerr != nil:
		res[keyErr] = gerr.Error()
	}
	return js.ValueOf(res)
}

func format(_ js.Value, args []js.Value) any {
	res := map[string]any{"src": "", keyErr: ""}
	if len(args) < 1 {
		res[keyErr] = msgNoInput
		return js.ValueOf(res)
	}
	out, err := dsl.Format(args[0].String())
	if err != nil {
		res[keyErr] = err.Error()
		return js.ValueOf(res)
	}
	res["src"] = out
	return js.ValueOf(res)
}

func parse(_ js.Value, args []js.Value) any {
	res := map[string]any{"json": "", keyErr: ""}
	if len(args) < 1 {
		res[keyErr] = msgNoInput
		return js.ValueOf(res)
	}
	var v any
	var err error
	if len(args) >= 2 {
		v, err = coerceToSchema(args[0].String(), args[1].String())
	} else {
		v, err = coerce.Into[any](args[0].String())
	}
	if err != nil {
		res[keyErr] = err.Error()
	}
	b, merr := json.MarshalIndent(v, "", "  ")
	if merr != nil {
		res[keyErr] = merr.Error()
		return js.ValueOf(res)
	}
	res["json"] = string(b)
	return js.ValueOf(res)
}

// coerceToSchema coerces the messy input raw into the schema that the source
// schema declares. This snaps differently-cased or -separated model keys
// (userName, Email-Addr) onto the declared fields and converts loose scalars
// to the declared types. Without a usable schema (empty, unparsable or
// class-less), it falls back to a generic tolerant parse, so the pane still
// works while the schema is edited.
func coerceToSchema(raw, schema string) (any, error) {
	f, perr := dsl.Parse(schema)
	if perr != nil {
		return coerce.Into[any](raw)
	}
	// A union return has no single schema to coerce into; resolve the messy
	// reply into whichever variant best fits its shape (so an Escalate-shaped
	// reply lands as Escalate, not the first variant).
	if uts, ok := codegen.UnionTypes(f); ok {
		v, _, err := coerce.NewUnionTypes(uts...).Resolve(raw)
		return v, err
	}
	if t, ok := codegen.TargetType(f); ok {
		return coerce.Value(raw, t)
	}
	return coerce.Into[any](raw)
}

func main() {
	js.Global().Set("promptrGenerate", js.FuncOf(generate))
	js.Global().Set("promptrFormat", js.FuncOf(format))
	js.Global().Set("promptrParse", js.FuncOf(parse))
	select {}
}
