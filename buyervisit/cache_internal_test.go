package buyervisit

import (
	"encoding/json/jsontext"
	"testing"
	"time"
)

func TestPageCacheLRUAndByteCapEviction(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cache := NewPageCache(2, 1<<20, 30*time.Second)
	cache.now = func() time.Time { return now }

	k1 := pageCacheKey{workspaceID: 1, linkID: 1, catalogVersion: 1}
	k2 := pageCacheKey{workspaceID: 1, linkID: 2, catalogVersion: 1}
	k3 := pageCacheKey{workspaceID: 1, linkID: 3, catalogVersion: 1}

	cache.mu.Lock()
	cache.putLocked(k1, cachedPayload{productsJSON: jsontext.Value(`[{"id":1}]`), categoriesJSON: jsontext.Value(`[]`)}, now)
	cache.putLocked(k2, cachedPayload{productsJSON: jsontext.Value(`[{"id":2}]`), categoriesJSON: jsontext.Value(`[]`)}, now)
	// Touch k1 so k2 becomes least-recently-used.
	cache.lru.MoveToFront(cache.items[k1])
	cache.putLocked(k3, cachedPayload{productsJSON: jsontext.Value(`[{"id":3}]`), categoriesJSON: jsontext.Value(`[]`)}, now)
	_, hasK1 := cache.items[k1]
	_, hasK2 := cache.items[k2]
	_, hasK3 := cache.items[k3]
	cache.mu.Unlock()

	if !hasK1 || hasK2 || !hasK3 {
		t.Fatalf("LRU state: hasK1=%v hasK2=%v hasK3=%v, want true/false/true", hasK1, hasK2, hasK3)
	}
	if cache.Len() != 2 {
		t.Fatalf("cache.Len() = %d, want 2", cache.Len())
	}

	// Byte-cap eviction: each payload is 12 bytes, cap is 20 bytes.
	byteBounded := NewPageCache(10, 20, time.Minute)
	byteBounded.mu.Lock()
	byteBounded.putLocked(k1, cachedPayload{productsJSON: jsontext.Value(`123456789012`)}, now)
	byteBounded.putLocked(k2, cachedPayload{productsJSON: jsontext.Value(`123456789012`)}, now)
	_, bh1 := byteBounded.items[k1]
	_, bh2 := byteBounded.items[k2]
	// Oversized single entry (> maxBytes) is skipped rather than evicting everything.
	byteBounded.putLocked(k3, cachedPayload{productsJSON: jsontext.Value(`123456789012345678901`)}, now)
	_, bh3 := byteBounded.items[k3]
	byteBounded.mu.Unlock()

	if bh1 || !bh2 || bh3 {
		t.Fatalf("byte-cap eviction: hasK1=%v hasK2=%v hasK3=%v, want false/true/false", bh1, bh2, bh3)
	}
}

func TestPageCachePutEvictsStaleVersions(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cache := NewPageCache(16, 1<<20, time.Minute)

	old := pageCacheKey{workspaceID: 1, linkID: 7, catalogVersion: 3, priceListID: 1, scope: "full", showPrices: true, currency: "ARS"}
	newer := old
	newer.catalogVersion = 4
	otherLink := pageCacheKey{workspaceID: 1, linkID: 8, catalogVersion: 3, priceListID: 1, scope: "full", showPrices: true, currency: "ARS"}

	payload := cachedPayload{productsJSON: jsontext.Value(`[]`), categoriesJSON: jsontext.Value(`[]`)}
	cache.mu.Lock()
	cache.putLocked(old, payload, now)
	cache.putLocked(otherLink, payload, now)
	cache.putLocked(newer, payload, now)
	cache.mu.Unlock()

	if cache.Len() != 2 {
		t.Fatalf("cache.Len() = %d, want 2 (stale version evicted, other link kept)", cache.Len())
	}
	cache.mu.Lock()
	_, hasOld := cache.items[old]
	_, hasNewer := cache.items[newer]
	_, hasOther := cache.items[otherLink]
	cache.mu.Unlock()
	if hasOld || !hasNewer || !hasOther {
		t.Fatalf("entries: old=%v newer=%v otherLink=%v, want false/true/true", hasOld, hasNewer, hasOther)
	}
}
