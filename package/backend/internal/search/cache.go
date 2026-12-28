package search

import (
	"crypto/sha256"
	"slices"
	"sync"
)

// Cache retains only the query digest and immutable embedding, never
// a copy of the user's text or image. Scopes and filters don't affect it.
type Cache struct {
	mu     sync.Mutex
	recent []cachedVector
}

type cachedVector struct {
	key   [32]byte
	value []float32
}

func (c *Cache) Encode(model, method, query string, encode func() ([]float32, error)) ([]float32, error) {
	key := sha256.Sum256([]byte(model + "\x00" + method + "\x00" + query))
	c.mu.Lock()
	for i, item := range c.recent {
		if item.key == key {
			copy(c.recent[1:], c.recent[:i])
			c.recent[0] = item
			c.mu.Unlock()
			return item.value, nil
		}
	}
	c.mu.Unlock()

	value, err := encode()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Simultaneous queries can finish in either order. Keep a single entry.
	c.recent = slices.DeleteFunc(c.recent, func(v cachedVector) bool { return v.key == key })
	if len(c.recent) == 64 {
		c.recent = c.recent[:63]
	}
	c.recent = slices.Insert(c.recent, 0, cachedVector{key, value})
	return value, nil
}
