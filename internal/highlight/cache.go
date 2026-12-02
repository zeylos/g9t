package highlight

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"sync"
)

// Cache is an LRU cache of coloured lines. It is safe for concurrent use.
type Cache struct {
	mu      sync.Mutex
	max     int
	order   *list.List
	entries map[string]*list.Element
}

type cacheEntry struct {
	key   string
	lines [][]Span
}

// NewCache returns a cache that holds at most entries values (at least one).
func NewCache(entries int) *Cache {
	return &Cache{max: max(entries, 1), order: list.New(), entries: map[string]*list.Element{}}
}

// Get returns the lines of key and marks them as recently used.
func (c *Cache) Get(key string) ([][]Span, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*cacheEntry).lines, true
}

// Put stores the lines of key and evicts the oldest entry when the cache is full.
func (c *Cache) Put(key string, lines [][]Span) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.entries[key]; ok {
		el.Value.(*cacheEntry).lines = lines
		c.order.MoveToFront(el)
		return
	}
	c.entries[key] = c.order.PushFront(&cacheEntry{key: key, lines: lines})
	for c.order.Len() > c.max {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*cacheEntry).key)
	}
}

// Key returns a cache key from a file name and the content.
func Key(filename, content string) string {
	sum := sha256.Sum256([]byte(content))
	return filename + "\x00" + hex.EncodeToString(sum[:])
}
