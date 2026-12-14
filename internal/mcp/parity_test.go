package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mwirges/wx/internal/config"
)

func TestParityToolCatalog(t *testing.T) {
	s := testServer(t)
	_, cs := connectMCP(t, s)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tool := range res.Tools {
		got[tool.Name] = true
	}
	for _, name := range []string{
		"wx_chase", "wx_history", "wx_tropics", "wx_locations",
		"wx_briefing", "wx_flood", "wx_marine", "wx_window",
	} {
		if !got[name] {
			t.Errorf("missing parity tool %s in %v", name, got)
		}
	}
}

func TestParityTools_MockDispatchAndValidation(t *testing.T) {
	s := testServer(t)
	var called []string
	s.parity = func(_ context.Context, req parityReq) (json.RawMessage, error) {
		called = append(called, req.kind)
		switch req.kind {
		case parityChase:
			return json.RawMessage(`{"total_clusters":1,"clusters":[{"id":1}]}`), nil
		case parityHistory:
			if req.days != 10 {
				t.Errorf("days = %d, want 10", req.days)
			}
			return json.RawMessage(`{"location":"41.07, -85.14","days":[]}`), nil
		case parityTropics:
			if req.storm != "Polo" {
				t.Errorf("storm = %q, want Polo", req.storm)
			}
			return json.RawMessage(`{"tropics":{"total_active":0}}`), nil
		case parityBriefing:
			return json.RawMessage(`{"wfo":"IWX","afd":{"synopsis":"Clear"}}`), nil
		case parityFlood:
			return json.RawMessage(`{"highest_category":"None","gauges":[]}`), nil
		case parityMarine:
			return json.RawMessage(`{"inland":true,"message":"inland"}`), nil
		case parityWindow:
			if req.activity != "run" || req.hours != 12 {
				t.Errorf("window req = %+v", req)
			}
			return json.RawMessage(`{"activity":"run","headline":"Best window: 5:00-6:30 PM"}`), nil
		default:
			return nil, errString("unexpected " + req.kind)
		}
	}
	_, cs := connectMCP(t, s)

	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"wx_chase", map[string]any{"severe": true}, `"total_clusters"`},
		{"wx_history", map[string]any{"location": "41.07,-85.14", "days": 10}, `"days"`},
		{"wx_tropics", map[string]any{"storm": "Polo"}, `"tropics"`},
		{"wx_briefing", map[string]any{"location": "41.07,-85.14"}, `"IWX"`},
		{"wx_flood", map[string]any{"location": "41.07,-85.14"}, `"gauges"`},
		{"wx_marine", map[string]any{"location": "41.07,-85.14"}, `"inland"`},
		{"wx_window", map[string]any{"location": "41.07,-85.14", "activity": "run", "hours": 12}, `Best window: 5:00-6:30 PM`},
	}
	for _, tc := range cases {
		res := call(t, cs, tc.tool, tc.args)
		if res.IsError {
			t.Fatalf("%s error: %s", tc.tool, resultText(res))
		}
		if !strings.Contains(resultText(res), tc.want) {
			t.Errorf("%s body = %s, want %q", tc.tool, resultText(res), tc.want)
		}
	}
	if len(called) != len(cases) {
		t.Fatalf("called = %v", called)
	}

	// Argument validation checks
	assertCode(t, call(t, cs, "wx_history", map[string]any{"location": "41.07,-85.14", "days": 999}), "internal")
	assertCode(t, call(t, cs, "wx_window", map[string]any{"location": "41.07,-85.14", "activity": "skydiving"}), "internal")
	assertCode(t, call(t, cs, "wx_window", map[string]any{"location": "41.07,-85.14", "hours": 100}), "internal")
	assertCode(t, call(t, cs, "wx_flood", map[string]any{"location": "41.07,-85.14", "radius_km": 999}), "internal")
}

func TestParityLocationsTool(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	cfgPath := filepath.Join(dir, ".config", "wx", "config.json")
	cfg := &config.Config{
		DefaultLocation: "Fort Wayne, IN",
		Units:           "imperial",
		Favorites:       []config.LocationEntry{{Name: "Home", Value: "46802"}},
		RecentLocations: []string{"Fort Wayne, IN"},
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	s := testServer(t)
	_, cs := connectMCP(t, s)
	res := call(t, cs, "wx_locations", map[string]any{})
	if res.IsError {
		t.Fatalf("wx_locations error: %s", resultText(res))
	}
	var snap locationsSnapshot
	if err := json.Unmarshal([]byte(resultText(res)), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.DefaultLocation != "Fort Wayne, IN" || len(snap.Favorites) != 1 || snap.Favorites[0].Name != "Home" {
		t.Fatalf("unexpected locations snapshot: %+v", snap)
	}
}

func TestParityPayloadCap(t *testing.T) {
	s := testServer(t)
	s.parity = func(context.Context, parityReq) (json.RawMessage, error) {
		big := `{"pad":"` + strings.Repeat("a", ToolJSONMaxBytes+16) + `"}`
		return json.RawMessage(big), nil
	}
	_, cs := connectMCP(t, s)
	res := call(t, cs, "wx_briefing", map[string]any{"location": "41.07,-85.14"})
	assertCode(t, res, "payload_too_large")
}
