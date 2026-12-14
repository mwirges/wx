package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/urfave/cli/v2"
	"golang.org/x/term"

	"github.com/mwirges/wx/internal/cache"
)

var (
	styleCacheHeader = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("75"))
	styleCacheLabel  = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleCacheVal    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("252"))
	styleCacheOK     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
)

func cacheCommand() *cli.Command {
	return &cli.Command{
		Name:   "cache",
		Usage:  "inspect or clear the local wx response cache",
		Action: runCacheStatus,
		Flags: []cli.Flag{
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "force JSON output",
			},
		},
		Subcommands: []*cli.Command{
			{
				Name:    "status",
				Aliases: []string{"info", "stats"},
				Usage:   "show cache directory, entry count, expired count, and disk usage",
				Flags: []cli.Flag{
					&cli.BoolFlag{
						Name:    "json",
						Aliases: []string{"j"},
						Usage:   "force JSON output",
					},
				},
				Action: runCacheStatus,
			},
			{
				Name:    "clear",
				Aliases: []string{"purge", "clean"},
				Usage:   "remove cached entries (all or --expired only)",
				Flags: []cli.Flag{
					&cli.BoolFlag{
						Name:  "expired",
						Usage: "remove only expired cache entries",
					},
					&cli.BoolFlag{
						Name:    "json",
						Aliases: []string{"j"},
						Usage:   "force JSON output",
					},
				},
				Action: runCacheClear,
			},
		},
	}
}

func runCacheStatus(c *cli.Context) error {
	ch, err := cache.New()
	if err != nil {
		return fmt.Errorf("cache init: %w", err)
	}
	st, err := ch.Stats()
	if err != nil {
		return fmt.Errorf("cache status: %w", err)
	}

	if c.Bool("json") || !term.IsTerminal(int(os.Stdout.Fd())) {
		enc := json.NewEncoder(c.App.Writer)
		enc.SetIndent("", "  ")
		return enc.Encode(st)
	}

	w := c.App.Writer
	fmt.Fprintln(w, styleCacheHeader.Render("wx Cache Status"))
	fmt.Fprintf(w, "  %s %s\n", styleCacheLabel.Render("Directory:"), styleCacheVal.Render(st.Directory))
	fmt.Fprintf(w, "  %s %s (%d expired)\n", styleCacheLabel.Render("Entries:  "), styleCacheVal.Render(fmt.Sprintf("%d", st.Entries)), st.ExpiredEntries)
	fmt.Fprintf(w, "  %s %s\n", styleCacheLabel.Render("Size:     "), styleCacheVal.Render(formatBytes(st.TotalBytes)))
	return nil
}

func runCacheClear(c *cli.Context) error {
	ch, err := cache.New()
	if err != nil {
		return fmt.Errorf("cache init: %w", err)
	}
	res, err := ch.Clear(c.Bool("expired"))
	if err != nil {
		return fmt.Errorf("cache clear: %w", err)
	}

	if c.Bool("json") || !term.IsTerminal(int(os.Stdout.Fd())) {
		enc := json.NewEncoder(c.App.Writer)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}

	w := c.App.Writer
	fmt.Fprintln(w, styleCacheOK.Render(fmt.Sprintf("Cleared %d cache entries (%s freed) from %s", res.Removed, formatBytes(res.FreedBytes), res.Directory)))
	return nil
}

func formatBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case b >= mb:
		return fmt.Sprintf("%.2f MB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
