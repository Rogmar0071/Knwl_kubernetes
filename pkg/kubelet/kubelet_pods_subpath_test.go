/*
Copyright 2024 The Kubernetes Authors.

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

package kubelet

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubecontainer "k8s.io/kubernetes/pkg/kubelet/container"
	"k8s.io/kubernetes/pkg/volume/util/hostutil"
	"k8s.io/kubernetes/pkg/volume/util/subpath"
	"k8s.io/kubernetes/test/utils/ktesting"
)

// trackingSubpath is a mock subpath.Interface that returns non-nil cleanup
// functions from PrepareSafeSubpath and tracks how many times cleanup
// was called. This is used to verify that makeMounts accumulates all
// cleanup actions rather than overwriting them.
type trackingSubpath struct {
	cleanupCalls    atomic.Int32
	prepareCount    int
	prepareErrorAt  int // 0-indexed; -1 means no error
	safeMakeDirErr  error
}

func (ts *trackingSubpath) PrepareSafeSubpath(sub subpath.Subpath) (string, func(), error) {
	idx := ts.prepareCount
	ts.prepareCount++
	if ts.prepareErrorAt >= 0 && idx == ts.prepareErrorAt {
		return "", nil, fmt.Errorf("mock PrepareSafeSubpath error at index %d", idx)
	}
	cleanup := func() {
		ts.cleanupCalls.Add(1)
	}
	return sub.Path, cleanup, nil
}

func (ts *trackingSubpath) CleanSubPaths(podDir string, volumeName string) error {
	return nil
}

func (ts *trackingSubpath) SafeMakeDir(pathname string, base string, perm os.FileMode) error {
	return ts.safeMakeDirErr
}

func TestMakemountsSubpathCleanupAccumulation(t *testing.T) {
	logger, _ := ktesting.NewTestContext(t)

	podDir := t.TempDir()
	volPath := filepath.Join(podDir, "volumes", "disk")
	require.NoError(t, os.MkdirAll(volPath, 0755))

	// Create the subpath directories on disk so PathExists returns true
	sub1 := filepath.Join(volPath, "sub1")
	sub2 := filepath.Join(volPath, "sub2")
	sub3 := filepath.Join(volPath, "sub3")
	require.NoError(t, os.MkdirAll(sub1, 0755))
	require.NoError(t, os.MkdirAll(sub2, 0755))
	require.NoError(t, os.MkdirAll(sub3, 0755))

	tests := []struct {
		name              string
		volumeMounts      []v1.VolumeMount
		expectedCleanups  int32
		expectError       bool
		prepareErrorAt    int
	}{
		{
			name: "multiple subpath mounts all get cleanup called",
			volumeMounts: []v1.VolumeMount{
				{MountPath: "/mnt/a", Name: "disk", SubPath: "sub1"},
				{MountPath: "/mnt/b", Name: "disk", SubPath: "sub2"},
				{MountPath: "/mnt/c", Name: "disk", SubPath: "sub3"},
			},
			expectedCleanups: 3,
			prepareErrorAt:   -1,
		},
		{
			name: "single subpath mount cleanup called once",
			volumeMounts: []v1.VolumeMount{
				{MountPath: "/mnt/a", Name: "disk", SubPath: "sub1"},
			},
			expectedCleanups: 1,
			prepareErrorAt:   -1,
		},
		{
			name: "no subpath mounts no cleanup needed",
			volumeMounts: []v1.VolumeMount{
				{MountPath: "/mnt/a", Name: "disk"},
			},
			expectedCleanups: 0,
			prepareErrorAt:   -1,
		},
		{
			name: "error on third mount still cleans up first two",
			volumeMounts: []v1.VolumeMount{
				{MountPath: "/mnt/a", Name: "disk", SubPath: "sub1"},
				{MountPath: "/mnt/b", Name: "disk", SubPath: "sub2"},
				{MountPath: "/mnt/c", Name: "disk", SubPath: "sub3"},
			},
			expectedCleanups: 2,
			expectError:      true,
			prepareErrorAt:   2,
		},
		{
			name: "error on first mount returns zero cleanups",
			volumeMounts: []v1.VolumeMount{
				{MountPath: "/mnt/a", Name: "disk", SubPath: "sub1"},
				{MountPath: "/mnt/b", Name: "disk", SubPath: "sub2"},
			},
			expectedCleanups: 0,
			expectError:      true,
			prepareErrorAt:   0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tracker := &trackingSubpath{
				prepareErrorAt: tc.prepareErrorAt,
			}

			container := v1.Container{
				VolumeMounts: tc.volumeMounts,
			}

			// FakeHostUtil with the subpath directories registered so PathExists returns true
			fhu := hostutil.NewFakeHostUtil(map[string]hostutil.FileType{
				sub1: hostutil.FileTypeDirectory,
				sub2: hostutil.FileTypeDirectory,
				sub3: hostutil.FileTypeDirectory,
			})

			podVolumes := kubecontainer.VolumeMap{
				"disk": kubecontainer.VolumeInfo{Mounter: &stubVolume{path: volPath}},
			}

			pod := v1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					UID: "test-pod-uid",
				},
				Spec: v1.PodSpec{},
			}

			_, cleanupAction, err := makeMounts(logger, &pod, podDir, &container, "fakepod", "", []string{""}, podVolumes, fhu, tracker, nil, false, nil)

			if tc.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}

			// Call the cleanup action returned by makeMounts
			assert.NotNil(t, cleanupAction, "cleanupAction should never be nil")
			cleanupAction()

			assert.Equal(t, tc.expectedCleanups, tracker.cleanupCalls.Load(),
				"expected %d cleanup calls but got %d", tc.expectedCleanups, tracker.cleanupCalls.Load())
		})
	}
}
