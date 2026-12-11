//go:build js && wasm

// Command mrs-preview exposes Miru's compact snapshot decoder only inside
// the browser worker. It has no filesystem, network or configuration API.
package main

import (
	"context"
	"errors"
	"math"
	"miru/internal/mrs"
	"syscall/js"
)

type bridge struct{ view *mrs.BrowserView }

func failure(err error) any { return map[string]any{"error": err.Error()} }

var errArgs = errors.New("invalid decoder arguments")
var errMissing = errors.New("no validated MRS snapshot")
var errCancelled = errors.New("export cancelled")
var errJS = errors.New("decoder callback failed")

func guarded(fn func([]js.Value) any) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) (result any) {
		// If a JS receiver throws (for instance after closing the download), the
		// entire Go worker should not crash or unwittingly report a complete file.
		defer func() {
			if recover() != nil {
				result = failure(errJS)
			}
		}()
		return fn(args)
	})
}

func nonNegativeInt(v js.Value) (int, bool) {
	if v.Type() != js.TypeNumber {
		return 0, false
	}
	n := v.Float()
	if math.IsNaN(n) || n < 0 || n > math.MaxInt32 || math.Trunc(n) != n {
		return 0, false
	}
	return int(n), true
}

func (b *bridge) open(args []js.Value) any {
	b.view = nil // never serve the previous provider after a failed open
	if len(args) != 1 || args[0].Type() != js.TypeObject || !args[0].InstanceOf(js.Global().Get("Uint8Array")) {
		return failure(errArgs)
	}
	n, ok := nonNegativeInt(args[0].Get("byteLength"))
	if !ok || n > mrs.BrowserInputLimit {
		return failure(errors.New("MRS exceeds 16 MiB browser input limit"))
	}
	data := make([]byte, n)
	if js.CopyBytesToGo(data, args[0]) != n {
		return failure(errArgs)
	}
	v, err := mrs.OpenBrowserMRS(context.Background(), data)
	if err != nil {
		return failure(err)
	}
	b.view = v
	return map[string]any{"type": string(v.Type()), "count": v.Count()}
}

func (b *bridge) page(args []js.Value) any {
	if b.view == nil {
		return failure(errMissing)
	}
	if len(args) != 3 || args[0].Type() != js.TypeString || js.Global().Get("Object").Invoke(args[0]).Get("length").Float() > 256 {
		return failure(errArgs)
	}
	offset, a := nonNegativeInt(args[1])
	limit, c := nonNegativeInt(args[2])
	if !a || !c {
		return failure(errArgs)
	}
	p, err := b.view.Page(context.Background(), args[0].String(), offset, limit)
	if err != nil {
		return failure(err)
	}
	rows := make([]any, len(p.Rules))
	for i, s := range p.Rules {
		rows[i] = s
	}
	return map[string]any{"type": string(p.Type), "count": p.Count, "matched": p.Matched, "rules": rows, "offset": p.Offset, "limit": p.Limit}
}
func (b *bridge) export(args []js.Value) any {
	v := b.view
	if v == nil {
		return failure(errMissing)
	}
	if len(args) != 1 || args[0].Type() != js.TypeFunction {
		return failure(errArgs)
	}
	cb := args[0]
	array := js.Global().Get("Uint8Array")
	err := v.Export(context.Background(), func(chunk []byte) error {
		data := array.New(len(chunk))
		js.CopyBytesToJS(data, chunk)
		if !cb.Invoke(data).Truthy() {
			return errCancelled
		}
		return nil
	})
	if err != nil {
		return failure(err)
	}
	return map[string]any{"count": v.Count()}
}
func main() {
	b := new(bridge)
	for name, fn := range map[string]func([]js.Value) any{"miruMRSOpen": b.open, "miruMRSPage": b.page, "miruMRSExport": b.export} {
		js.Global().Set(name, guarded(fn)) // live for this worker's lifetime
	}
	select {}
}
