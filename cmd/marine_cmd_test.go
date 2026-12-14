package cmd

import "testing"

func TestMarineCommand_Metadata(t *testing.T) {
	c := marineCommand()
	if c.Name != "marine" {
		t.Fatalf("Name = %q, want marine", c.Name)
	}
	wantAliases := map[string]bool{"tides": true, "tide": true, "buoy": true}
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
	for _, req := range []string{"location", "l", "radius", "r", "units", "u", "json", "j", "no-cache"} {
		if !flags[req] {
			t.Errorf("missing flag %q", req)
		}
	}
}
