package cmd

import (
	"context"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/urfave/cli/v2"
	"golang.org/x/term"

	"github.com/mwirges/wx/internal/cache"
	"github.com/mwirges/wx/internal/config"
	"github.com/mwirges/wx/internal/location"
	"github.com/mwirges/wx/internal/radar"
)

func radarCommand() *cli.Command {
	return &cli.Command{
		Name:  "radar",
		Usage: "display radar for the current or specified location",
		Description: "Renders NEXRAD radar in the terminal using half-block characters.\n" +
			"Current conditions use the NWS MRMS WMS; loop frames use Iowa State IEM.\n" +
			"Requires a truecolor terminal (iTerm2, VS Code, modern xterm, etc.).",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank for auto-detect",
			},
			&cli.StringFlag{
				Name:    "station",
				Aliases: []string{"s"},
				Usage:   "NEXRAD station ID to center radar on (e.g. KIWX, KMKE); overrides --location",
			},
			&cli.BoolFlag{
				Name:    "interactive",
				Aliases: []string{"i"},
				Usage:   "interactive mode: change product, zoom, and loop with keyboard shortcuts",
			},
			&cli.BoolFlag{
				Name:    "loop",
				Aliases: []string{"L"},
				Usage:   "animate recent frames as a radar loop (Ctrl+C to exit)",
			},
			&cli.IntFlag{
				Name:  "frames",
				Value: 6,
				Usage: "number of frames to fetch for --loop",
			},
			&cli.IntFlag{
				Name:  "interval",
				Value: 600,
				Usage: "milliseconds between loop frames",
			},
			&cli.StringFlag{
				Name:  "product",
				Value: string(radar.ProductCompositeReflectivity),
				Usage: "radar product: composite-reflectivity, base-reflectivity, storm-relative-velocity, echo-tops, precip-type, one-hour-precip, storm-total-precip",
			},
			&cli.Float64Flag{
				Name:  "radius",
				Value: 200,
				Usage: "km radius around the location center",
			},
			&cli.StringFlag{
				Name:  "bbox",
				Usage: "bounding box in 'minLat,minLon,maxLat,maxLon' format; overrides --radius",
			},
			&cli.BoolFlag{
				Name:  "no-cache",
				Usage: "bypass the local cache",
			},
			&cli.BoolFlag{
				Name:  "no-inline",
				Usage: "force half-block rendering even when the terminal supports inline images",
			},
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "output radar frame data as JSON (base64 PNG)",
			},
			&cli.BoolFlag{
				Name:  "no-labels",
				Usage: "do not overlay city labels on radar image in JSON or inline modes",
			},
			&cli.BoolFlag{
				Name:  "raw",
				Usage: "fetch raw transparent radar imagery without background map or labels",
			},
			&cli.IntFlag{
				Name:  "pixels",
				Usage: "long edge of the radar image in pixels (default 1600)",
			},
			&cli.StringFlag{
				Name:  "save",
				Usage: "save radar image directly to a PNG file path",
			},
			&cli.StringFlag{
				Name:  "save-gif",
				Usage: "save animated radar loop directly to a GIF file path",
			},
		},
		Action: radarAction,
	}
}

