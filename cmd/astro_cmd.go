package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/astro"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/output"
)

func astroCommand() *cli.Command {
	return &cli.Command{
		Name:    "astro",
		Aliases: []string{"ephemeris", "sun", "moon"},
		Usage:   "display solar elevation arc, twilight horizons, golden hour, and lunar ephemeris",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.StringFlag{
				Name:    "date",
				Aliases: []string{"d"},
				Usage:   "calculation date in YYYY-MM-DD format (default: today)",
			},
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "force JSON output",
			},
			&cli.BoolFlag{
				Name:  "no-cache",
				Usage: "bypass the local cache",
			},
		},
		Action: runAstro,
	}
}

func runAstro(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 20*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()
	trailing, pos := parseSubcommandArgs(c)
	forceJSON := argBool(c, trailing, "json")
	noCache := argBool(c, trailing, "no-cache")

	ch := initCache(noCache)

	locInput := argLocation(c, trailing, pos, cfg)
	resolvedInput := cfg.ResolveLocation(locInput)

	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}

	persistRecent(cfgLoaded, loc.DisplayName)

	calcTime := time.Now()
	if dateStr := argString(c, trailing, "date"); dateStr != "" {
		if parsed, err := time.ParseInLocation("2006-01-02", dateStr, time.Local); err == nil {
			calcTime = parsed
		} else {
			return fmt.Errorf("invalid date format %q, use YYYY-MM-DD: %w", dateStr, err)
		}
	}

	astronomy, err := astro.Calculate(loc.Lat, loc.Lon, calcTime)
	if err != nil {
		return fmt.Errorf("calculating astronomical ephemeris: %w", err)
	}
	enrichAstroSpaceWeather(ctx, loc, ch, astronomy)

	payload := &models.AstroPayload{
		Location:     loc.DisplayName,
		Latitude:     loc.Lat,
		Longitude:    loc.Lon,
		CalculatedAt: calcTime,
		Astronomy:    astronomy,
	}

	return output.RenderAstroTo(commandWriter(c), payload, output.AstroOptions{
		ForceJSON: forceJSON,
	})
}
