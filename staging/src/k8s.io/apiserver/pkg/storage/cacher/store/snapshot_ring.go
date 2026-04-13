/*
Copyright 2026 The Kubernetes Authors.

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

import "fmt"

// snapshotRing is a private helper for experimenting with a ring-buffer-backed
// implementation of Snapshotter without changing the public interface shape.
//
// The ring keeps rvSnapshot entries in logical resourceVersion order.
type snapshotRing struct {
	data []rvSnapshot
	head int
	size int
}

func newSnapshotRing(initialCapacity int) *snapshotRing {
	if initialCapacity < 0 {
		initialCapacity = 0
	}
	return &snapshotRing{
		data: make([]rvSnapshot, initialCapacity),
	}
}

func (r *snapshotRing) len() int {
	return r.size
}

func (r *snapshotRing) reset() {
	r.clearRange(0, r.size)
	r.head = 0
	r.size = 0
}

func (r *snapshotRing) add(snapshot rvSnapshot) {
	if r.size == 0 {
		r.ensureCapacity(1)
		r.set(0, snapshot)
		r.size++
		return
	}
	last := r.last()
	switch {
	case snapshot.resourceVersion < last.resourceVersion:
		panic(fmt.Sprintf("snapshot with resourceVersion %d is older than the last snapshot with resourceVersion %d", snapshot.resourceVersion, last.resourceVersion))
	case snapshot.resourceVersion == last.resourceVersion:
		r.set(r.size-1, snapshot)
	default:
		r.ensureCapacity(r.size + 1)
		r.set(r.size, snapshot)
		r.size++
	}

}

func (r *snapshotRing) getLessOrEqual(rv uint64) (OrderedLister, bool) {
	idx := r.searchLE(rv)
	if idx < 0 {
		return nil, false
	}
	return r.at(idx).snapshot, true
}

func (r *snapshotRing) removeLess(rv uint64) {
	if r.size == 0 {
		return
	}
	idx := r.searchGE(rv)
	if idx <= 0 {
		return
	}
	if idx == r.size {
		r.reset()
		return
	}
	r.clearRange(0, idx)
	r.head = r.physIndex(idx)
	r.size -= idx
}

func (r *snapshotRing) physIndex(logicalIndex int) int {
	return (r.head + logicalIndex) % len(r.data)
}

func (r *snapshotRing) at(logicalIndex int) *rvSnapshot {
	return &r.data[r.physIndex(logicalIndex)]
}

func (r *snapshotRing) set(logicalIndex int, snapshot rvSnapshot) {
	r.data[r.physIndex(logicalIndex)] = snapshot
}

func (r *snapshotRing) last() *rvSnapshot {
	if r.size == 0 {
		return nil
	}
	return &r.data[r.physIndex(r.size-1)]
}

func (r *snapshotRing) ensureCapacity(minCapacity int) {
	if len(r.data) >= minCapacity {
		return
	}
	newCap := len(r.data)
	if newCap == 0 {
		newCap = 1
	}
	for newCap < minCapacity {
		newCap *= 2
	}
	newData := make([]rvSnapshot, newCap)
	for i := 0; i < r.size; i++ {
		newData[i] = *r.at(i)
	}
	r.data = newData
	r.head = 0
}

func (r *snapshotRing) searchLE(rv uint64) int {
	left := 0
	right := r.size - 1
	for left <= right {
		mid := left + (right-left)/2
		if r.at(mid).resourceVersion <= rv {
			left = mid + 1
		} else {
			right = mid - 1
		}
	}
	return right
}

func (r *snapshotRing) searchGE(rv uint64) int {
	left := 0
	right := r.size - 1
	for left <= right {
		mid := left + (right-left)/2
		if r.at(mid).resourceVersion >= rv {
			right = mid - 1
		} else {
			left = mid + 1
		}
	}
	return left
}

// clearRange clears the range [begin, end) in the ring.
// begin and end are logical indices.
func (r *snapshotRing) clearRange(begin, end int) {
	for i := begin; i < end; i++ {
		r.set(i, rvSnapshot{})
	}
}
