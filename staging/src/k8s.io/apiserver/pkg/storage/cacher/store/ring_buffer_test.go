/*
Copyright The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type testRingItem struct {
	revision uint64
}

func newTestRingBuffer(capacity int, revisions ...uint64) *ringBuffer[testRingItem] {
	rb := newRingBuffer(capacity, func(item testRingItem) uint64 {
		return item.revision
	})
	for _, revision := range revisions {
		rb.Append(testRingItem{revision: revision})
	}
	return rb
}

func TestRingBufferPeekLatest(t *testing.T) {
	tests := []struct {
		name       string
		capacity   int
		revisions  []uint64
		wantLatest uint64
	}{
		{
			name:       "empty buffer",
			capacity:   4,
			wantLatest: 0,
		},
		{
			name:       "single element",
			capacity:   8,
			revisions:  []uint64{1},
			wantLatest: 1,
		},
		{
			name:       "ascending fill",
			capacity:   4,
			revisions:  []uint64{1, 2, 3, 4},
			wantLatest: 4,
		},
		{
			name:       "overwrite when full",
			capacity:   3,
			revisions:  []uint64{5, 6, 7, 8},
			wantLatest: 8,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rb := newTestRingBuffer(tt.capacity, tt.revisions...)
			assert.Equal(t, tt.wantLatest, rb.PeekLatest())
		})
	}
}

func TestRingBufferReplaceLatest(t *testing.T) {
	t.Run("replace latest item", func(t *testing.T) {
		rb := newTestRingBuffer(4, 10, 20, 30)

		rb.ReplaceLatest(testRingItem{revision: 25})

		assert.Equal(t, 3, rb.Len())
		assert.Equal(t, uint64(25), rb.PeekLatest())

		item, found := rb.GetLessOrEqual(25)
		assert.True(t, found)
		assert.Equal(t, uint64(25), item.revision)

		item, found = rb.GetLessOrEqual(100)
		assert.True(t, found)
		assert.Equal(t, uint64(25), item.revision)
	})

	t.Run("replace latest on empty buffer panics", func(t *testing.T) {
		rb := newRingBuffer(1, func(item testRingItem) uint64 {
			return item.revision
		})

		assert.PanicsWithValue(t, "ringBuffer.ReplaceLatest called on empty buffer", func() {
			rb.ReplaceLatest(testRingItem{revision: 1})
		})
	})
}

func TestRingBufferGetLessOrEqual(t *testing.T) {
	tests := []struct {
		name      string
		capacity  int
		revisions []uint64
		target    uint64
		wantFound bool
		wantRev   uint64
	}{
		{
			name:      "empty buffer",
			capacity:  4,
			target:    10,
			wantFound: false,
		},
		{
			name:      "before first revision",
			capacity:  4,
			revisions: []uint64{10, 20, 30, 40},
			target:    9,
			wantFound: false,
		},
		{
			name:      "exact match",
			capacity:  4,
			revisions: []uint64{10, 20, 30, 40},
			target:    20,
			wantFound: true,
			wantRev:   20,
		},
		{
			name:      "between revisions",
			capacity:  4,
			revisions: []uint64{10, 20, 30, 40},
			target:    22,
			wantFound: true,
			wantRev:   20,
		},
		{
			name:      "after last revision",
			capacity:  4,
			revisions: []uint64{10, 20, 30, 40},
			target:    100,
			wantFound: true,
			wantRev:   40,
		},
		{
			name:      "wrapped buffer keeps only latest capacity entries",
			capacity:  3,
			revisions: []uint64{20, 21, 22, 23, 24},
			target:    21,
			wantFound: false,
		},
		{
			name:      "wrapped buffer returns logical predecessor",
			capacity:  3,
			revisions: []uint64{20, 21, 22, 23, 24},
			target:    23,
			wantFound: true,
			wantRev:   23,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rb := newTestRingBuffer(tt.capacity, tt.revisions...)
			item, found := rb.GetLessOrEqual(tt.target)
			assert.Equal(t, tt.wantFound, found)
			if tt.wantFound {
				assert.Equal(t, tt.wantRev, item.revision)
			}
		})
	}
}

func TestRingBufferRemoveLess(t *testing.T) {
	tests := []struct {
		name          string
		capacity      int
		revisions     []uint64
		removeLessRV  uint64
		wantRemaining []uint64
	}{
		{
			name:          "remove none",
			capacity:      4,
			revisions:     []uint64{10, 20, 30, 40},
			removeLessRV:  10,
			wantRemaining: []uint64{10, 20, 30, 40},
		},
		{
			name:          "remove prefix",
			capacity:      4,
			revisions:     []uint64{10, 20, 30, 40},
			removeLessRV:  30,
			wantRemaining: []uint64{30, 40},
		},
		{
			name:          "remove all",
			capacity:      4,
			revisions:     []uint64{10, 20, 30, 40},
			removeLessRV:  50,
			wantRemaining: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rb := newTestRingBuffer(tt.capacity, tt.revisions...)
			rb.RemoveLess(tt.removeLessRV)

			assert.Equal(t, len(tt.wantRemaining), rb.Len())
			for _, revision := range tt.wantRemaining {
				item, found := rb.GetLessOrEqual(revision)
				assert.True(t, found)
				assert.Equal(t, revision, item.revision)
			}
			if len(tt.wantRemaining) == 0 {
				_, found := rb.GetLessOrEqual(tt.removeLessRV)
				assert.False(t, found)
			}
		})
	}
}

func TestRingBufferBinarySearchIndices(t *testing.T) {
	rb := newTestRingBuffer(4, 10, 20, 30, 40, 50, 60)

	assert.Equal(t, -1, rb.findLastIndexLE(29))
	assert.Equal(t, 0, rb.findLastIndexLE(30))
	assert.Equal(t, 2, rb.findLastIndexLE(55))
	assert.Equal(t, 3, rb.findLastIndexLE(60))
	assert.Equal(t, 3, rb.findLastIndexLE(100))

	assert.Equal(t, 0, rb.findFirstIndexGE(29))
	assert.Equal(t, 0, rb.findFirstIndexGE(30))
	assert.Equal(t, 1, rb.findFirstIndexGE(35))
	assert.Equal(t, 3, rb.findFirstIndexGE(60))
	assert.Equal(t, 4, rb.findFirstIndexGE(61))
}

func TestRingBufferRebaseHistory(t *testing.T) {
	tests := []struct {
		name      string
		revisions []uint64
	}{
		{
			name: "rebase empty buffer",
		},
		{
			name:      "rebase after data",
			revisions: []uint64{7, 8, 9},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rb := newTestRingBuffer(4, tt.revisions...)
			rb.RebaseHistory()

			assert.Equal(t, 0, rb.Len())
			assert.Equal(t, uint64(0), rb.PeekLatest())
			_, found := rb.GetLessOrEqual(^uint64(0))
			assert.False(t, found)
		})
	}
}

func TestRingBufferFull(t *testing.T) {
	tests := []struct {
		name         string
		capacity     int
		numAppends   int
		expectedFull bool
	}{
		{
			name:         "empty buffer",
			capacity:     3,
			numAppends:   0,
			expectedFull: false,
		},
		{
			name:         "partially filled",
			capacity:     5,
			numAppends:   3,
			expectedFull: false,
		},
		{
			name:         "exactly at capacity",
			capacity:     3,
			numAppends:   3,
			expectedFull: true,
		},
		{
			name:         "beyond capacity wrapping",
			capacity:     3,
			numAppends:   5,
			expectedFull: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rb := newRingBuffer(tt.capacity, func(item testRingItem) uint64 {
				return item.revision
			})
			for i := 1; i <= tt.numAppends; i++ {
				rb.Append(testRingItem{revision: uint64(i)})
			}

			assert.Equal(t, tt.expectedFull, rb.full())
		})
	}
}
