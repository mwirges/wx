package cmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/config"
)

// loadConfigSafe loads ~/.config/wx/config.json and reports whether it loaded
// cleanly. When loading fails (e.g. malformed JSON), a warning is logged to
// stderr and an empty Config is returned with ok=false so callers do not
// overwrite the user's malformed file with RecordRecent/Save.
func loadConfigSafe() (*config.Config, bool) {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		return &config.Config{}, false
	}
	if cfg == nil {
		cfg = &config.Config{}
	}
	return cfg, true
}

// persistRecent records displayName in RecentLocations only when config loaded
// cleanly, using config.RecordRecent's locked read-modify-write.
func persistRecent(cfgLoaded bool, displayName string) {
	if !cfgLoaded || displayName == "" {
		return
	}
	_ = config.RecordRecent(displayName)
}

type flagMeta struct {
	canonical string
	isBool    bool
}

// parseSubcommandArgs parses flags that appear after positional arguments in
// urfave/cli v2 (which stops flag parsing at the first non-flag argument).
// Flag definitions are read dynamically from c.Command.Flags so short aliases
// like -d (date vs days) and -s (station vs storm vs spc) map accurately.
func parseSubcommandArgs(c *cli.Context) (flags map[string]string, positional []string) {
	flags = make(map[string]string)
	meta := make(map[string]flagMeta)
	if c != nil && c.Command != nil {
		for _, f := range c.Command.Flags {
			names := f.Names()
			if len(names) == 0 {
				continue
			}
			_, isBool := f.(*cli.BoolFlag)
			canonical := names[0]
			for _, n := range names {
				meta[n] = flagMeta{canonical: canonical, isBool: isBool}
			}
		}
	}

	if c == nil {
		return flags, nil
	}
	args := c.Args().Slice()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional = append(positional, arg)
			continue
		}
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}

		trimmed := strings.TrimPrefix(arg, "--")
		if trimmed == arg {
			trimmed = strings.TrimPrefix(arg, "-")
		}

		if eq := strings.IndexByte(trimmed, '='); eq >= 0 {
			name := trimmed[:eq]
			val := trimmed[eq+1:]
			if m, ok := meta[name]; ok {
				flags[m.canonical] = val
			}
			continue
		}

		if m, ok := meta[trimmed]; ok {
			if m.isBool {
				flags[m.canonical] = "true"
			} else if i+1 < len(args) {
				flags[m.canonical] = args[i+1]
				i++
			}
		}
	}
	return flags, positional
}

func argBool(c *cli.Context, trailing map[string]string, name string) bool {
	if v, ok := trailing[name]; ok {
		return !strings.EqualFold(v, "false") && v != "0"
	}
	return c.Bool(name)
}

func argString(c *cli.Context, trailing map[string]string, name string) string {
	if v, ok := trailing[name]; ok {
		return v
	}
	return c.String(name)
}

func argInt(c *cli.Context, trailing map[string]string, name string, fallback int) int {
	if v, ok := trailing[name]; ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	if n := c.Int(name); n > 0 {
		return n
	}
	return fallback
}

func argLocation(c *cli.Context, trailing map[string]string, pos []string, cfg *config.Config) string {
	loc := argString(c, trailing, "location")
	if loc == "" && len(pos) > 0 {
		loc = strings.Join(pos, " ")
	}
	if loc == "" && cfg != nil {
		loc = cfg.DefaultLocation
	}
	return loc
}

func argUnits(c *cli.Context, trailing map[string]string, cfg *config.Config, locKeys ...string) string {
	if v, ok := trailing["units"]; ok && v != "" {
		return v
	}
	if c.IsSet("units") {
		return c.String("units")
	}
	if cfg != nil {
		return cfg.GetEffectiveUnits(locKeys...)
	}
	return "imperial"
}
