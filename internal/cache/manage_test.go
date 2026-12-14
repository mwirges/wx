package cache

import (
	"testing"
	"time"
)

func TestStatsAndClear(t *testing.T) {
	c := newTestCache(t)

	if err := c.Set("fresh", payload{Value: "a"}, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := c.Set("stale", payload{Value: "b"}, -time.Minute); err != nil {
		t.Fatal(err)
	}

	st, err := c.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if st.Entries != 2 || st.ExpiredEntries != 1 || st.TotalBytes == 0 {
		t.Fatalf("unexpected stats: %+v", st)
	}

	resExp, err := c.ClearWithReport(true)
	if err != nil {
		t.Fatalf("Clear(expiredOnly): %v", err)
	}
	if resExp.Removed != 1 {
		t.Fatalf("Removed expired = %d, want 1", resExp.Removed)
	}

	stAfter, err := c.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stAfter.Entries != 1 || stAfter.ExpiredEntries != 0 {
		t.Fatalf("unexpected stats after expired clear: %+v", stAfter)
	}

	resAll, err := c.ClearWithReport(false)
	if err != nil {
		t.Fatalf("Clear(all): %v", err)
	}
	if resAll.Removed != 1 {
		t.Fatalf("Removed all = %d, want 1", resAll.Removed)
	}
}
