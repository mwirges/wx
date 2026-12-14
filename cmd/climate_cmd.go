package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/climate"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/output"
	"github.com/mwirges/wx/internal/provider"
)

func climateCommand() *cli.Command {
	return &cli.Command{
		Name:    "climate",
		Aliases: []string{"normals", "records"},
		Usage:   "display NOAA 30-year climate normals (1991–2020), daily records, and departure anomalies",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.StringFlag{
				Name:    "date",
				Aliases: []string{"d"},
				Usage:   "target date in YYYY-MM-DD format (default: today)",
			},
			&cli.StringFlag{
				Name:    "units",
				Aliases: []string{"u"},
				Usage:   "units: imperial or metric",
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
		Action: runClimate,
	}
}

func runClimate(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 25*time.Second)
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

	targetDate := time.Now()
	if dateStr := argString(c, trailing, "date"); dateStr != "" {
		if parsed, err := time.ParseInLocation("2006-01-02", dateStr, time.Local); err == nil {
			targetDate = parsed
		} else {
			return fmt.Errorf("invalid date format %q, use YYYY-MM-DD: %w", dateStr, err)
		}
	}

	units := argUnits(c, trailing, cfg, resolvedInput, locInput, loc.DisplayName)

	// Fetch current conditions concurrently to compute departure anomaly if viewing today
	var obsCurrent *models.CurrentConditions
	isToday := targetDate.Format("2006-01-02") == time.Now().Format("2006-01-02")
	if isToday {
		if p, err := provider.ForLocation(loc); err == nil {
			obsCurrent, _ = p.CurrentConditions(ctx, loc, ch)
		}
	}

	report, err := climate.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, obsCurrent, targetDate, ch)
	if err != nil {
		return fmt.Errorf("fetching climate normals: %w", err)
	}

	payload := &models.ClimatePayload{
		Location: loc.DisplayName,
		Climate:  report,
	}

	return output.RenderClimateTo(commandWriter(c), payload, output.ClimateOptions{
		ForceJSON: forceJSON,
		Units:     units,
	})
}
