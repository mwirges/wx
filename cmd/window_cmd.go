package cmd

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/airquality"
	"github.com/mwirges/wx/internal/astro"
	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/config"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/nowcast"
	"github.com/mwirges/wx/internal/output"
	"github.com/mwirges/wx/internal/provider"
	"github.com/mwirges/wx/internal/window"
)

func windowCommand() *cli.Command {
	return &cli.Command{
		Name:    "window",
		Aliases: []string{"outdoors", "run"},
		Usage:   "rank the best upcoming 60–90m outdoor activity windows",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.StringFlag{
				Name:    "activity",
				Aliases: []string{"a"},
				Value:   "general",
				Usage:   "activity profile: general, run, walk, golf, bike",
			},
			&cli.IntFlag{
				Name:  "hours",
				Value: 24,
				Usage: "upcoming hours to evaluate (default 24)",
			},
			&cli.StringFlag{
				Name:    "units",
				Aliases: []string{"u"},
				Usage:   "units: imperial or metric",
			},
			&cli.StringFlag{
				Name:    "provider",
				Aliases: []string{"p"},
				Usage:   "weather provider to use: nws or openmeteo",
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
		Action: runWindow,
	}
}

func runWindow(c *cli.Context) error {
	ctx, cancel := context.WithTimeout(commandContext(c), 25*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()

	forceJSON := c.Bool("json")
	noCache := c.Bool("no-cache")
	activityRaw := c.String("activity")
	unitsRaw := c.String("units")
	unitsExplicit := c.IsSet("units")
	provFlag := c.String("provider")
	provExplicit := c.IsSet("provider")
	hours := c.Int("hours")
	locInput := c.String("location")

	var locParts []string
	args := c.Args().Slice()
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--location" || arg == "-l":
			if i+1 < len(args) {
				locParts = append(locParts, args[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--location="):
			locParts = append(locParts, strings.TrimPrefix(arg, "--location="))
		case arg == "--activity" || arg == "-a":
			if i+1 < len(args) {
				activityRaw = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "--activity="):
			activityRaw = strings.TrimPrefix(arg, "--activity=")
		case arg == "--units" || arg == "-u":
			if i+1 < len(args) {
				unitsRaw = args[i+1]
				unitsExplicit = true
				i++
			}
		case strings.HasPrefix(arg, "--units="):
			unitsRaw = strings.TrimPrefix(arg, "--units=")
			unitsExplicit = true
		case arg == "--provider" || arg == "-p":
			if i+1 < len(args) {
				provFlag = args[i+1]
				provExplicit = true
				i++
			}
		case strings.HasPrefix(arg, "--provider="):
			provFlag = strings.TrimPrefix(arg, "--provider=")
			provExplicit = true
		case arg == "--hours":
			if i+1 < len(args) {
				if n, err := strconv.Atoi(args[i+1]); err == nil {
					hours = n
				}
				i++
			}
		case strings.HasPrefix(arg, "--hours="):
			if n, err := strconv.Atoi(strings.TrimPrefix(arg, "--hours=")); err == nil {
				hours = n
			}
		case arg == "--json" || arg == "-j":
			forceJSON = true
		case arg == "--no-cache":
			noCache = true
		case !strings.HasPrefix(arg, "-"):
			locParts = append(locParts, arg)
		}
	}

	act, err := window.NormalizeActivity(activityRaw)
	if err != nil {
		return err
	}
	if hours <= 0 {
		hours = 24
	}
	if hours > 48 {
		hours = 48
	}

	if locInput == "" && len(locParts) > 0 {
		locInput = strings.Join(locParts, " ")
	}
	if locInput == "" {
		locInput = cfg.DefaultLocation
	}
	resolvedInput := cfg.ResolveLocation(locInput)

	ch := initCache(noCache)
	loc, err := location.Resolve(ctx, resolvedInput, ch)
	if err != nil {
		return err
	}

	if cfgLoaded && loc.DisplayName != "" {
		if cfg.AddRecent(loc.DisplayName) {
			if cfgPath, pathErr := config.Path(); pathErr == nil {
				_ = config.Save(cfgPath, cfg)
			}
		}
	}

	units := cfg.GetEffectiveUnits(resolvedInput, locInput, loc.DisplayName)
	if unitsExplicit && unitsRaw != "" {
		units = unitsRaw
	}
	if units == "" {
		units = "imperial"
	}

	prefProv := provFlag
	if prefProv == "" {
		prefProv = cfg.GetEffectiveProvider(resolvedInput, locInput, loc.DisplayName)
	}
	prov, err := provider.ForLocationWithPreference(loc, prefProv)
	if err != nil {
		return err
	}

	report, err := BuildWindowReport(ctx, prov, !provExplicit, loc, ch, act, units, hours)
	if err != nil {
		return err
	}

	return output.RenderWindow(report, output.WindowOptions{
		ForceJSON: forceJSON,
		Units:     units,
	})
}

// BuildWindowReport fetches hourly, nowcast, air quality, and astronomy telemetry
// concurrently and computes ranked outdoor activity windows.
func BuildWindowReport(ctx context.Context, prov provider.WeatherProvider, allowFallback bool, loc location.Location, ch *cache.Cache, act models.ActivityType, units string, hours int) (*models.WindowReport, error) {
	var (
		wg     sync.WaitGroup
		fc     *models.Forecast
		fcErr  error
		cond   *models.CurrentConditions
		nc     *models.Nowcast
		aq     *models.AirQuality
		astRes *models.Astronomy
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		fc, fcErr = prov.Forecast(ctx, loc, true, ch)
		if fcErr != nil && allowFallback {
			if fb, fbErr := provider.FallbackForLocation(loc, prov.Name()); fbErr == nil {
				fc, fcErr = fb.Forecast(ctx, loc, true, ch)
			}
		}
	}()
	go func() {
		defer wg.Done()
		cond, _ = prov.CurrentConditions(ctx, loc, ch)
	}()
	go func() {
		defer wg.Done()
		nc, _ = nowcast.Fetch(ctx, loc.Lat, loc.Lon, loc.DisplayName, ch)
	}()
	go func() {
		defer wg.Done()
		aq, _ = airquality.Fetch(ctx, loc.Lat, loc.Lon, ch)
	}()

	if loc.Lat != 0 || loc.Lon != 0 {
		astRes, _ = astro.Calculate(loc.Lat, loc.Lon, time.Now())
	}
	wg.Wait()

	if fcErr != nil {
		return nil, fmt.Errorf("hourly forecast: %w", fcErr)
	}
	if fc == nil || len(fc.Periods) == 0 {
		return nil, fmt.Errorf("no hourly forecast periods available")
	}

	periods := fc.Periods
	if hours > 0 && len(periods) > hours {
		periods = periods[:hours]
	}

	return window.Analyze(window.Input{
		Location:   loc.DisplayName,
		Latitude:   loc.Lat,
		Longitude:  loc.Lon,
		Hourly:     periods,
		Conditions: cond,
		Nowcast:    nc,
		AirQuality: aq,
		Astronomy:  astRes,
		Activity:   act,
		Units:      units,
		Now:        time.Now(),
	}), nil
}
