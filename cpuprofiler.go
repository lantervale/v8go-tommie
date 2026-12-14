// Copyright 2021 the v8go contributors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package v8go

/*
#include <stdlib.h>
#include "v8go.h"
*/
import "C"
import (
	"runtime"
	"time"
	"unsafe"
)

type CPUProfiler struct {
	p   *C.CPUProfiler
	iso *Isolate
}

// CPUProfilerOptions are how a CPUProfiler profiles.
type CPUProfilerOptions struct {
	// EagerLogging has the profiler log the code the isolate compiles,
	// which it needs to name the functions it samples, from when it is
	// made until it is disposed of. Without it, the profiler logs code
	// only while it collects a profile: StartProfiling, with no other
	// profile under way, logs again every function compiled so far,
	// which costs more the more code the isolate has.
	EagerLogging bool

	// RecordSamples has each profile keep its samples, in the order they
	// were taken and with when, for GetSample and GetSampleTimestamp.
	// Without it, a profile keeps only the counts in its tree.
	RecordSamples bool
}

// CPUProfiler is used to control CPU profiling.
func NewCPUProfiler(iso *Isolate) *CPUProfiler {
	return NewCPUProfilerWithOptions(iso, CPUProfilerOptions{})
}

// NewCPUProfilerWithOptions makes a CPUProfiler that profiles as opts
// says.
func NewCPUProfilerWithOptions(iso *Isolate, opts CPUProfilerOptions) *CPUProfiler {
	profiler := C.NewCPUProfiler(iso.ptr, cBool(opts.EagerLogging), cBool(opts.RecordSamples))
	return &CPUProfiler{
		p:   profiler,
		iso: iso,
	}
}

// cBool is b as C's int.
func cBool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

// Dispose will dispose the profiler.
func (c *CPUProfiler) Dispose() {
	if c.p == nil {
		return
	}

	C.CPUProfilerDispose(c.p)
	c.p = nil
}

// Do collects a CPU profile of fn, and returns it.
//
// The profile only contains samples from JavaScript executing on the
// calling goroutine, so fn must not execute JavaScript on other goroutines.
// To ensure this, Do locks the goroutine to its OS thread while running fn.
// If fn panics, or calls runtime.Goexit, the profile is discarded.
//
// Do is the preferred way of profiling, since it guarantees the thread
// requirements of StartProfiling.
func (c *CPUProfiler) Do(title string, fn func()) *CPUProfile {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	c.StartProfiling(title)

	completed := false
	defer func() {
		if !completed {
			c.StopProfiling(title).Delete()
		}
	}()

	fn()
	completed = true

	return c.StopProfiling(title)
}

// StartProfiling starts collecting a CPU profile. Title may be an empty string. Several
// profiles may be collected at once. Attempts to start collecting several
// profiles with the same title are silently ignored.
//
// V8 only samples the OS thread that called StartProfiling. Until
// StopProfiling, JavaScript executing on any other thread is silently missing
// from the profile. Since the Go scheduler may move goroutines between OS
// threads, the caller must call runtime.LockOSThread before StartProfiling,
// and execute JavaScript on the same goroutine. Use Do to have this done
// automatically.
func (c *CPUProfiler) StartProfiling(title string) {
	if c.p == nil || c.iso.ptr == nil {
		panic("profiler or isolate are nil")
	}

	tstr := C.CString(title)
	defer C.free(unsafe.Pointer(tstr))

	C.CPUProfilerStartProfiling(c.p, tstr)
}

// Stops collecting CPU profile with a given title and returns it.
// If the title given is empty, finishes the last profile started.
func (c *CPUProfiler) StopProfiling(title string) *CPUProfile {
	if c.p == nil || c.iso.ptr == nil {
		panic("profiler or isolate are nil")
	}

	tstr := C.CString(title)
	defer C.free(unsafe.Pointer(tstr))

	profile := C.CPUProfilerStopProfiling(c.p, tstr)

	p := &CPUProfile{
		p:               profile,
		title:           C.GoString(profile.title),
		root:            newCPUProfileNode(profile.root, nil),
		startTimeOffset: time.Duration(profile.startTime) * time.Microsecond,
		endTimeOffset:   time.Duration(profile.endTime) * time.Microsecond,
	}
	if count := int(profile.samplesCount); count > 0 {
		nodes := map[int]*CPUProfileNode{}
		indexNodes(p.root, nodes)
		ids := unsafe.Slice(profile.sampleNodeIds, count)
		stamps := unsafe.Slice(profile.sampleTimestamps, count)
		p.samples = make([]*CPUProfileNode, count)
		p.sampleTimestamps = make([]time.Duration, count)
		for i := 0; i < count; i++ {
			p.samples[i] = nodes[int(ids[i])]
			p.sampleTimestamps[i] = time.Duration(stamps[i]) * time.Microsecond
		}
	}
	return p
}

// indexNodes adds node and those under it to nodes, by their ids.
func indexNodes(node *CPUProfileNode, nodes map[int]*CPUProfileNode) {
	nodes[node.nodeId] = node
	for _, child := range node.children {
		indexNodes(child, nodes)
	}
}

func newCPUProfileNode(node *C.CPUProfileNode, parent *CPUProfileNode) *CPUProfileNode {
	n := &CPUProfileNode{
		nodeId:             int(node.nodeId),
		scriptId:           int(node.scriptId),
		scriptResourceName: C.GoString(node.scriptResourceName),
		functionName:       C.GoString(node.functionName),
		lineNumber:         int(node.lineNumber),
		columnNumber:       int(node.columnNumber),
		hitCount:           int(node.hitCount),
		bailoutReason:      C.GoString(node.bailoutReason),
		parent:             parent,
	}

	if node.childrenCount > 0 {
		n.children = make([]*CPUProfileNode, node.childrenCount)
		for i, child := range (*[1 << 28]*C.CPUProfileNode)(unsafe.Pointer(node.children))[:node.childrenCount:node.childrenCount] {
			n.children[i] = newCPUProfileNode(child, n)
		}
	}

	return n
}
