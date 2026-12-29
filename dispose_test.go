// Copyright 2026 the v8go contributors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

//go:build go1.24

package v8go_test

import (
	"runtime"
	"testing"
	"weak"

	v8 "github.com/lantervale/v8go-tommie"
)

// held is what a callback keeps alive.
type held struct{ bytes [1 << 16]byte }

func TestIsolateDisposeLetsGoOfCallbacks(t *testing.T) {
	give := map[string]func(iso *v8.Isolate, global *v8.ObjectTemplate, h *held){
		"a function": func(iso *v8.Isolate, global *v8.ObjectTemplate, h *held) {
			fn := v8.NewFunctionTemplate(iso, func(*v8.FunctionCallbackInfo) *v8.Value {
				h.bytes[0]++
				return nil
			})
			fatalIf(t, global.Set("fn", fn))
		},
		"a plain function": func(iso *v8.Isolate, global *v8.ObjectTemplate, h *held) {
			plain := func(*v8.Context, []any) (any, error) {
				h.bytes[0]++
				return nil, nil
			}
			general := func(*v8.FunctionCallbackInfo) (*v8.Value, error) {
				h.bytes[1]++
				return nil, nil
			}
			fatalIf(t, global.Set("fn", v8.NewPlainFunctionTemplate(iso, plain, general)))
		},
	}
	for name, giveTo := range give {
		t.Run(name, func(t *testing.T) {
			var kept weak.Pointer[held]
			func() {
				h := &held{}
				kept = weak.Make(h)
				iso := v8.NewIsolate()
				global := v8.NewObjectTemplate(iso)
				giveTo(iso, global, h)
				ctx := v8.NewContext(iso, global)
				_, err := ctx.RunScript("fn()", "call.js")
				fatalIf(t, err)
				if h.bytes[0] != 1 {
					t.Fatal("the callback was not called")
				}
				ctx.Close()
				iso.Dispose()
			}()

			runtime.GC()

			if kept.Value() != nil {
				t.Error("what the callback holds outlived a collection")
			}
		})
	}
}
