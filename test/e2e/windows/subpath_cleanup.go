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

package windows

import (
	"context"
	"time"

	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/kubernetes/test/e2e/feature"
	"k8s.io/kubernetes/test/e2e/framework"
	e2epod "k8s.io/kubernetes/test/e2e/framework/pod"
	e2eskipper "k8s.io/kubernetes/test/e2e/framework/skipper"
	imageutils "k8s.io/kubernetes/test/utils/image"
	admissionapi "k8s.io/pod-security-admission/api"

	"github.com/onsi/ginkgo/v2"
)

// This test verifies that pods with multiple subPath volume mounts on Windows
// nodes terminate cleanly. It validates the fix for
// https://github.com/kubernetes/kubernetes/issues/112630 where leaked file
// handles from subPath preparation caused emptyDir volumes to fail cleanup,
// leaving pods stuck in Terminating state.
var _ = sigDescribe(feature.Windows, "Windows subpath cleanup", skipUnlessWindows(func() {
	f := framework.NewDefaultFramework("windows-subpath-cleanup")
	f.NamespacePodSecurityLevel = admissionapi.LevelPrivileged

	ginkgo.BeforeEach(func() {
		e2eskipper.SkipUnlessNodeOSDistroIs("windows")
	})

	ginkgo.It("pod with multiple subPath mounts should terminate cleanly", func(ctx context.Context) {
		podName := "subpath-cleanup-" + string(uuid.NewUUID())
		configMapName := "subpath-cm-" + string(uuid.NewUUID())

		ginkgo.By("creating a ConfigMap with multiple keys")
		configMap := &v1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      configMapName,
				Namespace: f.Namespace.Name,
			},
			Data: map[string]string{
				"key1": "value1",
				"key2": "value2",
				"key3": "value3",
			},
		}
		_, err := f.ClientSet.CoreV1().ConfigMaps(f.Namespace.Name).Create(ctx, configMap, metav1.CreateOptions{})
		framework.ExpectNoError(err, "creating ConfigMap")

		ginkgo.By("creating a pod with multiple subPath mounts from the ConfigMap")
		pod := &v1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: podName,
			},
			Spec: v1.PodSpec{
				NodeSelector: map[string]string{
					"kubernetes.io/os": "windows",
				},
				Containers: []v1.Container{
					{
						Name:  "test-container",
						Image: imageutils.GetE2EImage(imageutils.Pause),
						VolumeMounts: []v1.VolumeMount{
							{
								Name:      "config-volume",
								MountPath: `C:\etc\config\key1`,
								SubPath:   "key1",
							},
							{
								Name:      "config-volume",
								MountPath: `C:\etc\config\key2`,
								SubPath:   "key2",
							},
							{
								Name:      "config-volume",
								MountPath: `C:\etc\config\key3`,
								SubPath:   "key3",
							},
						},
					},
				},
				RestartPolicy: v1.RestartPolicyNever,
				Volumes: []v1.Volume{
					{
						Name: "config-volume",
						VolumeSource: v1.VolumeSource{
							ConfigMap: &v1.ConfigMapVolumeSource{
								LocalObjectReference: v1.LocalObjectReference{
									Name: configMapName,
								},
							},
						},
					},
				},
			},
		}

		pod = e2epod.NewPodClient(f).CreateSync(ctx, pod)

		ginkgo.By("deleting the pod and verifying it terminates within a reasonable time")
		err = e2epod.DeletePodWithGracePeriod(ctx, f.ClientSet, pod, 30)
		framework.ExpectNoError(err, "deleting pod")

		// Before the fix, this would time out because the kubelet holds
		// file handles on subPath directories, preventing volume cleanup.
		// The pod would stay in Terminating state indefinitely.
		err = e2epod.WaitForPodNotFoundInNamespace(ctx, f.ClientSet, podName, f.Namespace.Name, 5*time.Minute)
		framework.ExpectNoError(err, "waiting for pod to be fully deleted")
	})
}))
