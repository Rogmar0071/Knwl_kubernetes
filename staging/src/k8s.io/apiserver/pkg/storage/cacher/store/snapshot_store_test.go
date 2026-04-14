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
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"k8s.io/utils/ptr"
	"k8s.io/utils/third_party/forked/golang/btree"
)

func TestSnapshotStoreGetLessOrEqual(t *testing.T) {
	ring := newSnapshotStore(0)
	ring.Add(snapshotItem{resourceVersion: 10, snapshot: fakeOrderedLister{rv: 10}})
	ring.Add(snapshotItem{resourceVersion: 20, snapshot: fakeOrderedLister{rv: 20}})
	ring.Add(snapshotItem{resourceVersion: 30, snapshot: fakeOrderedLister{rv: 30}})
	ring.Add(snapshotItem{resourceVersion: 40, snapshot: fakeOrderedLister{rv: 40}})

	assert.Equal(t, 4, ring.Len())

	_, found := ring.GetLessOrEqual(9)
	assert.False(t, found)

	snapshot, found := ring.GetLessOrEqual(10)
	assert.True(t, found)
	assert.Equal(t, 10, snapshot.snapshot.(fakeOrderedLister).rv)

	snapshot, found = ring.GetLessOrEqual(22)
	assert.True(t, found)
	assert.Equal(t, 20, snapshot.snapshot.(fakeOrderedLister).rv)

	snapshot, found = ring.GetLessOrEqual(100)
	assert.True(t, found)
	assert.Equal(t, 40, snapshot.snapshot.(fakeOrderedLister).rv)
}

func TestSnapshotStoreReplaceSameResourceVersion(t *testing.T) {
	ring := newSnapshotStore(0)
	ring.Add(snapshotItem{resourceVersion: 10, snapshot: fakeOrderedLister{rv: 1}})
	ring.Add(snapshotItem{resourceVersion: 10, snapshot: fakeOrderedLister{rv: 2}})

	assert.Equal(t, 1, ring.Len())

	snapshot, found := ring.GetLessOrEqual(10)
	assert.True(t, found)
	assert.Equal(t, 2, snapshot.snapshot.(fakeOrderedLister).rv)
}

func TestSnapshotStorePanicsOnOlderResourceVersion(t *testing.T) {
	ring := newSnapshotStore(0)
	ring.Add(snapshotItem{resourceVersion: 20, snapshot: fakeOrderedLister{rv: 20}})

	assert.Panics(t, func() {
		ring.Add(snapshotItem{resourceVersion: 10, snapshot: fakeOrderedLister{rv: 10}})
	})
}

func TestSnapshotStoreRemoveLessWithWrapAround(t *testing.T) {
	ring := newSnapshotStore(4)
	ring.Add(snapshotItem{resourceVersion: 10, snapshot: fakeOrderedLister{rv: 10}})
	ring.Add(snapshotItem{resourceVersion: 20, snapshot: fakeOrderedLister{rv: 20}})
	ring.Add(snapshotItem{resourceVersion: 30, snapshot: fakeOrderedLister{rv: 30}})
	ring.Add(snapshotItem{resourceVersion: 40, snapshot: fakeOrderedLister{rv: 40}})

	ring.RemoveLess(30)
	assert.Equal(t, 2, ring.Len())
	assert.Equal(t, 0, ring.head)
	assert.Equal(t, 2, ring.tail)

	ring.Add(snapshotItem{resourceVersion: 50, snapshot: fakeOrderedLister{rv: 50}})
	ring.Add(snapshotItem{resourceVersion: 60, snapshot: fakeOrderedLister{rv: 60}})

	snapshot, found := ring.GetLessOrEqual(55)
	assert.True(t, found)
	assert.Equal(t, 50, snapshot.snapshot.(fakeOrderedLister).rv)

	ring.RemoveLess(50)
	assert.Equal(t, 2, ring.Len())

	_, found = ring.GetLessOrEqual(49)
	assert.False(t, found)

	snapshot, found = ring.GetLessOrEqual(50)
	assert.True(t, found)
	assert.Equal(t, 50, snapshot.snapshot.(fakeOrderedLister).rv)

	snapshot, found = ring.GetLessOrEqual(60)
	assert.True(t, found)
	assert.Equal(t, 60, snapshot.snapshot.(fakeOrderedLister).rv)
}

