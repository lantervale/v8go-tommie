// Copyright 2019 Roger Chapman and the v8go contributors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package v8go

// #include <stdlib.h>
// #include "context.h"
import "C"
import (
	"runtime"
	"sync"
	"unsafe"
)

// Due to the limitations of passing pointers to C from Go we need to create
// a registry so that we can lookup the Context from any given callback from V8.
// This is similar to what is described here: https://github.com/golang/go/wiki/cgo#function-variables
type ctxRef struct {
	ctx      *Context
	refCount int
}

var ctxMutex sync.RWMutex
var ctxRegistry = make(map[int]*ctxRef)
var ctxSeq = 0

// Context is a global root execution environment that allows separate,
// unrelated, JavaScript applications to run in a single instance of V8.
type Context struct {
	ref int
	ptr C.ContextPtr
	iso *Isolate

	// instantiation is the state of the ongoing Module.Instantiate.
	instantiation *moduleInstantiation
}

type contextOptions struct {
	iso   *Isolate
	gTmpl *ObjectTemplate
}

// ContextOption sets options such as Isolate and Global Template to the NewContext
type ContextOption interface {
	apply(*contextOptions)
}

// NewContext creates a new JavaScript context; if no Isolate is passed as a
// ContextOption than a new Isolate will be created.
func NewContext(opt ...ContextOption) *Context {
	opts := contextOptions{}
	for _, o := range opt {
		if o != nil {
			o.apply(&opts)
		}
	}

	if opts.iso == nil {
		opts.iso = NewIsolate()
	}

	if opts.gTmpl == nil {
		opts.gTmpl = &ObjectTemplate{&template{}}
	}

	ctxMutex.Lock()
	ctxSeq++
	ref := ctxSeq
	ctxMutex.Unlock()

	ctx := &Context{
		ref: ref,
		ptr: C.NewContext(opts.iso.ptr, opts.gTmpl.ptr, C.int(ref)),
		iso: opts.iso,
	}
	ctx.register()
	runtime.KeepAlive(opts.gTmpl)
	return ctx
}

// Isolate gets the current context's parent isolate.
func (c *Context) Isolate() *Isolate {
	return c.iso
}

func (c *Context) RetainedValueCount() int {
	ctxMutex.Lock()
	defer ctxMutex.Unlock()
	return int(C.ContextRetainedValueCount(c.ptr))
}

// RunScript executes the source JavaScript; origin (a.k.a. filename) provides a
// reference for the script and used in the stack trace if there is an error.
// error will be of type `JSError` if not nil.
func (c *Context) RunScript(source string, origin string) (*Value, error) {
	cSource := C.CString(source)
	cOrigin := C.CString(origin)
	defer C.free(unsafe.Pointer(cSource))
	defer C.free(unsafe.Pointer(cOrigin))

	rtn := C.RunScript(c.ptr, cSource, cOrigin)
	return valueResult(c, rtn)
}

// Global returns the global proxy object.
// Global proxy object is a thin wrapper whose prototype points to actual
// context's global object with the properties like Object, etc. This is
// done that way for security reasons.
// Please note that changes to global proxy object prototype most probably
// would break the VM — V8 expects only global object as a prototype of
// global proxy object.
func (c *Context) Global() *Object {
	valPtr := C.ContextGlobal(c.ptr)
	v := &Value{valPtr, c}
	return &Object{v}
}

// PerformMicrotaskCheckpoint runs the default MicrotaskQueue until empty.
// This is used to make progress on Promises.
func (c *Context) PerformMicrotaskCheckpoint() {
	C.IsolatePerformMicrotaskCheckpoint(c.iso.ptr)
}

// AllowCodeGenerationFromStrings says whether the scripts of the context may
// turn text into code, with eval and the Function constructors. They may
// unless told otherwise; where they may not, each throws an EvalError. Scripts
// and modules run from Go are not held by it. It may be changed at any time,
// also while a script runs.
func (c *Context) AllowCodeGenerationFromStrings(allow bool) {
	C.ContextAllowCodeGenerationFromStrings(c.ptr, cBool(allow))
}

// AllowNextCodeGenerationFromStrings lets one text become code, the next that a
// script or a call from Go turns into it, where AllowCodeGenerationFromStrings
// allows none. An eval within that text is a text of its own, and is not let
// through. With false the one that was allowed, and not used, no longer is.
func (c *Context) AllowNextCodeGenerationFromStrings(allow bool) {
	C.ContextAllowNextCodeGenerationFromStrings(c.ptr, cBool(allow))
}

// AllowWasmCodeGeneration says whether the scripts of the context may compile
// WebAssembly, which AllowCodeGenerationFromStrings does not decide. They may
// unless told otherwise; where they may not, it throws a CompileError.
func (c *Context) AllowWasmCodeGeneration(allow bool) {
	C.ContextAllowWasmCodeGeneration(c.ptr, cBool(allow))
}

// SetCodeGenerationErrors sets the messages of the errors thrown where
// AllowCodeGenerationFromStrings and AllowWasmCodeGeneration forbid, text for
// the first and wasm for the second.
func (c *Context) SetCodeGenerationErrors(text, wasm string) {
	cText := C.CString(text)
	cWasm := C.CString(wasm)
	defer C.free(unsafe.Pointer(cText))
	defer C.free(unsafe.Pointer(cWasm))

	C.ContextSetCodeGenerationErrors(c.ptr, cText, C.int(len(text)), cWasm, C.int(len(wasm)))
}

func cBool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// Close will dispose the context and free the memory.
// Access to any values associated with the context after calling Close may panic.
func (c *Context) Close() {
	c.deregister()
	C.ContextFree(c.ptr)
	c.ptr = nil
}

func (c *Context) register() {
	ctxMutex.Lock()
	r := ctxRegistry[c.ref]
	if r == nil {
		r = &ctxRef{ctx: c}
		ctxRegistry[c.ref] = r
	}
	r.refCount++
	ctxMutex.Unlock()
}

func (c *Context) deregister() {
	ctxMutex.Lock()
	defer ctxMutex.Unlock()
	r := ctxRegistry[c.ref]
	if r == nil {
		return
	}
	r.refCount--
	if r.refCount <= 0 {
		delete(ctxRegistry, c.ref)
	}
}

func getContext(ref int) *Context {
	ctxMutex.RLock()
	defer ctxMutex.RUnlock()
	r := ctxRegistry[ref]
	if r == nil {
		return nil
	}
	return r.ctx
}

// goContext returns the context with the given ref, or nil if it is
// closed.
//
//export goContext
func goContext(ref int) C.ContextPtr {
	ctx := getContext(ref)
	if ctx == nil {
		return nil
	}
	return ctx.ptr
}

func valueResult(ctx *Context, rtn C.RtnValue) (*Value, error) {
	if rtn.value == nil {
		return nil, newJSError(rtn.error)
	}
	return &Value{rtn.value, ctx}, nil
}

func objectResult(ctx *Context, rtn C.RtnValue) (*Object, error) {
	if rtn.value == nil {
		return nil, newJSError(rtn.error)
	}
	return &Object{&Value{rtn.value, ctx}}, nil
}
