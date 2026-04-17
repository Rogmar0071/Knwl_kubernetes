/*
Copyright 2015 The Kubernetes Authors.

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

package podautoscaler

import (
	"sync"
	"testing"
	"time"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"
	"k8s.io/kubernetes/pkg/controller/podautoscaler/monitor"
	"k8s.io/kubernetes/pkg/controller/util/selectors"
	"k8s.io/utils/ptr"

	"github.com/stretchr/testify/assert"
)

// spyWorkQueue wraps a real rate-limiting workqueue and records whether items
// were enqueued via Add (immediate) or AddRateLimited (delayed).
type spyWorkQueue struct {
	workqueue.TypedRateLimitingInterface[string]
	mu                  sync.Mutex
	addCalls            []string
	addRateLimitedCalls []string
}

func newSpyWorkQueue(resyncPeriod time.Duration) *spyWorkQueue {
	return &spyWorkQueue{
		TypedRateLimitingInterface: workqueue.NewTypedRateLimitingQueueWithConfig(
			NewDefaultHPARateLimiter(resyncPeriod),
			workqueue.TypedRateLimitingQueueConfig[string]{
				Name: "test-spy",
			},
		),
	}
}

func (s *spyWorkQueue) Add(item string) {
	s.mu.Lock()
	s.addCalls = append(s.addCalls, item)
	s.mu.Unlock()
	s.TypedRateLimitingInterface.Add(item)
}

func (s *spyWorkQueue) AddRateLimited(item string) {
	s.mu.Lock()
	s.addRateLimitedCalls = append(s.addRateLimitedCalls, item)
	s.mu.Unlock()
	s.TypedRateLimitingInterface.AddRateLimited(item)
}

func (s *spyWorkQueue) getAddCalls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]string, len(s.addCalls))
	copy(result, s.addCalls)
	return result
}

func (s *spyWorkQueue) getAddRateLimitedCalls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]string, len(s.addRateLimitedCalls))
	copy(result, s.addRateLimitedCalls)
	return result
}

func newTestEnqueueController(spy *spyWorkQueue) *HorizontalController {
	monitor.Register()
	return &HorizontalController{
		queue:        spy,
		hpaSelectors: selectors.NewBiMultimap(),
		monitor:      monitor.New(),
	}
}

func TestEnqueueHPAAddsImmediately(t *testing.T) {
	spy := newSpyWorkQueue(10 * time.Minute)
	defer spy.ShutDown()
	ctrl := newTestEnqueueController(spy)

	hpa := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-hpa",
			Namespace: "test-ns",
		},
	}
	ctrl.enqueueHPA(hpa)

	expectedKey := "test-ns/test-hpa"
	assert.Equal(t, []string{expectedKey}, spy.getAddCalls(),
		"enqueueHPA should use queue.Add for immediate processing")
	assert.Empty(t, spy.getAddRateLimitedCalls(),
		"enqueueHPA should not use queue.AddRateLimited")
}

func TestUpdateHPAEnqueueBehavior(t *testing.T) {
	baseSpec := autoscalingv2.HorizontalPodAutoscalerSpec{
		ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{
			Kind:       "Deployment",
			Name:       "my-app",
			APIVersion: "apps/v1",
		},
		MinReplicas: ptr.To[int32](1),
		MaxReplicas: 10,
		Metrics: []autoscalingv2.MetricSpec{
			{
				Type: autoscalingv2.ResourceMetricSourceType,
				Resource: &autoscalingv2.ResourceMetricSource{
					Name: v1.ResourceCPU,
					Target: autoscalingv2.MetricTarget{
						Type:               autoscalingv2.UtilizationMetricType,
						AverageUtilization: ptr.To[int32](50),
					},
				},
			},
		},
	}

	tests := []struct {
		name                 string
		oldObj               interface{}
		curObj               interface{}
		expectImmediateAdd   bool
		expectRateLimitedAdd bool
	}{
		{
			name: "spec change enqueues immediately",
			oldObj: &autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-hpa",
					Namespace: "test-ns",
				},
				Spec: baseSpec,
			},
			curObj: func() *autoscalingv2.HorizontalPodAutoscaler {
				modified := baseSpec.DeepCopy()
				modified.MaxReplicas = 20
				return &autoscalingv2.HorizontalPodAutoscaler{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-hpa",
						Namespace: "test-ns",
					},
					Spec: *modified,
				}
			}(),
			expectImmediateAdd:   true,
			expectRateLimitedAdd: false,
		},
		{
			name: "status-only change uses rate limiting",
			oldObj: &autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-hpa",
					Namespace: "test-ns",
				},
				Spec: baseSpec,
				Status: autoscalingv2.HorizontalPodAutoscalerStatus{
					CurrentReplicas: 3,
					DesiredReplicas: 3,
				},
			},
			curObj: &autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-hpa",
					Namespace: "test-ns",
				},
				Spec: baseSpec,
				Status: autoscalingv2.HorizontalPodAutoscalerStatus{
					CurrentReplicas: 5,
					DesiredReplicas: 5,
				},
			},
			expectImmediateAdd:   false,
			expectRateLimitedAdd: true,
		},
		{
			name: "metadata-only change uses rate limiting",
			oldObj: &autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-hpa",
					Namespace: "test-ns",
				},
				Spec: baseSpec,
			},
			curObj: &autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "test-hpa",
					Namespace:   "test-ns",
					Annotations: map[string]string{"key": "value"},
				},
				Spec: baseSpec,
			},
			expectImmediateAdd:   false,
			expectRateLimitedAdd: true,
		},
		{
			name: "unrecognized old object type falls back to immediate enqueue",
			oldObj: cache.DeletedFinalStateUnknown{
				Key: "test-ns/test-hpa",
				Obj: &autoscalingv2.HorizontalPodAutoscaler{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-hpa",
						Namespace: "test-ns",
					},
				},
			},
			curObj: &autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-hpa",
					Namespace: "test-ns",
				},
				Spec: baseSpec,
			},
			expectImmediateAdd:   true,
			expectRateLimitedAdd: false,
		},
		{
			name: "unrecognized new object type falls back to immediate enqueue",
			oldObj: &autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-hpa",
					Namespace: "test-ns",
				},
				Spec: baseSpec,
			},
			curObj: cache.DeletedFinalStateUnknown{
				Key: "test-ns/test-hpa",
				Obj: &autoscalingv2.HorizontalPodAutoscaler{
					ObjectMeta: metav1.ObjectMeta{
						Name:      "test-hpa",
						Namespace: "test-ns",
					},
				},
			},
			expectImmediateAdd:   true,
			expectRateLimitedAdd: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spy := newSpyWorkQueue(10 * time.Minute)
			defer spy.ShutDown()
			ctrl := newTestEnqueueController(spy)

			ctrl.updateHPA(tt.oldObj, tt.curObj)

			expectedKey := "test-ns/test-hpa"
			if tt.expectImmediateAdd {
				assert.Equal(t, []string{expectedKey}, spy.getAddCalls(),
					"expected queue.Add to be called for immediate processing")
			} else {
				assert.Empty(t, spy.getAddCalls(),
					"expected queue.Add not to be called")
			}
			if tt.expectRateLimitedAdd {
				assert.Equal(t, []string{expectedKey}, spy.getAddRateLimitedCalls(),
					"expected queue.AddRateLimited to be called for delayed processing")
			} else {
				assert.Empty(t, spy.getAddRateLimitedCalls(),
					"expected queue.AddRateLimited not to be called")
			}
		})
	}
}
