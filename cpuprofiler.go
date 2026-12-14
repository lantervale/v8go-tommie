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

// CPUProfilerOptions configures a CPUProfiler.
type CPUProfilerOptions struct {
	// EagerLogging logs code as V8 compiles it, instead of logging all
	// existing code at each StartProfiling. Starting a profile is then
	// cheap, at the cost of logging while no profile runs.
	EagerLogging bool

	// RecordSamples keeps each sample and its timestamp in the profile.
	RecordSamples bool
}

// CPUProfiler is used to control CPU profiling.
func NewCPUProfiler(iso *Isolate) *CPUProfiler {
	return NewCPUProfilerWithOptions(iso, CPUProfilerOptions{})
}

// NewCPUProfilerWithOptions creates a CPUProfiler configured by opts.
func NewCPUProfilerWithOptions(iso *Isolate, opts CPUProfilerOptions) *CPUProfiler {
	cOptions := C.CPUProfilerOptions{
		eagerLogging:  C.bool(opts.EagerLogging),
		recordSamples: C.bool(opts.RecordSamples),
	}
	profiler := C.NewCPUProfiler(iso.ptr, cOptions)

	return &CPUProfiler{
		p:   profiler,
		iso: iso,
	}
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

	root := newCPUProfileNode(profile.root, nil)

	return &CPUProfile{
		p:               profile,
		title:           C.GoString(profile.title),
		root:            root,
		startTimeOffset: time.Duration(profile.startTime) * time.Microsecond,
		endTimeOffset:   time.Duration(profile.endTime) * time.Microsecond,
		samples:         newCPUProfileSamples(profile, root),
	}
}

func newCPUProfileSamples(profile *C.CPUProfile, root *CPUProfileNode) []cpuProfileSample {
	count := int(profile.samplesCount)
	if count == 0 {
		return nil
	}

	nodeIds := unsafe.Slice(profile.sampleNodeIds, count)
	timestamps := unsafe.Slice(profile.sampleTimestamps, count)

	nodes := map[int]*CPUProfileNode{}
	indexNodes(root, nodes)

	samples := make([]cpuProfileSample, count)
	for i := range samples {
		samples[i] = cpuProfileSample{
			node:      nodes[int(nodeIds[i])],
			timestamp: time.Duration(timestamps[i]) * time.Microsecond,
		}
	}

	return samples
}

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
