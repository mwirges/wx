package cmd

import (
	"strings"
	"testing"
)

func TestAppFlags_ExitCodeOnAlerts(t *testing.T) {
	app := NewApp()

	// Check top-level flag
	var foundTop bool
	for _, flag := range app.Flags {
		for _, name := range flag.Names() {
			if name == "exit-code-on-alerts" {
				foundTop = true
				break
			}
		}
	}
	if !foundTop {
		t.Errorf("expected --exit-code-on-alerts flag on root wx app")
	}

	// Check hourly subcommand flag
	var foundHourly, foundHourlyProvider bool
	for _, c := range app.Commands {
		if c.Name == "hourly" {
			for _, flag := range c.Flags {
				for _, name := range flag.Names() {
					if name == "exit-code-on-alerts" {
						foundHourly = true
					}
					if name == "provider" {
						foundHourlyProvider = true
					}
				}
			}
		}
	}
	if !foundHourly {
		t.Errorf("expected --exit-code-on-alerts flag on hourly command")
	}
	if !foundHourlyProvider {
		t.Errorf("expected --provider flag on hourly command")
	}

	// Check new feature subcommands and outlook --afd flag
	cmds := map[string]bool{}
	for _, c := range app.Commands {
		cmds[c.Name] = true
		if c.Name == "outlook" {
			var foundAFD bool
			for _, f := range c.Flags {
				for _, n := range f.Names() {
					if n == "afd" {
						foundAFD = true
					}
				}
			}
			if !foundAFD {
				t.Errorf("expected --afd flag on outlook command")
			}
		}
	}
	for _, want := range []string{"briefing", "window", "flood", "marine", "cache"} {
		if !cmds[want] {
			t.Errorf("expected subcommand %q registered on root app", want)
		}
	}
}

func TestAppHelp_ExitCodeOnAlerts(t *testing.T) {
	app := NewApp()
	out := captureStdout(t, func() {
		_ = app.Run([]string{"wx", "--help"})
	})
	if !strings.Contains(string(out), "--exit-code-on-alerts") {
		t.Errorf("expected --exit-code-on-alerts in wx --help output, got:\n%s", string(out))
	}
}
