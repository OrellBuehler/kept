package clock

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"time"
)

// Random is a time below limit, so that several processes do not act in step.
func Random(limit time.Duration) time.Duration {
	if limit <= 0 {
		return 0
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return time.Duration(binary.NativeEndian.Uint64(b[:]) % uint64(limit))
}

// WaitRandom waits a random time below limit, or until ctx ends.
func WaitRandom(ctx context.Context, limit time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(Random(limit)):
		return nil
	}
}
