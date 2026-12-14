package cmd

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/mwirges/wx/internal/cache"
)

func TestCacheCommand_StatusAndClearJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WX_CACHE_DIR", dir)

	ch, err := cache.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Set("test-key", map[string]string{"k": "v"}, 60_000_000_000); err != nil {
		t.Fatal(err)
	}

	app := NewApp()
	var statusBuf bytes.Buffer
	app.Writer = &statusBuf
	if err := app.Run([]string{"wx", "cache", "status", "--json"}); err != nil {
		t.Fatalf("cache status error: %v", err)
	}
	var st cache.Stats
	if err := json.Unmarshal(statusBuf.Bytes(), &st); err != nil {
		t.Fatalf("status JSON: %v (%s)", err, statusBuf.String())
	}
	if st.Entries != 1 {
		t.Fatalf("Entries = %d, want 1", st.Entries)
	}

	var clearBuf bytes.Buffer
	app.Writer = &clearBuf
	if err := app.Run([]string{"wx", "cache", "clear", "--json"}); err != nil {
		t.Fatalf("cache clear error: %v", err)
	}
	var res cache.ClearResult
	if err := json.Unmarshal(clearBuf.Bytes(), &res); err != nil {
		t.Fatalf("clear JSON: %v (%s)", err, clearBuf.String())
	}
	if res.Removed != 1 {
		t.Fatalf("Removed = %d, want 1", res.Removed)
	}
}
