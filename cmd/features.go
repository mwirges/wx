package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/config"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/models"
	"github.com/mwirges/wx/internal/spacewx"
	"github.com/mwirges/wx/internal/window"
)

func featureCommands() []*cli.Command {
	return []*cli.Command{
		briefingCommand(),
		windowCommand(),
		floodCommand(),
		marineCommand(),
		cacheCommand(),
	}
}

func loadConfigSafe() (*config.Config, bool) {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		return &config.Config{}, false
	}
	if cfg == nil {
		return &config.Config{}, true
	}
	return cfg, true
}

func initCache(noCache bool) *cache.Cache {
	if noCache {
		return cache.NewNoOp()
	}
	ch, err := cache.New()
	if err != nil {
		return cache.NewNoOp()
	}
	return ch
}

func attachOutdoorWindow(cond *models.CurrentConditions, fc *models.Forecast, loc location.Location, units string) {
	if fc == nil {
		return
	}
	hourly := fc.Hourly
	if len(hourly) == 0 {
		hourly = fc.Periods
	}
	if len(hourly) == 0 {
		return
	}
	var nc *models.Nowcast
	var aq *models.AirQuality
	var ast *models.Astronomy
	if cond != nil {
		nc = cond.Nowcast
		aq = cond.AirQuality
		ast = cond.Astronomy
	}
	rep := window.Analyze(window.Input{
		Location:   loc.DisplayName,
		Latitude:   loc.Lat,
		Longitude:  loc.Lon,
		Hourly:     hourly,
		Conditions: cond,
		Nowcast:    nc,
		AirQuality: aq,
		Astronomy:  ast,
		Activity:   models.ActivityGeneral,
		Units:      units,
		Now:        time.Now(),
	})
	if rep != nil && rep.BestWindow != nil {
		fc.OutdoorWindow = rep.BestWindow
	}
}

func enrichAstroSpaceWeather(ctx context.Context, loc location.Location, ch *cache.Cache, ast *models.Astronomy) {
	if ast == nil {
		return
	}
	swCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if sw, err := spacewx.Fetch(swCtx, loc.Lat, nil, ch); err == nil && sw != nil {
		ast.SpaceWeather = sw
	}
}
