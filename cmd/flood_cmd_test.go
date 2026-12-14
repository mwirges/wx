package cmd

import "testing"

func TestFloodCommand_Metadata(t *testing.T) {
	c := floodCommand()
	if c.Name != "flood" {
		t.Fatalf("Name = %q, want flood", c.Name)
	}
	wantAliases := map[string]bool{"river": true, "gauges": true}
	for _, a := range c.Aliases {
		delete(wantAliases, a)
	}
	if len(wantAliases) != 0 {
		t.Fatalf("missing aliases: %v", wantAliases)
	}
	flags := map[string]bool{}
	for _, f := range c.Flags {
		for _, n := range f.Names() {
			flags[n] = true
		}
	}
	for _, req := range []string{"location", "l", "radius", "r", "limit", "units", "u", "json", "j", "no-cache"} {
		if !flags[req] {
			t.Errorf("missing flag %q", req)
		}
	}
}
