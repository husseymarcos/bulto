package buyervisit

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"app/intent"
	"app/models"
)

func openVisit() Visit {
	return New(models.CatalogLink{ID: 1, WorkspaceID: 1}, models.Workspace{ID: 1}, models.PriceList{ID: 1}, intent.Buyer{Unlocked: true})
}

// Two visitors wait on one cold load. The one who started it leaves.
func TestSharedLoadSurvivesTheVisitorWhoStartedIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := NewPageCache(4, 1<<20, time.Minute)
		loads := 0
		cache.loadPage = func(ctx context.Context, _ Visit) (cachedPayload, error) {
			loads++
			select {
			case <-time.After(time.Second):
				return cachedPayload{productsJSON: jsontext.Value(`[1]`)}, nil
			case <-ctx.Done():
				return cachedPayload{}, ctx.Err()
			}
		}
		type result struct {
			page CachedPage
			err  error
		}
		leaving, leave := context.WithCancel(t.Context())
		first, second := make(chan result, 1), make(chan result, 1)
		go func() {
			page, err := cache.Page(leaving, openVisit())
			first <- result{page, err}
		}()
		synctest.Wait()
		go func() {
			page, err := cache.Page(t.Context(), openVisit())
			second <- result{page, err}
		}()
		synctest.Wait()
		leave()

		if got := <-first; !errors.Is(got.err, context.Canceled) {
			t.Fatalf("visitor who left got err %v, want context.Canceled", got.err)
		}
		if got := <-second; got.err != nil || string(got.page.ProductsJSON) != `[1]` {
			t.Fatalf("visitor who stayed got page %s, err %v", got.page.ProductsJSON, got.err)
		}
		if loads != 1 {
			t.Fatalf("loads = %d, want one shared load", loads)
		}
		if cache.Len() != 1 {
			t.Fatalf("cached pages = %d, want 1", cache.Len())
		}
	})
}

func TestPanickingLoadReportsAnErrorAndIsNotCached(t *testing.T) {
	cache := NewPageCache(4, 1<<20, time.Minute)
	cache.loadPage = func(context.Context, Visit) (cachedPayload, error) { panic("boom") }
	if page, err := cache.Page(t.Context(), openVisit()); err == nil {
		t.Fatalf("got page %+v, want an error", page)
	}
	cache.loadPage = func(context.Context, Visit) (cachedPayload, error) {
		return cachedPayload{productsJSON: jsontext.Value(`[2]`)}, nil
	}
	page, err := cache.Page(t.Context(), openVisit())
	if err != nil || string(page.ProductsJSON) != `[2]` {
		t.Fatalf("retry got page %s, err %v", page.ProductsJSON, err)
	}
}
