package webapp

import (
	"sync"
	"time"
)

// The ways in (an issued link, a passkey, a device's proof and renewal, 添加设备) count each
// client's failures (failed): maxTries in triesWindow and that client is turned away from them
// (429) till the window is over. Modest: a person mistyping a few codes is not, a script
// guessing is. Clients as gate.ClientKey tells them (an IPv6 address by its /64).
const (
	maxTries    = 20
	triesWindow = 10 * time.Minute
)

type tries struct {
	n     int
	start time.Time
}

type limiter struct {
	mu sync.Mutex
	m  map[string]*tries
}

func (l *limiter) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.m[key]
	if t == nil || !now.Before(t.start.Add(triesWindow)) {
		t = &tries{start: now}
		l.m[key] = t
	}
	t.n++
}

func (l *limiter) blocked(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.m[key]
	return t != nil && t.n >= maxTries && now.Before(t.start.Add(triesWindow))
}

func (l *limiter) prune(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, t := range l.m {
		if !now.Before(t.start.Add(triesWindow)) {
			delete(l.m, k)
		}
	}
}