func radarAction(c *cli.Context) error {
	outW := commandWriter(c)
	isTTY := writerIsTTY(outW)
	if !isTTY && !c.Bool("json") && c.String("save") == "" && c.String("save-gif") == "" {
		return fmt.Errorf("radar rendering requires a TTY (use --json for machine-readable output, --save to write PNG, or --save-gif to write animated GIF) — pipe output is not supported")
	}

	termW, termH := 120, 40
	if isTTY {
		if f, ok := outW.(*os.File); ok {
			if w, h, err := term.GetSize(int(f.Fd())); err == nil {
				termW, termH = w, h
			}
		}
	}

	ctx, cancel := context.WithTimeout(commandContext(c), 120*time.Second)
	defer cancel()

	cfg, cfgLoaded := loadConfigSafe()

	var (
		ch  *cache.Cache
		err error
	)
	if c.Bool("no-cache") {
		ch = cache.NewNoOp()
	} else {
		ch, err = cache.New()
		if err != nil {
			ch = cache.NewNoOp()
		}
	}

	var customBBox *radar.BBox
	if bboxStr := c.String("bbox"); bboxStr != "" {
		parsed, err := parseRadarBBox(bboxStr)
		if err != nil {
			return err
		}
		customBBox = parsed
	}

	locInput := c.String("location")
	if locInput == "" && c.Args().Present() {
		locInput = c.Args().First()
	}

	var (
		loc           location.Location
		resolvedInput string
	)
	if customBBox != nil && locInput == "" && c.String("station") == "" {
		centerLat := (customBBox.MinLat + customBBox.MaxLat) / 2
		centerLon := (customBBox.MinLon + customBBox.MaxLon) / 2
		loc = location.Location{
			Lat:         centerLat,
			Lon:         centerLon,
			CountryCode: "US",
			DisplayName: fmt.Sprintf("%.2f, %.2f", centerLat, centerLon),
		}
	} else {
		if locInput == "" {
			locInput = cfg.DefaultLocation
		}
		resolvedInput = cfg.ResolveLocation(locInput)
		var err error
		loc, err = location.Resolve(ctx, resolvedInput, ch)
		if err != nil {
			return err
		}

		persistRecent(cfgLoaded, loc.DisplayName)
	}

	prov, err := radar.ForLocation(loc)
	if err != nil {
		return err
	}

	// If a station ID was provided, override the center location with the
	// station's coordinates. The provider selection above uses the resolved
	// loc for country-code matching; we type-assert to StationLookup after.
	stationID := c.String("station")
	if stationID == "" {
		stationID = cfg.GetEffectiveRadarStation(resolvedInput, locInput, loc.DisplayName)
	}
	if stationID != "" {
		sl, ok := prov.(radar.StationLookup)
		if !ok {
			return fmt.Errorf("radar provider %q does not support station lookup", prov.Name())
		}
		st, err := sl.LookupStation(ctx, stationID, ch)
		if err != nil {
			return fmt.Errorf("station lookup: %w", err)
		}
		loc.Lat = st.Lat
		loc.Lon = st.Lon
		loc.DisplayName = fmt.Sprintf("%s — %s", st.ID, st.Name)
	}

	product := radar.NormalizeProduct(c.String("product"))
	if !c.IsSet("product") {
		if p := cfg.GetEffectiveRadarProduct(resolvedInput, locInput, loc.DisplayName); p != "" {
			product = radar.NormalizeProduct(p)
		}
	}

	radius := c.Float64("radius")
	if !c.IsSet("radius") {
		if r := cfg.GetEffectiveRadarRadius(resolvedInput, locInput, loc.DisplayName); r > 0 {
			radius = r
		}
	}

	opts := radar.Options{
		Product:  product,
		RadiusKM: radius,
		Raw:      c.Bool("raw"),
		BBox:     customBBox,
		Pixels:   c.Int("pixels"),
	}

	saveGifPath := c.String("save-gif")
	savePath := c.String("save")
	if savePath != "" && strings.HasSuffix(strings.ToLower(savePath), ".gif") && saveGifPath == "" {
		saveGifPath = savePath
		savePath = ""
	}

	if saveGifPath != "" {
		nFrames := c.Int("frames")
		if nFrames <= 0 {
			nFrames = 8
		}
		interval := c.Int("interval")
		if interval <= 0 {
			interval = 500
		}
		fmt.Fprintf(os.Stderr, "Fetching %d radar frames for animated GIF…\n", nFrames)
		frames, err := prov.RecentFrames(ctx, loc, opts, nFrames, ch)
		if err != nil {
			return fmt.Errorf("radar loop: %w", err)
		}
		if len(frames) == 0 {
			return fmt.Errorf("no radar frames available to export")
		}

		var imgs []image.Image
		for _, f := range frames {
			img := f.Img
			if !opts.Raw && !c.Bool("no-labels") {
				img = radar.DrawCityLabels(img, f.BBox)
			}
			imgs = append(imgs, img)
		}

		gifBytes, err := radar.EncodeGIF(imgs, interval)
		if err != nil {
			return fmt.Errorf("encode gif: %w", err)
		}
		if err := os.WriteFile(saveGifPath, gifBytes, 0644); err != nil {
			return fmt.Errorf("save gif: %w", err)
		}
		fmt.Fprintf(os.Stderr, "Saved animated radar loop (%d frames) to %s\n", len(frames), saveGifPath)
		return nil
	}

	if savePath != "" {
		frame, err := prov.CurrentFrame(ctx, loc, opts, ch)
		if err != nil {
			return fmt.Errorf("radar: %w", err)
		}
		img := frame.Img
		if !opts.Raw && !c.Bool("no-labels") {
			img = radar.DrawCityLabels(img, frame.BBox)
		}
		pngBytes, err := radar.EncodePNG(img)
		if err != nil {
			return fmt.Errorf("encode png: %w", err)
		}
		if err := os.WriteFile(savePath, pngBytes, 0644); err != nil {
			return fmt.Errorf("save image: %w", err)
		}
		fmt.Fprintf(os.Stderr, "Saved radar image to %s\n", savePath)
		return nil
	}

	mode := radar.DetectTerminal()
	if c.Bool("no-inline") {
		mode = radar.TermHalfBlock
	}

	if c.Bool("json") {
		return runRadarJSONTo(ctx, outW, prov, loc, opts, c.String("station"), c.Bool("no-labels"), c.Bool("loop"), c.Int("frames"), ch)
	}

	// Interactive mode — full TUI with keyboard controls.
	if c.Bool("interactive") {
		icfg := radar.InteractiveConfig{
			Loc:       loc,
			Provider:  prov,
			Cache:     ch,
			Product:   opts.Product,
			RadiusKM:  opts.RadiusKM,
			TermMode:  mode,
			NumFrames: c.Int("frames"),
		}
		m := radar.NewInteractiveModel(icfg)
		p := tea.NewProgram(m, tea.WithAltScreen())
		finalModel, err := p.Run()
		if err == nil && cfgLoaded {
			if im, ok := finalModel.(radar.InteractiveModel); ok {
				locKey := loc.DisplayName
				if locKey == "" {
					locKey = resolvedInput
				}
				if locKey != "" {
					settings, _ := cfg.GetLocationSettings(locKey)
					settings.DefaultRadarProduct = string(im.Product())
					settings.DefaultRadarRadius = im.Radius()
					cfg.SetLocationSettings(locKey, settings)
					if cfgPath, pathErr := config.Path(); pathErr == nil {
						_ = config.Save(cfgPath, cfg)
					}
				}
			}
		}
		return err
	}

	renderOpts := radar.RenderOptions{
		TermWidth:  termW,
		TermHeight: termH,
		Mode:       mode,
	}

	if c.Bool("loop") {
		return runRadarLoop(ctx, prov, loc, opts, renderOpts,
			c.Int("frames"), c.Int("interval"), ch)
	}

	frame, err := prov.CurrentFrame(ctx, loc, opts, ch)
	if err != nil {
		return fmt.Errorf("radar: %w", err)
	}
	return radar.RenderFrame(outW, frame, loc.DisplayName, renderOpts)
}

