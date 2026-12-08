package auth

import (
	"crypto/sha256"
	"sync"
	"time"
)

const (
	defaultLoginAttempts = 5
	defaultLoginWindow   = 15 * time.Minute
	maxLoginBuckets      = 10_000
)

type loginBucket struct {
	startedAt time.Time
	attempts  int
}

// loginLimiter stores only a digest of normalized login identifiers, never the
// identifier itself. Attempts are reserved before password verification so
// concurrent requests cannot bypass the per-account limit.
type loginLimiter struct {
	mu          sync.Mutex
	buckets     map[[32]byte]loginBucket
	maxAttempts int
	maxBuckets  int
	window      time.Duration
	now         func() time.Time
	lastSweep   time.Time
}

func newLoginLimiter(maxAttempts int, window time.Duration, now func() time.Time) *loginLimiter {
	if maxAttempts <= 0 {
		maxAttempts = defaultLoginAttempts
	}
	if window <= 0 {
		window = defaultLoginWindow
	}
	if now == nil {
		now = time.Now
	}
	return &loginLimiter{
		buckets:     make(map[[32]byte]loginBucket),
		maxAttempts: maxAttempts,
		maxBuckets:  maxLoginBuckets,
		window:      window,
		now:         now,
	}
}

func (l *loginLimiter) allow(normalizedIdentifier string) bool {
	now := l.now()
	key := sha256.Sum256([]byte(normalizedIdentifier))
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.lastSweep.IsZero() || now.Sub(l.lastSweep) >= time.Minute {
		for bucketKey, bucket := range l.buckets {
			if now.Sub(bucket.startedAt) >= l.window {
				delete(l.buckets, bucketKey)
			}
		}
		l.lastSweep = now
	}
	bucket, exists := l.buckets[key]
	if !exists {
		if len(l.buckets) >= l.maxBuckets {
			// Denying every new key once the table is full would let anyone lock
			// all users out by flooding distinct addresses (ADR 0029). Evict
			// instead, preferring buckets that are not yet saturated so accounts
			// already under attack stay limited.
			l.evictLocked()
		}
		bucket.startedAt = now
	} else if now.Sub(bucket.startedAt) >= l.window {
		bucket = loginBucket{startedAt: now}
	}
	if bucket.attempts >= l.maxAttempts {
		l.buckets[key] = bucket
		return false
	}
	bucket.attempts++
	l.buckets[key] = bucket
	return true
}

// evictLocked removes the oldest unsaturated bucket, or the oldest bucket when
// every bucket is saturated. The caller holds l.mu.
func (l *loginLimiter) evictLocked() {
	var oldestOpen, oldestAny [32]byte
	var openAt, anyAt time.Time
	foundOpen, foundAny := false, false
	for key, bucket := range l.buckets {
		if !foundAny || bucket.startedAt.Before(anyAt) {
			oldestAny, anyAt, foundAny = key, bucket.startedAt, true
		}
		if bucket.attempts < l.maxAttempts && (!foundOpen || bucket.startedAt.Before(openAt)) {
			oldestOpen, openAt, foundOpen = key, bucket.startedAt, true
		}
	}
	switch {
	case foundOpen:
		delete(l.buckets, oldestOpen)
	case foundAny:
		delete(l.buckets, oldestAny)
	}
}

func (l *loginLimiter) clear(normalizedIdentifier string) {
	key := sha256.Sum256([]byte(normalizedIdentifier))
	l.mu.Lock()
	delete(l.buckets, key)
	l.mu.Unlock()
}
