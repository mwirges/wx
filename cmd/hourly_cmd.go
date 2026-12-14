package cmd

import (
	"github.com/urfave/cli/v2"
)

func hourlyCommand() *cli.Command {
	return &cli.Command{
		Name:    "hourly",
		Aliases: []string{"H"},
		Usage:   "display hourly forecast for the current or specified location",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "location",
				Aliases: []string{"l"},
				Usage:   "zip, 'City, ST', lat,lon, or blank to use config/auto-detect",
			},
			&cli.StringFlag{
				Name:    "provider",
				Aliases: []string{"p"},
				Usage:   "weather provider to use: nws or openmeteo (default auto-detected)",
			},
			&cli.StringFlag{
				Name:    "units",
				Aliases: []string{"u"},
				Usage:   "temperature/wind units: imperial or metric",
			},
			&cli.BoolFlag{
				Name:  "no-cache",
				Usage: "bypass the local cache",
			},
			&cli.BoolFlag{
				Name:    "json",
				Aliases: []string{"j"},
				Usage:   "force JSON output",
			},
			&cli.BoolFlag{
				Name:    "short",
				Aliases: []string{"s"},
				Usage:   "print a single-line summary for statuslines/prompts",
			},
			&cli.StringFlag{
				Name:    "template",
				Aliases: []string{"T"},
				Usage:   "format output using a Go template string or @file",
			},
			&cli.BoolFlag{
				Name:    "alerts",
				Aliases: []string{"a"},
				Usage:   "show active weather alerts",
			},
			&cli.IntFlag{
				Name:  "hours",
				Value: 24,
				Usage: "number of hours to show in hourly forecast",
			},
			&cli.BoolFlag{
				Name:  "exit-code-on-alerts",
				Usage: "exit with code 2 on active warnings, 1 on active watches/advisories",
			},
		},
		Action: func(c *cli.Context) error {
			return runWeather(c, weatherOpts{
				showForecast: true,
				showHourly:   true,
				showAlerts:   c.Bool("alerts") || c.Bool("exit-code-on-alerts"),
			})
		},
	}
}