func runRadarLoop(
	ctx context.Context,
	prov radar.Provider,
	loc location.Location,
	opts radar.Options,
	renderOpts radar.RenderOptions,
	nFrames, intervalMS int,
	ch *cache.Cache,
) error {
	fmt.Fprintf(os.Stderr, "Fetching %d radar frames…\n", nFrames)

	frames, err := prov.RecentFrames(ctx, loc, opts, nFrames, ch)
	if err != nil {
		return fmt.Errorf("radar loop: %w", err)
	}

	// Enter alternate screen so we don't trash the user's scrollback.
	fmt.Print("\033[?1049h")
	defer fmt.Print("\033[?1049l\033[?25h") // exit alternate screen + restore cursor

	// Hide cursor while animating.
	fmt.Print("\033[?25l")

	// Handle Ctrl+C gracefully.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)

	if intervalMS <= 0 {
		intervalMS = 500
	}
	ticker := time.NewTicker(time.Duration(intervalMS) * time.Millisecond)
	defer ticker.Stop()

	i := 0
	for {
		// Render current frame.
		fmt.Print("\033[H") // cursor home (overwrite, no flicker)
		if err := radar.RenderFrame(os.Stdout, frames[i], loc.DisplayName, renderOpts); err != nil {
			return err
		}
		hint := fmt.Sprintf("  Frame %d/%d  ·  Ctrl+C to exit", i+1, len(frames))
		fmt.Print("\033[K" + hint) // clear to EOL then print hint

		i = (i + 1) % len(frames)

		select {
		case <-sig:
			return nil
		case <-ticker.C:
		}
	}
}

