package cmd

import "testing"

func TestBriefingCommand_Metadata(t *testing.T) {
	c := briefingCommand()
	if c.Name != "briefing" {
		t.Fatalf("Name = %q, want briefing", c.Name)
	}
	wantAliases := map[string]bool{"afd": true, "hwo": true, "discussion": true}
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
	for _, req := range []string{"location", "l", "afd", "hwo", "raw", "json", "j", "no-cache"} {
		if !flags[req] {
			t.Errorf("missing flag %q", req)
		}
	}
}
