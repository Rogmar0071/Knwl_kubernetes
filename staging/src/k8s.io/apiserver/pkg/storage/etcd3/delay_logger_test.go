package etcd3

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestDelayLogger(t *testing.T) {
	groupResource := schema.GroupResource{Group: "test", Resource: "pods"}
	msg := "Test message"

	tests := []struct {
		name          string
		interval      time.Duration
		threshold     time.Duration
		waits         []time.Duration
		timePassed    time.Duration
		expectLog     bool
		expectedCount int
		expectedWait  time.Duration
	}{
		{
			name:          "log when interval passed and threshold exceeded",
			interval:      1 * time.Second,
			threshold:     100 * time.Millisecond,
			waits:         []time.Duration{200 * time.Millisecond},
			timePassed:    2 * time.Second,
			expectLog:     true,
			expectedCount: 2, // 1 from waits + 1 from the triggering recordWait
			expectedWait:  200 * time.Millisecond,
		},
		{
			name:          "do not log when interval not passed",
			interval:      5 * time.Second,
			threshold:     100 * time.Millisecond,
			waits:         []time.Duration{200 * time.Millisecond},
			timePassed:    1 * time.Second,
			expectLog:     false,
		},
		{
			name:          "do not log when threshold not exceeded",
			interval:      1 * time.Second,
			threshold:     500 * time.Millisecond,
			waits:         []time.Duration{200 * time.Millisecond},
			timePassed:    2 * time.Second,
			expectLog:     false,
		},
		{
			name:          "aggregate multiple events",
			interval:      1 * time.Second,
			threshold:     100 * time.Millisecond,
			waits:         []time.Duration{100 * time.Millisecond, 200 * time.Millisecond},
			timePassed:    2 * time.Second,
			expectLog:     true,
			expectedCount: 3, // 2 from waits + 1 from the triggering recordWait
			expectedWait:  300 * time.Millisecond,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logged bool
			var logCount int
			var logTimeWaiting time.Duration

			logger := newDelayLogger(tc.interval, tc.threshold, msg, "Pod", groupResource)
			logger.logFunc = func(count int, timeWaiting time.Duration, window time.Duration) {
				logged = true
				logCount = count
				logTimeWaiting = timeWaiting
			}

			// Record waits
			for _, w := range tc.waits {
				logger.recordWait(time.Now().Add(-w))
			}

			// Simulate time passing by manipulating lastLogTime
			logger.mu.Lock()
			logger.lastLogTime = logger.lastLogTime.Add(-tc.timePassed)
			logger.mu.Unlock()

			// Trigger another recordWait to check if it logs
			logger.recordWait(time.Now())

			if logged != tc.expectLog {
				t.Errorf("expected logged=%v, got %v", tc.expectLog, logged)
			}

			if tc.expectLog {
				if logCount != tc.expectedCount {
					t.Errorf("expected count=%v, got %v", tc.expectedCount, logCount)
				}
				if logTimeWaiting < tc.expectedWait {
					t.Errorf("expected wait >= %v, got %v", tc.expectedWait, logTimeWaiting)
				}
			}
		})
	}
}
