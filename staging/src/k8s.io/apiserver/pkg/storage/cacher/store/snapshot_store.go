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

// snapshotItem pairs a snapshot with the resource version used to index it.
type snapshotItem struct {
	resourceVersion uint64
	snapshot        OrderedLister
}

type snapshotStore struct {
	*ringBuffer[snapshotItem]
}

func newSnapshotStore(initialCapacity int) *snapshotStore {
	return &snapshotStore{
		ringBuffer: newRingBuffer(initialCapacity, func(item snapshotItem) uint64 {
			return item.resourceVersion
		}),
	}
}

func (s *snapshotStore) Reset() {
	s.RebaseHistory()
}

func (s *snapshotStore) replaceLatest(item snapshotItem) {
	if s.size == 0 {
		panic("snapshotStore.replaceLatest called on empty buffer")
	}
	s.buffer[s.moduloIndex(s.head-1)] = entry[snapshotItem]{revision: item.resourceVersion, item: item}
}

// Add appends a snapshot while preserving non-decreasing resourceVersion order.
func (s *snapshotStore) Add(item snapshotItem) {
	itemRevision := item.resourceVersion
	if s.size > 0 {
		latestRV := s.PeekLatest()
		switch {
		case itemRevision < latestRV:
			panic(fmt.Sprintf("snapshot with resourceVersion %d is older than the last snapshot with resourceVersion %d", itemRevision, latestRV))
		case itemRevision == latestRV:
			s.replaceLatest(item)
			return
		}
	}

	s.ensureCapacity(s.size + 1)
	s.Append(item)
}
