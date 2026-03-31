package etcd3

import (
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"
)

// delayLogger is a rate-limited logger that tracks how long a watchChan is blocked.
type delayLogger struct {
	interval      time.Duration
	threshold     time.Duration
	msg           string
	objectType    string
	groupResource schema.GroupResource

	// logFunc is an optional hook for testing to intercept logs.
	logFunc func(count int, timeWaiting time.Duration, window time.Duration)

	mu          sync.Mutex
	lastLogTime time.Time
	eventCount  int
	timeWaiting time.Duration
}

func newDelayLogger(interval time.Duration, threshold time.Duration, msg string, objectType string, groupResource schema.GroupResource) *delayLogger {
	return &delayLogger{
		interval:      interval,
		threshold:     threshold,
		msg:           msg,
		objectType:    objectType,
		groupResource: groupResource,
		lastLogTime:   time.Now(),
	}
}

func (l *delayLogger) recordWait(start time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.eventCount++
	l.timeWaiting += time.Since(start)

	now := time.Now()
	window := now.Sub(l.lastLogTime)
	if window >= l.interval {
		if l.timeWaiting > l.threshold {
			if l.logFunc != nil {
				l.logFunc(l.eventCount, l.timeWaiting, window)
			} else {
				klog.V(3).InfoS(l.msg,
					"objectType", l.objectType,
					"groupResource", l.groupResource,
					"eventCount", l.eventCount,
					"timeWaiting", l.timeWaiting,
					"window", window,
				)
			}
		}
		l.eventCount = 0
		l.timeWaiting = 0
		l.lastLogTime = now
	}
}
