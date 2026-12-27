package v8go

// #include <stdlib.h>
// #include <string.h>
// #include "plain_function.h"
import "C"

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"unsafe"
)

// PlainFunctionCallback is a callback that takes and gives plain Go
// values. Each argument is a string, a float64, a bool, or nil for null
// and undefined. So is the answer, which can also be an int, a JSON text
// to parse, or a *Value. If a ValueError is returned, its value is thrown,
// otherwise Error() is.
type PlainFunctionCallback func(ctx *Context, args []any) (any, error)

// JSON is a text that a PlainFunctionCallback answers the value of.
type JSON string

// NewPlainFunctionTemplate creates a FunctionTemplate for a callback of
// plain values, which costs one crossing into Go for a whole call. A call
// with an argument that is not plain goes to general instead.
func NewPlainFunctionTemplate(
	iso *Isolate,
	plain PlainFunctionCallback,
	general FunctionCallbackWithError,
) *FunctionTemplate {
	if iso == nil {
		panic("nil Isolate argument not supported")
	}
	if plain == nil || general == nil {
		panic("nil FunctionCallback argument not supported")
	}

	cbref := iso.registerPlainCallback(plain, general)

	tmpl := &template{
		ptr: C.NewPlainFunctionTemplate(iso.ptr, C.int(cbref)),
		iso: iso,
	}
	runtime.SetFinalizer(tmpl, (*template).finalizer)
	return &FunctionTemplate{tmpl}
}

//export goPlainFunctionCallback
func goPlainFunctionCallback(ctxref int, cbref int, data *C.char, size C.size_t, answer *C.PlainAnswer) {
	ctx := getContext(ctxref)
	args := plainArguments(string(unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))))

	result, err := ctx.iso.getPlainCallback(cbref)(ctx, args)
	if err != nil {
		answer.kind = C.PLAIN_ERROR
		answer.value = thrownValue(ctx.iso, err).ptr
		return
	}
	answerPlain(ctx.iso, answer, result)
}

// plainArguments reads what PlainArguments wrote. The strings share the
// memory of written.
func plainArguments(written string) []any {
	args := make([]any, 0, 4)
	for len(written) > 0 {
		kind := written[0]
		written = written[1:]
		switch kind {
		case C.PLAIN_TRUE:
			args = append(args, true)
		case C.PLAIN_FALSE:
			args = append(args, false)
		case C.PLAIN_NUMBER:
			bits := binary.NativeEndian.Uint64([]byte(written[:8]))
			args = append(args, math.Float64frombits(bits))
			written = written[8:]
		case C.PLAIN_STRING:
			length := int(binary.NativeEndian.Uint32([]byte(written[:4])))
			args = append(args, written[4:4+length])
			written = written[4+length:]
		default:
			args = append(args, nil)
		}
	}
	return args
}

func answerPlain(iso *Isolate, answer *C.PlainAnswer, result any) {
	switch r := result.(type) {
	case nil:
		answer.kind = C.PLAIN_NULL
	case bool:
		answer.kind = C.PLAIN_FALSE
		if r {
			answer.kind = C.PLAIN_TRUE
		}
	case float64:
		answer.kind = C.PLAIN_NUMBER
		answer.number = C.double(r)
	case int:
		answer.kind = C.PLAIN_NUMBER
		answer.number = C.double(r)
	case string:
		answer.kind = C.PLAIN_STRING
		answerText(answer, r)
	case JSON:
		answer.kind = C.PLAIN_JSON
		answerText(answer, string(r))
	case *Value:
		answer.kind = C.PLAIN_VALUE
		answer.value = r.ptr
	default:
		answer.kind = C.PLAIN_ERROR
		answer.value = thrownValue(iso, fmt.Errorf("v8go: %T is not a plain value", result)).ptr
	}
}

func answerText(answer *C.PlainAnswer, text string) {
	answer.length = C.size_t(len(text))
	room := unsafe.Slice((*byte)(unsafe.Pointer(&answer.room[0])), len(answer.room))
	if len(text) > len(room) {
		answer.text = (*C.char)(C.malloc(C.size_t(len(text))))
		room = unsafe.Slice((*byte)(unsafe.Pointer(answer.text)), len(text))
	}
	copy(room, text)
}

// thrownValue is the value to throw for err.
func thrownValue(iso *Isolate, err error) *Value {
	if verr, ok := err.(ValueError); ok {
		return verr.value()
	}
	value, failed := NewValue(iso, err.Error())
	if failed != nil {
		panic(failed)
	}
	return value
}
