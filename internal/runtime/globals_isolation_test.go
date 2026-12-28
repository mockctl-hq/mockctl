package runtime

import (
	"testing"
	"time"
)

// Batch 4 regression tests: formerly process-global stores must be isolated
// per instance (HistoryStore / OAuthTokenStore / MacroState).

func TestHistoryStoreIsolatedPerInstance(t *testing.T) {
	a, b := NewHistoryStore(), NewHistoryStore()
	a.RecordMutationWithSession("", "orders", "1", "POST", nil, map[string]any{"id": "1", "total": 10})

	if got := a.Get("orders", "1"); got.TotalRevisions != 1 {
		t.Fatalf("expected 1 revision on A, got %d", got.TotalRevisions)
	}
	if got := b.Get("orders", "1"); got.TotalRevisions != 0 {
		t.Errorf("expected no revisions on B (cross-instance leak), got %d", got.TotalRevisions)
	}

	b.Reset()
	a.Reset()
	if got := a.Get("orders", "1"); got.TotalRevisions != 0 {
		t.Errorf("expected Reset to clear A, got %d", got.TotalRevisions)
	}
}

func TestOAuthTokenStoreIsolatedPerInstance(t *testing.T) {
	a, b := NewOAuthTokenStore(), NewOAuthTokenStore()
	info := a.Register("client-1", "read:orders")

	if _, found := a.Lookup(info.AccessToken); !found {
		t.Fatal("expected token found on issuing store")
	}
	if _, found := b.Lookup(info.AccessToken); found {
		t.Errorf("expected token NOT found on other store (cross-instance leak)")
	}
}

// Batch 6 (PKS-029 §3.3): OAuth token creation/expiry uses the injected
// clock — with a frozen FakeClock a freshly issued token is not expired.
func TestOAuthTokenStoreUsesInjectedClock(t *testing.T) {
	store := NewOAuthTokenStore()
	store.SetClock(&fakeClock{}) // frozen at 2026-01-01 (engine_test.go)

	info := store.Register("client-1", "read:orders")
	if want := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); !info.CreatedAt.Equal(want) {
		t.Errorf("expected CreatedAt from injected clock %v, got %v", want, info.CreatedAt)
	}
	if _, found, expired := store.LookupStatus(info.AccessToken); !found || expired {
		t.Errorf("expected fresh token found+unexpired under frozen clock, got found=%v expired=%v", found, expired)
	}
}

func TestMacroStateIsolatedPerInstance(t *testing.T) {
	a, b := NewMacroState(), NewMacroState()
	a.Seed(42)
	b.Seed(42)

	// Same seed -> same deterministic sequence per instance.
	for i := 0; i < 5; i++ {
		va, vb := a.RandomInt(1, 1000000), b.RandomInt(1, 1000000)
		if va != vb {
			t.Fatalf("seeded instances diverged at step %d: %d != %d", i, va, vb)
		}
	}

	// Sequence counters are independent.
	_ = a.NextSequence("order", 100, 1)
	_ = a.NextSequence("order", 100, 1)
	if got := b.NextSequence("order", 100, 1); got != 100 {
		t.Errorf("expected B sequence to start at 100 independently, got %d", got)
	}
	if got := a.NextSequence("order", 100, 1); got != 102 {
		t.Errorf("expected A sequence at 102, got %d", got)
	}
}
