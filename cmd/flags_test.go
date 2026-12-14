package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/urfave/cli/v2"
)

func TestParseSubcommandArgs_TrailingFlags(t *testing.T) {
	app := NewApp()
	ran := false
	for _, sub := range app.Commands {
		switch sub.Name {
		case "nowcast":
			sub.Action = func(c *cli.Context) error {
				ran = true
				trailing, pos := parseSubcommandArgs(c)
				if loc := argLocation(c, trailing, pos, nil); loc != "New Haven, IN" {
					t.Errorf("nowcast loc = %q, want %q", loc, "New Haven, IN")
				}
				if u := argUnits(c, trailing, nil); u != "metric" {
					t.Errorf("nowcast units = %q, want metric", u)
				}
				if !argBool(c, trailing, "json") {
					t.Error("expected --json true")
				}
				return nil
			}
		case "astro":
			sub.Action = func(c *cli.Context) error {
				ran = true
				trailing, pos := parseSubcommandArgs(c)
				if loc := argLocation(c, trailing, pos, nil); loc != "New Haven, IN" {
					t.Errorf("astro loc = %q, want %q", loc, "New Haven, IN")
				}
				if d := argString(c, trailing, "date"); d != "2026-06-21" {
					t.Errorf("astro date = %q, want 2026-06-21", d)
				}
				return nil
			}
		case "history":
			sub.Action = func(c *cli.Context) error {
				ran = true
				trailing, pos := parseSubcommandArgs(c)
				if loc := argLocation(c, trailing, pos, nil); loc != "New Haven, IN" {
					t.Errorf("history loc = %q, want %q", loc, "New Haven, IN")
				}
				if d := argInt(c, trailing, "days", 7); d != 14 {
					t.Errorf("history days = %d, want 14", d)
				}
				if u := argUnits(c, trailing, nil); u != "metric" {
					t.Errorf("history units = %q, want metric", u)
				}
				return nil
			}
		case "sounding":
			sub.Action = func(c *cli.Context) error {
				ran = true
				trailing, pos := parseSubcommandArgs(c)
				if loc := argLocation(c, trailing, pos, nil); loc != "New Haven, IN" {
					t.Errorf("sounding loc = %q, want %q", loc, "New Haven, IN")
				}
				if st := argString(c, trailing, "station"); st != "ILN" {
					t.Errorf("sounding station = %q, want ILN", st)
				}
				if u := argUnits(c, trailing, nil); u != "metric" {
					t.Errorf("sounding units = %q, want metric", u)
				}
				return nil
			}
		}
	}

	cases := [][]string{
		{"wx", "nowcast", "New Haven, IN", "--units", "metric", "--json"},
		{"wx", "astro", "New Haven, IN", "--date", "2026-06-21"},
		{"wx", "history", "New Haven, IN", "-d", "14", "-u", "metric"},
		{"wx", "sounding", "New Haven, IN", "-s", "ILN", "--units=metric"},
	}
	for _, argv := range cases {
		ran = false
		if err := app.Run(argv); err != nil {
			t.Fatalf("%v: %v", argv, err)
		}
		if !ran {
			t.Fatalf("%v did not invoke action", argv)
		}
	}
}

func TestParseRadarBBoxValidation(t *testing.T) {
	if _, err := parseRadarBBox("39.0,-86.0,42.0,-83.0"); err != nil {
		t.Fatalf("valid bbox failed: %v", err)
	}
	for _, bad := range []string{
		"39.0,-86.0,42.0,-83.0junk",
		"91.0,-86.0,92.0,-83.0",
		"39.0,-181.0,42.0,-83.0",
		"NaN,-86.0,42.0,-83.0",
		"42.0,-86.0,39.0,-83.0",
		"39.0,-86.0,42.0",
	} {
		if _, err := parseRadarBBox(bad); err == nil {
			t.Errorf("expected error for invalid bbox %q", bad)
		}
	}
}

func TestIsValidRadarProductAllSeven(t *testing.T) {
	for _, p := range []string{
		"composite-reflectivity",
		"base-reflectivity",
		"storm-relative-velocity",
		"echo-tops",
		"precip-type",
		"one-hour-precip",
		"storm-total-precip",
	} {
		if !isValidRadarProduct(p) {
			t.Errorf("isValidRadarProduct(%q) = false, want true", p)
		}
	}
}

func TestLoadConfigSafePreservesMalformed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgPath := filepath.Join(home, ".config", "wx", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	malformed := []byte("{ not valid json")
	if err := os.WriteFile(cfgPath, malformed, 0o600); err != nil {
		t.Fatal(err)
	}
	_, ok := loadConfigSafe()
	if ok {
		t.Fatal("expected loadConfigSafe ok=false for malformed config")
	}
	persistRecent(ok, "Fort Wayne, IN")
	got, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(malformed) {
		t.Fatalf("malformed config overwritten: %q", string(got))
	}
}
