// Copyright 2021 the v8go contributors. All rights reserved.
// Use of this source code is governed by a BSD-style license that can be
// found in the LICENSE file.

package v8go

/*
#include "v8go.h"
#include "errors.h"
*/
import "C"
import "time"

type CPUProfile struct {
	p *C.CPUProfile

	// The CPU profile title.
	title string

	// root is the root node of the top down call tree.
	root *CPUProfileNode

	// startTimeOffset is the time when the profile recording was started
	// since some unspecified starting point.
	startTimeOffset time.Duration

	// endTimeOffset is the time when the profile recording was stopped
	// since some unspecified starting point.
	// The point is equal to the starting point used by startTimeOffset.
	endTimeOffset time.Duration

	// samples are in the order they were taken.
	samples []cpuProfileSample
}

type cpuProfileSample struct {
	node *CPUProfileNode

	// timestamp is on the same clock as startTimeOffset.
	timestamp time.Duration
}

// Returns CPU profile title.
func (c *CPUProfile) GetTitle() string {
	return c.title
}

// Returns the root node of the top down call tree.
func (c *CPUProfile) GetTopDownRoot() *CPUProfileNode {
	return c.root
}

// Returns the duration of the profile.
func (c *CPUProfile) GetDuration() time.Duration {
	return c.endTimeOffset - c.startTimeOffset
}

// Returns the time the profile was started, since an unspecified
// starting point shared by GetEndTime and GetSampleTimestamp.
func (c *CPUProfile) GetStartTime() time.Duration {
	return c.startTimeOffset
}

// Returns the time the profile was stopped.
func (c *CPUProfile) GetEndTime() time.Duration {
	return c.endTimeOffset
}

// Returns the number of samples, zero unless RecordSamples was set.
func (c *CPUProfile) GetSamplesCount() int {
	return len(c.samples)
}

// Returns the call tree node that was running when the sample at index
// was taken. Samples are in the order they were taken.
func (c *CPUProfile) GetSample(index int) *CPUProfileNode {
	return c.samples[index].node
}

// Returns the time the sample at index was taken.
func (c *CPUProfile) GetSampleTimestamp(index int) time.Duration {
	return c.samples[index].timestamp
}

// Deletes the profile and removes it from CpuProfiler's list.
// All pointers to nodes previously returned become invalid.
func (c *CPUProfile) Delete() {
	if c.p == nil {
		return
	}
	C.CPUProfileDelete(c.p)
	c.p = nil
}
