// Copyright 2021 the v8go contributors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package v8go_test

import (
	"testing"
	"time"

	v8 "github.com/lantervale/v8go-tommie"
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

const spinScript = `function spin() { const until = Date.now() + 30; while (Date.now() < until) {} }`

func TestCPUProfile_Samples(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext(nil)
	iso := ctx.Isolate()
	defer iso.Dispose()
	defer ctx.Close()

	_, err := ctx.RunScript(spinScript, "spin.js")
	fatalIf(t, err)

	opts := v8.CPUProfilerOptions{
		RecordSamples: true,
	}
	cpuProfiler := v8.NewCPUProfilerWithOptions(iso, opts)
	defer cpuProfiler.Dispose()

	cpuProfile := profileSpin(t, ctx, cpuProfiler)
	defer cpuProfile.Delete()

	if spinSamples(cpuProfile) == 0 {
		t.Fatal("expected samples taken in spin")
	}

	previous := cpuProfile.GetStartTime()
	for i := 0; i < cpuProfile.GetSamplesCount(); i++ {
		timestamp := cpuProfile.GetSampleTimestamp(i)
		if timestamp < previous || timestamp > cpuProfile.GetEndTime() {
			t.Fatalf("sample %d at %s is out of order or outside the profile", i, timestamp)
		}

		previous = timestamp
	}
}

func TestCPUProfiler_EagerLogging(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext(nil)
	iso := ctx.Isolate()
	defer iso.Dispose()
	defer ctx.Close()

	_, err := ctx.RunScript(spinScript, "spin.js")
	fatalIf(t, err)

	opts := v8.CPUProfilerOptions{
		EagerLogging:  true,
		RecordSamples: true,
	}
	cpuProfiler := v8.NewCPUProfilerWithOptions(iso, opts)
	defer cpuProfiler.Dispose()

	first := profileSpin(t, ctx, cpuProfiler)
	first.Delete()

	// With lazy logging, a second profile loses the names of code compiled
	// before the first.
	second := profileSpin(t, ctx, cpuProfiler)
	defer second.Delete()

	if spinSamples(second) == 0 {
		t.Fatal("expected the second profile to name spin")
	}
}

func TestCPUProfile_NoSamplesUnlessRecorded(t *testing.T) {
	t.Parallel()

	ctx := v8.NewContext(nil)
	iso := ctx.Isolate()
	defer iso.Dispose()
	defer ctx.Close()

	_, err := ctx.RunScript(spinScript, "spin.js")
	fatalIf(t, err)

	cpuProfiler := v8.NewCPUProfiler(iso)
	defer cpuProfiler.Dispose()

	cpuProfile := profileSpin(t, ctx, cpuProfiler)
	defer cpuProfile.Delete()

	if n := cpuProfile.GetSamplesCount(); n != 0 {
		t.Fatalf("expected no samples without RecordSamples, got %d", n)
	}
}

func profileSpin(t *testing.T, ctx *v8.Context, cpuProfiler *v8.CPUProfiler) *v8.CPUProfile {
	t.Helper()

	return cpuProfiler.Do("spin", func() {
		_, err := ctx.RunScript("spin()", "call.js")
		fatalIf(t, err)
	})
}

func spinSamples(cpuProfile *v8.CPUProfile) int {
	count := 0
	for i := 0; i < cpuProfile.GetSamplesCount(); i++ {
		if cpuProfile.GetSample(i).GetFunctionName() == "spin" {
			count++
		}
	}

	return count
}
