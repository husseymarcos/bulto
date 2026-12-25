package admin

import (
	"context"
	"sync"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/models"
)

type memberCacheKey struct{}

type memberCacheEntry struct {
	member models.WorkspaceMember
	found  bool
}

type memberCache struct {
	mu          sync.Mutex
	has         bool
	userID      int64
	workspaceID int64
	member      models.WorkspaceMember
	found       bool
	extra       map[[2]int64]memberCacheEntry
}

func (c *memberCache) get(userID, workspaceID int64) (models.WorkspaceMember, bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.has && c.userID == userID && c.workspaceID == workspaceID {
		return c.member, c.found, true
	}
	if c.extra != nil {
		if entry, ok := c.extra[[2]int64{userID, workspaceID}]; ok {
			return entry.member, entry.found, true
		}
	}
	return models.WorkspaceMember{}, false, false
}

func (c *memberCache) set(userID, workspaceID int64, member models.WorkspaceMember, found bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.has || (c.userID == userID && c.workspaceID == workspaceID) {
		c.has = true
		c.userID = userID
		c.workspaceID = workspaceID
		c.member = member
		c.found = found
		return
	}
	if c.extra == nil {
		c.extra = make(map[[2]int64]memberCacheEntry, 1)
	}
	c.extra[[2]int64{userID, workspaceID}] = memberCacheEntry{member: member, found: found}
}

// MemberCacheMiddleware attaches a per-request membership cache slot to the
// request context before Inertia runs so admin.Resolve and bootstrap.share
// share the same lookup (including negative 404 results).
type MemberCacheMiddleware struct{}

func (MemberCacheMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	ctx := context.WithValue(r.Context(), memberCacheKey{}, &memberCache{})
	return next(r.WithContext(ctx))
}

func memberCacheFrom(ctx context.Context) *memberCache {
	cache, _ := ctx.Value(memberCacheKey{}).(*memberCache)
	return cache
}

func seedMemberCache(ctx context.Context, userID, workspaceID int64, member models.WorkspaceMember, found bool) {
	if cache := memberCacheFrom(ctx); cache != nil {
		cache.set(userID, workspaceID, member, found)
	}
}

// CachedActiveMember returns the user's active membership in workspaceID,
// reusing the per-request slot seeded by admin.Resolve (including negative
// 404 results) when present, and falling back to models.ActiveMember on miss.
func CachedActiveMember(ctx context.Context, userID, workspaceID int64) (models.WorkspaceMember, bool) {
	cache := memberCacheFrom(ctx)
	if cache != nil {
		if member, found, hit := cache.get(userID, workspaceID); hit {
			return member, found
		}
	}
	member, err := models.ActiveMember(ctx, userID, workspaceID)
	if db.IsNotFound(err) {
		if cache != nil {
			cache.set(userID, workspaceID, models.WorkspaceMember{}, false)
		}
		return models.WorkspaceMember{}, false
	}
	if err != nil {
		return models.WorkspaceMember{}, false
	}
	if cache != nil {
		cache.set(userID, workspaceID, member, true)
	}
	return member, true
}
