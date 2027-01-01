// Copyright 2021 Roger Chapman and the v8go contributors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package v8go

// #include "v8go.h"
import "C"
import (
	"unsafe"
)

// Function is a JavaScript function.
type Function struct {
	*Value
}

// Call this JavaScript function with the given arguments.
func (fn *Function) Call(recv Valuer, args ...Valuer) (*Value, error) {
	argc, argv := callArguments(args)
	rtn := C.FunctionCall(fn.ptr, recv.value().ptr, argc, argv)
	return valueResult(fn.ctx, rtn)
}

// CallGeneratingCode calls the function as Call does, and lets it turn one text
// into code where Context.AllowCodeGenerationFromStrings allows none: for a
// host that compiles a text of its own with the engine's Function or eval. An
// eval within that text is a text of its own, and is not let through. What the
// call did not use is taken back before its error is read, and before the
// microtasks run, which wait for the next call.
func (fn *Function) CallGeneratingCode(recv Valuer, args ...Valuer) (*Value, error) {
	argc, argv := callArguments(args)
	rtn := C.FunctionCallGeneratingCode(fn.ptr, recv.value().ptr, argc, argv)
	return valueResult(fn.ctx, rtn)
}

// callArguments are args as the C functions take them.
func callArguments(args []Valuer) (C.int, *C.ValuePtr) {
	if len(args) == 0 {
		return 0, nil
	}
	cArgs := make([]C.ValuePtr, len(args))
	for i, arg := range args {
		cArgs[i] = arg.value().ptr
	}
	return C.int(len(args)), (*C.ValuePtr)(unsafe.Pointer(&cArgs[0]))
}

// Invoke a constructor function to create an object instance.
func (fn *Function) NewInstance(args ...Valuer) (*Object, error) {
	var argptr *C.ValuePtr
	if len(args) > 0 {
		var cArgs = make([]C.ValuePtr, len(args))
		for i, arg := range args {
			cArgs[i] = arg.value().ptr
		}
		argptr = (*C.ValuePtr)(unsafe.Pointer(&cArgs[0]))
	}
	rtn := C.FunctionNewInstance(fn.ptr, C.int(len(args)), argptr)
	return objectResult(fn.ctx, rtn)
}

// Return the source map url for a function.
func (fn *Function) SourceMapUrl() *Value {
	ptr := C.FunctionSourceMapUrl(fn.ptr)
	return &Value{ptr, fn.ctx}
}
