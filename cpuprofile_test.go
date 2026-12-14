// Copyright 2021 the v8go contributors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package v8go_test

import (
	"testing"
	"time"

	v8 "github.com/tommie/v8go"
)

func TestCPUProfile(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext(nil)
	iso := ctx.Isolate()
	defer iso.Dispose()
	defer ctx.Close()

	cpuProfiler := v8.NewCPUProfiler(iso)
	defer cpuProfiler.Dispose()

	title := "cpuprofiletest"
	start := time.Now()
	cpuProfile := cpuProfiler.Do(title, func() {
		_, err := ctx.RunScript(profileScript, "script.js")
		fatalIf(t, err)
		val, err := ctx.Global().Get("start")
		fatalIf(t, err)
		fn, err := val.AsFunction()
		fatalIf(t, err)
		_, err = fn.Call(ctx.Global())
		fatalIf(t, err)
	})
	elapsed := time.Since(start)
	defer cpuProfile.Delete()

	if cpuProfile.GetTitle() != title {
		t.Fatalf("expected title %s, but got %s", title, cpuProfile.GetTitle())
	}

	root := cpuProfile.GetTopDownRoot()
	if root == nil {
		t.Fatal("expected root not to be nil")
	}
	if root.GetFunctionName() != "(root)" {
		t.Errorf("expected (root), but got %v", root.GetFunctionName())
	}

	// V8 and Go use different clocks, e.g. on Windows, Go's has the
	// granularity of the timer interrupt, so V8's duration can exceed the
	// elapsed time measured around it. A unit error would be far larger.
	if d := cpuProfile.GetDuration(); d <= 0 || d > 2*elapsed {
		t.Fatalf("expected profile duration (%s) to be positive, and at most twice the elapsed time (%s)", d, elapsed)
	}
}

func TestCPUProfile_Delete(t *testing.T) {
	t.Parallel()

	iso := v8.NewIsolate()
	defer iso.Dispose()

	cpuProfiler := v8.NewCPUProfiler(iso)
	defer cpuProfiler.Dispose()

	cpuProfile := cpuProfiler.Do("cpuprofiletest", func() {})
	cpuProfile.Delete()
	// noop when called multiple times
	cpuProfile.Delete()
}

func TestCPUProfile_Samples(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext(nil)
	iso := ctx.Isolate()
	defer iso.Dispose()
	defer ctx.Close()

	cpuProfiler := v8.NewCPUProfilerWithOptions(iso, v8.CPUProfilerOptions{RecordSamples: true})
	defer cpuProfiler.Dispose()

	cpuProfile := cpuProfiler.Do("samples", func() {
		_, err := ctx.RunScript(`function spin() { const until = Date.now() + 30; while (Date.now() < until) {} }; spin()`, "spin.js")
		fatalIf(t, err)
	})
	defer cpuProfile.Delete()

	count := cpuProfile.GetSamplesCount()
	if count == 0 {
		t.Fatal("expected samples in a 30ms spin")
	}
	spun := 0
	previous := cpuProfile.GetStartTime()
	for i := 0; i < count; i++ {
		node := cpuProfile.GetSample(i)
		if node == nil {
			t.Fatalf("sample %d has no node", i)
		}
		if node.GetFunctionName() == "spin" {
			spun++
		}
		at := cpuProfile.GetSampleTimestamp(i)
		if at < previous || at > cpuProfile.GetEndTime() {
			t.Fatalf("sample %d at %s is out of order, or outside the profile (%s to %s)",
				i, at, cpuProfile.GetStartTime(), cpuProfile.GetEndTime())
		}
		previous = at
	}
	if spun == 0 {
		t.Fatal("expected samples taken in spin")
	}
}

func TestCPUProfiler_EagerLogging(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext(nil)
	iso := ctx.Isolate()
	defer iso.Dispose()
	defer ctx.Close()

	_, err := ctx.RunScript(`function spin() { const until = Date.now() + 30; while (Date.now() < until) {} }`, "spin.js")
	fatalIf(t, err)

	cpuProfiler := v8.NewCPUProfilerWithOptions(iso, v8.CPUProfilerOptions{EagerLogging: true, RecordSamples: true})
	defer cpuProfiler.Dispose()

	for i := 0; i < 2; i++ {
		cpuProfile := cpuProfiler.Do("eager", func() {
			_, err := ctx.RunScript(`spin()`, "call.js")
			fatalIf(t, err)
		})
		spun := 0
		for j := 0; j < cpuProfile.GetSamplesCount(); j++ {
			if cpuProfile.GetSample(j).GetFunctionName() == "spin" {
				spun++
			}
		}
		cpuProfile.Delete()
		if spun == 0 {
			t.Fatalf("profile %d: expected samples taken in spin, compiled before the profiler was made", i)
		}
	}
}

func TestCPUProfile_NoSamplesUnlessRecorded(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext(nil)
	iso := ctx.Isolate()
	defer iso.Dispose()
	defer ctx.Close()

	cpuProfiler := v8.NewCPUProfiler(iso)
	defer cpuProfiler.Dispose()

	cpuProfile := cpuProfiler.Do("unrecorded", func() {
		_, err := ctx.RunScript(`const until = Date.now() + 10; while (Date.now() < until) {}`, "spin.js")
		fatalIf(t, err)
	})
	defer cpuProfile.Delete()
	if n := cpuProfile.GetSamplesCount(); n != 0 {
		t.Fatalf("expected no samples kept without RecordSamples, got %d", n)
	}
}
