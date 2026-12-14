package tray

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/mwirges/wx/linux/internal/fixture"
	"github.com/mwirges/wx/linux/internal/present"
)

func TestTrayMenuHasMacEntries(t *testing.T) {
	menu := present.TrayMenu("Fort Wayne, IN", "72°", []map[string]any{{"name": "Home", "value": "Fort Wayne, IN"}}, "tactical", nil)
	labels := present.MenuLabels(menu)
	for _, want := range []string{
		"ACTIVE // FORT WAYNE, IN (72°)",
		"PINNED LOCATIONS // COMMAND GRID",
		"Home",
		"Menu Bar Format",
		present.FormatLabels["compact"],
		present.FormatLabels["standard"],
		present.FormatLabels["tactical"],
		"Open Desk Window",
		"Refresh Telemetry",
		"Quit wx",
	} {
		if !has(labels, want) {
			t.Fatalf("missing %q in %v", want, labels)
		}
	}
	numbered := NumberMenu(menu)
	flat := Flatten(numbered)
	var tactical *Node
	for _, node := range flat {
		if node.Props["label"] == present.FormatLabels["tactical"] {
			tactical = node
		}
	}
	if tactical == nil || tactical.Props["toggle-state"] != 1 {
		t.Fatalf("tactical toggle %#v", tactical)
	}
	sig := dbus.SignatureOf(Layout{})
	if sig.String() != "(ia{sv}av)" {
		t.Fatalf("signature %s", sig)
	}
	if numbered.ID != 0 {
		t.Fatalf("root id %d", numbered.ID)
	}
}

func TestTrayLabelAndIcon(t *testing.T) {
	tr := New(func() Snapshot {
		return Snapshot{Payload: fixture.Payload, Units: "imperial", Format: "standard", Location: "Fort Wayne, IN"}
	}, nil)
	if tr.StatusLabel() != " 🔴 72°" {
		t.Fatalf("label %q", tr.StatusLabel())
	}
	label, ok := tr.property(itemIface, "XAyatanaLabel")
	if !ok {
		t.Fatal("missing XAyatanaLabel")
	}
	if label.Value() != " 🔴 72°" {
		t.Fatalf("ayatana %v", label.Value())
	}
	guide, _ := tr.property(itemIface, "XAyatanaLabelGuide")
	if guide.Value() != "🔴 [WWWW] 000° ↘000mph" {
		t.Fatalf("guide %v", guide.Value())
	}
	icon, _ := tr.property(itemIface, "IconName")
	if icon.Value() != "weather-few-clouds" {
		t.Fatalf("icon %v", icon.Value())
	}
	if tr.revision != 1 {
		t.Fatalf("revision %d", tr.revision)
	}
	compact := New(func() Snapshot {
		return Snapshot{Payload: fixture.Payload, Units: "imperial", Format: "compact"}
	}, nil)
	icon, _ = compact.property(itemIface, "IconName")
	if icon.Value() != "" {
		t.Fatalf("compact icon %v", icon.Value())
	}

	// Hazard overlay & attention icon on warning payload.
	status, _ := tr.property(itemIface, "Status")
	if status.Value() != "NeedsAttention" {
		t.Fatalf("warning status %v", status.Value())
	}
	overlayName, _ := tr.property(itemIface, "OverlayIconName")
	if overlayName.Value() != "emblem-important" {
		t.Fatalf("overlay icon %v", overlayName.Value())
	}
	attnName, _ := tr.property(itemIface, "AttentionIconName")
	if attnName.Value() != "dialog-warning" {
		t.Fatalf("attention icon %v", attnName.Value())
	}
	overlayPix, _ := tr.property(itemIface, "OverlayIconPixmap")
	if pixes, ok := overlayPix.Value().([]Pixmap); !ok || len(pixes) != 1 {
		t.Fatalf("overlay pixmap %#v", overlayPix.Value())
	}

	// Quiet payload clears hazard overlay/attention icons.
	quiet := New(func() Snapshot {
		return Snapshot{Payload: fixture.Quiet, Units: "imperial", Format: "standard"}
	}, nil)
	if st, _ := quiet.property(itemIface, "Status"); st.Value() != "Active" {
		t.Fatalf("quiet status %v", st.Value())
	}
	if ov, _ := quiet.property(itemIface, "OverlayIconName"); ov.Value() != "" {
		t.Fatalf("quiet overlay %v", ov.Value())
	}

	// GetGroupProperties returns requested node properties.
	m := &menuObj{tray: tr}
	rows, derr := m.GetGroupProperties([]int32{0, 1, 999}, []string{"label", "enabled"})
	if derr != nil {
		t.Fatalf("GetGroupProperties err %v", derr)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows (skipping missing id 999), got %d", len(rows))
	}
	if rows[1].Props["label"].Value() == "" {
		t.Fatalf("expected label on row 1, got %#v", rows[1].Props)
	}
}

func TestMissingHostDoesNotBlock(t *testing.T) {
	tr := New(func() Snapshot { return Snapshot{Units: "imperial", Format: "standard"} }, nil)
	done := make(chan struct{})
	go func() {
		tr.Install()
		tr.Shutdown()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("tray install blocked the caller")
	}
}

func has(labels []string, want string) bool {
	for _, label := range labels {
		if label == want {
			return true
		}
	}
	return false
}