func TestSnapshotStoreEnsureCapacityAfterWrapAround(t *testing.T) {
	ring := newSnapshotStore(4)
	ring.Add(snapshotItem{resourceVersion: 10, snapshot: fakeOrderedLister{rv: 10}})
	ring.Add(snapshotItem{resourceVersion: 20, snapshot: fakeOrderedLister{rv: 20}})
	ring.Add(snapshotItem{resourceVersion: 30, snapshot: fakeOrderedLister{rv: 30}})
	ring.Add(snapshotItem{resourceVersion: 40, snapshot: fakeOrderedLister{rv: 40}})

	ring.RemoveLess(30)
	ring.Add(snapshotItem{resourceVersion: 50, snapshot: fakeOrderedLister{rv: 50}})
	ring.Add(snapshotItem{resourceVersion: 60, snapshot: fakeOrderedLister{rv: 60}})
	ring.Add(snapshotItem{resourceVersion: 70, snapshot: fakeOrderedLister{rv: 70}})

	assert.Equal(t, 5, ring.Len())
	assert.Len(t, ring.buffer, 8)
	assert.Equal(t, 0, ring.tail)
	assert.Equal(t, 5, ring.head)

	for _, rv := range []int{30, 40, 50, 60, 70} {
		snapshot, found := ring.GetLessOrEqual(uint64(rv))
		assert.True(t, found)
		assert.Equal(t, rv, snapshot.snapshot.(fakeOrderedLister).rv)
	}
}

func TestSnapshotStoreResetClearsState(t *testing.T) {
	ring := newSnapshotStore(2)
	ring.Add(snapshotItem{resourceVersion: 10, snapshot: fakeOrderedLister{rv: 10}})
	ring.Add(snapshotItem{resourceVersion: 20, snapshot: fakeOrderedLister{rv: 20}})

	ring.Reset()

	assert.Equal(t, 0, ring.Len())
	assert.Equal(t, 0, ring.head)
	assert.Equal(t, 0, ring.tail)
	for _, item := range ring.buffer {
		assert.Equal(t, entry[snapshotItem]{}, item)
	}
}

type benchmarkSnapshotter interface {
	Reset()
	GetLessOrEqual(rv uint64) (OrderedLister, bool)
	Add(rv uint64, indexer OrderedLister)
	RemoveLess(rv uint64)
}

// benchmarkBTreeSnapshotter preserves the original implementation shape so the
// benchmark can compare the ring-backed version against the previous btree-backed
// directory of snapshots.
type benchmarkBTreeSnapshotter struct {
	mux       sync.RWMutex
	snapshots *btree.BTree[snapshotItem]
}

func newBenchmarkBTreeSnapshotter() benchmarkSnapshotter {
	return &benchmarkBTreeSnapshotter{
		snapshots: btree.New(btreeDegree, func(a, b snapshotItem) bool {
			return a.resourceVersion < b.resourceVersion
		}),
	}
}

func (s *benchmarkBTreeSnapshotter) Reset() {
	s.mux.Lock()
	defer s.mux.Unlock()
	s.snapshots.Clear(false)
}

func (s *benchmarkBTreeSnapshotter) GetLessOrEqual(rv uint64) (OrderedLister, bool) {
	s.mux.RLock()
	defer s.mux.RUnlock()

	var result *snapshotItem
	s.snapshots.DescendLessOrEqual(snapshotItem{resourceVersion: rv}, func(rvs snapshotItem) bool {
		result = &rvs
		return false
	})
	if result == nil {
		return nil, false
	}
	return result.snapshot, true
}

func (s *benchmarkBTreeSnapshotter) Add(rv uint64, indexer OrderedLister) {
	s.mux.Lock()
	defer s.mux.Unlock()
	s.snapshots.ReplaceOrInsert(snapshotItem{resourceVersion: rv, snapshot: indexer.Clone()})
}

func (s *benchmarkBTreeSnapshotter) RemoveLess(rv uint64) {
	s.mux.Lock()
	defer s.mux.Unlock()
	for s.snapshots.Len() > 0 {
		oldest, ok := s.snapshots.Min()
		if !ok {
			break
		}
		if rv <= oldest.resourceVersion {
			break
		}
		s.snapshots.DeleteMin()
	}
}

func newBenchmarkRingSnapshotter() benchmarkSnapshotter {
	return NewSnapshotter()
}

type benchmarkScenario struct {
	name                 string
	windowSize           uint64
	getEvery             uint64
	periodicTrimMultiple *uint64
}

