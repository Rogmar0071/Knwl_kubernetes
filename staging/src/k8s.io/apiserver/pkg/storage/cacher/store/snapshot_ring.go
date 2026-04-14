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
	"fmt"
)

// ringBuffer stores entries in revision order using a circular buffer.
// Its layout follows the ring buffer used by etcd cache.
type ringBuffer[T any] struct {
	buffer []entry[T]
	// head is the index immediately after the last non-empty entry in the buffer.
	head, tail, size int
	revisionOf       RevisionOf[T]
}

type entry[T any] struct {
	revision uint64
	item     T
}

type (
	RevisionOf[T any] func(T) uint64
)

func newRingBuffer[T any](capacity int, revisionOf RevisionOf[T]) *ringBuffer[T] {
	if capacity < 0 {
		capacity = 0
	}
	return &ringBuffer[T]{
		buffer:     make([]entry[T], capacity),
		revisionOf: revisionOf,
	}
}

func (r *ringBuffer[T]) Append(item T) {
	if len(r.buffer) == 0 {
		panic("ringBuffer.Append called with zero capacity")
	}
	entry := entry[T]{revision: r.revisionOf(item), item: item}
	if r.full() {
		r.tail = (r.tail + 1) % len(r.buffer)
	} else {
		r.size++
	}
	r.buffer[r.head] = entry
	r.head = (r.head + 1) % len(r.buffer)
}

func (r *ringBuffer[T]) full() bool {
	return r.size == len(r.buffer)
}

func (r *ringBuffer[T]) PeekLatest() uint64 {
	if r.size == 0 {
		return 0
	}
	return r.buffer[r.moduloIndex(r.head-1)].revision
}

func (r *ringBuffer[T]) RebaseHistory() {
	r.head, r.tail, r.size = 0, 0, 0
	r.clearAll()
}

func (r *ringBuffer[T]) moduloIndex(index int) int {
	return (index + len(r.buffer)) % len(r.buffer)
}

func (r *ringBuffer[T]) Len() int {
	return r.size
}

func (r *ringBuffer[T]) Reset() {
	r.RebaseHistory()
}

func (r *ringBuffer[T]) GetLessOrEqual(rv uint64) (T, bool) {
	idx := r.findLastIndexLE(rv)
	if idx < 0 {
		var zero T
		return zero, false
	}
	return r.at(idx).item, true
}

func (r *ringBuffer[T]) RemoveLess(rv uint64) {
	if r.size == 0 {
		return
	}
	idx := r.findFirstIndexGE(rv)
	if idx <= 0 {
		return
	}
	if idx == r.size {
		r.RebaseHistory()
		return
	}
	r.clearRange(0, idx)
	r.tail = r.moduloIndex(r.tail + idx)
	r.size -= idx
}

func (r *ringBuffer[T]) ensureCapacity(minCapacity int) {
	if len(r.buffer) >= minCapacity {
		return
	}
	newCap := len(r.buffer)
	if newCap == 0 {
		newCap = 1
	}
	for newCap < minCapacity {
		newCap *= 2
	}
	newBuffer := make([]entry[T], newCap)
	for i := 0; i < r.size; i++ {
		newBuffer[i] = r.at(i)
	}
	r.buffer = newBuffer
	r.tail = 0
	r.head = r.size
}

func (r *ringBuffer[T]) findLastIndexLE(resourceVersion uint64) int {
	left := 0
	right := r.size - 1
	for left <= right {
		mid := left + (right-left)/2
		if r.at(mid).revision <= resourceVersion {
			left = mid + 1
		} else {
			right = mid - 1
		}
	}
	return right
}

func (r *ringBuffer[T]) findFirstIndexGE(resourceVersion uint64) int {
	left := 0
	right := r.size - 1
	for left <= right {
		mid := left + (right-left)/2
		if r.at(mid).revision >= resourceVersion {
			right = mid - 1
		} else {
			left = mid + 1
		}
	}
	return left
}

// clearRange clears the range [begin, end) in the ring.
// begin and end are logical indices.
func (r *ringBuffer[T]) clearRange(begin, end int) {
	for i := begin; i < end; i++ {
		r.buffer[r.moduloIndex(r.tail+i)] = entry[T]{}
	}
}

func (r *ringBuffer[T]) clearAll() {
	for i := range r.buffer {
		r.buffer[i] = entry[T]{}
	}
}

func (r *ringBuffer[T]) at(logicalIndex int) entry[T] {
	return r.buffer[r.moduloIndex(r.tail+logicalIndex)]
}

// snapshotItem pairs a snapshot with the resource version used to index it.
type snapshotItem struct {
	resourceVersion uint64
	snapshot        OrderedLister
}

func newSnapshotRing(initialCapacity int) *ringBuffer[snapshotItem] {
	return newRingBuffer(initialCapacity, func(item snapshotItem) uint64 {
		return item.resourceVersion
	})
}

func (r *ringBuffer[T]) replaceLatest(item T) {
	if r.size == 0 {
		panic("ringBuffer.replaceLatest called on empty buffer")
	}
	r.buffer[r.moduloIndex(r.head-1)] = entry[T]{revision: r.revisionOf(item), item: item}
}

// Add appends an item while preserving non-decreasing revision order.
func (r *ringBuffer[T]) Add(item T) {
	itemRevision := r.revisionOf(item)
	if r.size > 0 {
		latestRV := r.PeekLatest()
		switch {
		case itemRevision < latestRV:
			panic(fmt.Sprintf("snapshot with resourceVersion %d is older than the last snapshot with resourceVersion %d", itemRevision, latestRV))
		case itemRevision == latestRV:
			r.replaceLatest(item)
			return
		}
	}

	r.ensureCapacity(r.size + 1)
	r.Append(item)
}
