// Package cache keeps previews: a layer around any card.Extractor, and a store in the process's memory for it. The
// store instances share through Redis is package redisstore.
package cache

import (
	"context"
	"time"
)

// Store keeps bytes under a key for a while, in a group the key belongs to. Memory and redisstore.Store are the two;
// any other that keeps the contract fits. One that wraps a shared store passes its Lock on, as a Locker, else each
// instance makes its own preview.
type Store interface {
	// Get is the value under the key; false for none.
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, group, key string, value []byte, ttl time.Duration) error
	// Delete drops the key and says how many live entries it dropped: one or none.
	Delete(ctx context.Context, key string) (int, error)
	// DeleteGroup drops every key of the group and says how many live entries it dropped.
	DeleteGroup(ctx context.Context, group string) (int, error)
}

// Locker is what a Store shared between instances also implements: it lets them agree which one makes a preview, so
// that many identical requests across instances make one. The layer looks for it on the store it is given, so a store
// that wraps a shared one passes its Lock on, else each instance makes its own preview. A store in one process needs
// none.
type Locker interface {
	// Lock takes the key's lock for ttl; false when another holds it. Release gives it back only while still held;
	// a release that fails leaves the lock to expire.
	Lock(ctx context.Context, key string, ttl time.Duration) (release func(context.Context) error, ok bool, err error)
}
