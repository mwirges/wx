package cmd

import "testing"

func TestWindowCommand_Metadata(t *testing.T) {
	c := windowCommand()
	if c.Name != "window" {
		t.Fatalf("Name = %q, want window", c.Name)
	}
	wantAliases := map[string]bool{"outdoors": true, "run": true}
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
	for _, req := range []string{"location", "l", "activity", "a", "hours", "units", "u", "provider", "p", "json", "j", "no-cache"} {
		if !flags[req] {
			t.Errorf("missing flag %q", req)
		}
	}
}