func BenchmarkSnapshotterMixedWorkload(b *testing.B) {
	scenarios := []benchmarkScenario{
		{
			name:       "window-128",
			windowSize: 128,
			getEvery:   8,
		},
		{
			name:       "window-4096",
			windowSize: 4096,
			getEvery:   16,
		},
		{
			name:                 "window-32768-bursty-trim",
			windowSize:           32768,
			getEvery:             32,
			periodicTrimMultiple: ptr.To[uint64](64),
		},
	}

	implementations := []struct {
		name string
		new  func() benchmarkSnapshotter
	}{
		{name: "btree", new: newBenchmarkBTreeSnapshotter},
		{name: "ring", new: newBenchmarkRingSnapshotter},
	}

	for _, scenario := range scenarios {
		for _, impl := range implementations {
			b.Run(fmt.Sprintf("%s/%s", impl.name, scenario.name), func(b *testing.B) {
				runSnapshotterMixedWorkloadBenchmark(b, impl.new(), scenario, fakeOrderedLister{rv: 1})
			})
		}
	}
}

func BenchmarkSnapshotterMixedWorkloadWithRealClone(b *testing.B) {
	type realCloneScenario struct {
		name                 string
		objects              int
		windowSize           uint64
		getEvery             uint64
		periodicTrimMultiple *uint64
	}

	scenarios := []realCloneScenario{
		{
			name:       "objects-1000/window-128",
			objects:    1000,
			windowSize: 128,
			getEvery:   8,
		},
		{
			name:       "objects-10000/window-4096",
			objects:    10000,
			windowSize: 4096,
			getEvery:   16,
		},
		{
			name:                 "objects-100000/window-32768-bursty-trim",
			objects:              100000,
			windowSize:           32768,
			getEvery:             32,
			periodicTrimMultiple: ptr.To[uint64](64),
		},
	}

	implementations := []struct {
		name string
		new  func() benchmarkSnapshotter
	}{
		{name: "btree", new: newBenchmarkBTreeSnapshotter},
		{name: "ring", new: newBenchmarkRingSnapshotter},
	}

	for _, scenario := range scenarios {
		for _, impl := range implementations {
			b.Run(fmt.Sprintf("%s/%s", impl.name, scenario.name), func(b *testing.B) {
				lister := newBenchmarkOrderedLister(scenario.objects)
				runSnapshotterMixedWorkloadBenchmark(b, impl.new(), benchmarkScenario{
					name:                 scenario.name,
					windowSize:           scenario.windowSize,
					getEvery:             scenario.getEvery,
					periodicTrimMultiple: scenario.periodicTrimMultiple,
				}, lister)
			})
		}
	}
}

func runSnapshotterMixedWorkloadBenchmark(b *testing.B, snapshots benchmarkSnapshotter, scenario benchmarkScenario, lister OrderedLister) {
	snapshots.Reset()

	// Warm the structure to the steady-state window before measuring. This
	// mirrors a long-running apiserver where the watch cache already contains a
	// large snapshot history and every event both advances the newest RV and
	// retires old snapshots.
	currentRV := uint64(1)
	for ; currentRV <= scenario.windowSize; currentRV++ {
		snapshots.Add(currentRV, lister)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		rv := currentRV + uint64(i)
		snapshots.Add(rv, lister)

		// Keep the window size bounded like watch cache snapshot retention.
		if scenario.periodicTrimMultiple == nil {
			snapshots.RemoveLess(rv - scenario.windowSize + 1)
		} else if uint64(i)%*scenario.periodicTrimMultiple == 0 {
			snapshots.RemoveLess(rv - scenario.windowSize + 1)
		}

		// Simulate exact-RV / continue lookups against older but still retained
		// versions. Use deterministic RVs to keep the benchmark stable.
		if uint64(i)%scenario.getEvery == 0 {
			_, _ = snapshots.GetLessOrEqual(rv - scenario.windowSize/2)
		}
		if uint64(i)%scenario.getEvery == scenario.getEvery/2 {
			_, _ = snapshots.GetLessOrEqual(rv - 1)
		}
	}
}

func newBenchmarkOrderedLister(objects int) OrderedLister {
	store := newBtreeStore(btreeDegree)
	for i := range objects {
		key := fmt.Sprintf("pod/%09d", i)
		value := fmt.Sprintf("value-%09d", i)
		if err := store.Add(testStorageElement(key, value, i)); err != nil {
			panic(err)
		}
	}
	return &store
}