func runRadarJSON(
	ctx context.Context,
	prov radar.Provider,
	loc location.Location,
	opts radar.Options,
	stationID string,
	noLabels bool,
	loop bool,
	nFrames int,
	ch *cache.Cache,
) error {
	return runRadarJSONTo(ctx, os.Stdout, prov, loc, opts, stationID, noLabels, loop, nFrames, ch)
}

func runRadarJSONTo(
	ctx context.Context,
	w io.Writer,
	prov radar.Provider,
	loc location.Location,
	opts radar.Options,
	stationID string,
	noLabels bool,
	loop bool,
	nFrames int,
	ch *cache.Cache,
) error {
	if loop {
		frames, err := prov.RecentFrames(ctx, loc, opts, nFrames, ch)
		if err != nil {
			return fmt.Errorf("radar loop: %w", err)
		}
		if len(frames) == 0 {
			return fmt.Errorf("radar: no frames available")
		}
		jsonFrames := make([]radar.JSONFrame, len(frames))
		for i, f := range frames {
			img := f.Img
			if !opts.Raw && !noLabels {
				img = radar.DrawCityLabels(img, f.BBox)
			}
			b64, err := radar.EncodeBase64PNG(img)
			if err != nil {
				return fmt.Errorf("encode frame %d: %w", i, err)
			}
			jsonFrames[i] = radar.JSONFrame{
				ValidTime:   f.ValidTime.UTC().Format(time.RFC3339),
				ImageBase64: b64,
			}
		}
		latest := frames[len(frames)-1]
		out := radar.DescribeFrame(loc, opts, stationID, latest)
		out.ImageBase64 = jsonFrames[len(jsonFrames)-1].ImageBase64
		out.Frames = jsonFrames
		return radar.RenderJSON(w, out)
	}

	frame, err := prov.CurrentFrame(ctx, loc, opts, ch)
	if err != nil {
		return fmt.Errorf("radar: %w", err)
	}
	img := frame.Img
	if !opts.Raw && !noLabels {
		img = radar.DrawCityLabels(img, frame.BBox)
	}
	b64, err := radar.EncodeBase64PNG(img)
	if err != nil {
		return fmt.Errorf("encode frame: %w", err)
	}
	out := radar.DescribeFrame(loc, opts, stationID, frame)
	out.ImageBase64 = b64
	out.Frames = []radar.JSONFrame{{
		ValidTime:   out.ValidTime,
		ImageBase64: b64,
	}}
	return radar.RenderJSON(w, out)
}

func parseRadarBBox(raw string) (*radar.BBox, error) {
	parts := strings.Split(raw, ",")
	if len(parts) != 4 {
		return nil, fmt.Errorf("invalid --bbox %q: expected minLat,minLon,maxLat,maxLon", raw)
	}
	var vals [4]float64
	for i, part := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("invalid --bbox %q: invalid coordinate %q", raw, part)
		}
		vals[i] = v
	}
	minLat, minLon, maxLat, maxLon := vals[0], vals[1], vals[2], vals[3]
	if minLat < -90 || maxLat > 90 || minLon < -180 || maxLon > 180 {
		return nil, fmt.Errorf("invalid --bbox %q: latitude must be in [-90,90] and longitude in [-180,180]", raw)
	}
	if minLat >= maxLat || minLon >= maxLon {
		return nil, fmt.Errorf("invalid --bbox %q: min values must be less than max values", raw)
	}
	return &radar.BBox{
		MinLat: minLat,
		MinLon: minLon,
		MaxLat: maxLat,
		MaxLon: maxLon,
	}, nil
}
