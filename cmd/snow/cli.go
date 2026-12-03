package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/DaniFdz/snow-cli/skills/snow"
)

type options struct {
	country, region, elevation, resorts string
	noCache, asJSON, noRecent           bool
	updateCheck, updateForce            bool
	days                                int
	from, to, start, end                string
	window, years, sortBy               string
}

type command struct {
	flags   *flag.FlagSet
	usage   string
	example string
	run     func(context.Context, *options, []string, io.Writer, io.Writer) error
}

func commandSet(opts *options) map[string]command {
	commands := make(map[string]command)
	add := func(name, usage, example string, run func(context.Context, *options, []string, io.Writer, io.Writer) error) *flag.FlagSet {
		fs := flag.NewFlagSet(name, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		commands[name] = command{flags: fs, usage: usage, example: example, run: run}
		if name == "skill" {
			fs.BoolVar(&opts.asJSON, "json", false, "Output JSON for errors only (default: text errors)")
			return fs
		}
		if name == "update" {
			fs.BoolVar(&opts.asJSON, "json", false, "Output JSON (default: text)")
			return fs
		}
		fs.StringVar(&opts.country, "country", "", "Filter by country codes (e.g. ES,AD; default: all countries)")
		fs.StringVar(&opts.region, "region", "", "Filter by region substring (e.g. Pyrenees; default: all regions)")
		fs.StringVar(&opts.elevation, "elevation", "mid", "Elevation for snowfall: base, mid, top, or meters")
		fs.StringVar(&opts.resorts, "resorts", "", "Path to custom resorts.json (default: embedded catalog)")
		fs.BoolVar(&opts.noCache, "no-cache", false, "Bypass disk cache (default: use cache)")
		fs.BoolVar(&opts.asJSON, "json", false, "Output JSON (default: text)")
		return fs
	}
	const resortsUsage = "[flags] [resort...]"
	add("list", resortsUsage, "list --country ES", runList)
	status := add("status", resortsUsage, "status formigal --no-recent", runStatus)
	status.BoolVar(&opts.noRecent, "no-recent", false, "Skip Open-Meteo 7-day snowfall query (default: include recent snowfall)")
	forecast := add("forecast", resortsUsage, "forecast formigal --days 10", runForecast)
	forecast.IntVar(&opts.days, "days", 7, "Number of days ahead (1-16) when --from/--to not given")
	forecast.StringVar(&opts.from, "from", "", "Window start date (YYYY-MM-DD; use with --to; default: today)")
	forecast.StringVar(&opts.to, "to", "", "Window end date (YYYY-MM-DD; use with --from; default: set by --days)")
	clim := add("climatology", resortsUsage, "climatology --window 12-01..12-10 formigal", runClimatology)
	clim.StringVar(&opts.window, "window", "", "Calendar window MM-DD..MM-DD (default: next 10 days)")
	clim.StringVar(&opts.years, "years", "2015..2025", "Year span YYYY..YYYY")
	commands["clim"] = commands["climatology"]
	compare := add("compare", "--from <place|lat,lon> "+resortsUsage, "compare --from Madrid formigal", runCompare)
	compare.StringVar(&opts.from, "from", "", "Origin city or lat,lon (required)")
	compare.IntVar(&opts.days, "days", 7, "Forecast days (1-16) when --start/--end not given")
	compare.StringVar(&opts.start, "start", "", "Forecast start date (YYYY-MM-DD; use with --end; default: today)")
	compare.StringVar(&opts.end, "end", "", "Forecast end date (YYYY-MM-DD; use with --start; default: set by --days)")
	compare.StringVar(&opts.sortBy, "sort", "snow", "Sort order: snow, drive, open, price")
	add("skill", "[flags]", "skill", runSkill)
	update := add("update", "[flags]", "update --check", runUpdate)
	update.BoolVar(&opts.updateCheck, "check", false, "Only report whether a newer release exists")
	update.BoolVar(&opts.updateForce, "force", false, "Reinstall even when this version is current or was built from source")
	return commands
}

func (c command) printHelp(w io.Writer) {
	fmt.Fprintf(w, "Usage: snow %s %s\n\nFlags:\n", c.flags.Name(), c.usage)
	c.flags.SetOutput(w)
	c.flags.PrintDefaults()
	fmt.Fprintf(w, "\nExample:\n  snow %s\n", c.example)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(stdout)
		return nil
	}
	if args[0] == "-v" || args[0] == "--version" || args[0] == "version" {
		fmt.Fprintf(stdout, "snow %s\n", version)
		return nil
	}

	var opts options
	commands := commandSet(&opts)
	flags, positional, asJSON := splitArgs(args, commands)
	var err error
	if len(positional) == 0 || positional[0] == "help" {
		root := flag.NewFlagSet("snow", flag.ContinueOnError)
		root.SetOutput(io.Discard)
		root.Bool("json", false, "Output JSON")
		err = root.Parse(flags)
		if err == flag.ErrHelp || err == nil && len(positional) > 0 {
			printUsage(stdout)
			return nil
		}
		if err == nil {
			err = fmt.Errorf("missing command")
		}
	} else if cmd, ok := commands[positional[0]]; !ok {
		err = fmt.Errorf("unknown command %q", positional[0])
	} else {
		err = cmd.flags.Parse(flags)
		if err == flag.ErrHelp {
			cmd.printHelp(stdout)
			return nil
		}
		if err == nil {
			err = cmd.run(ctx, &opts, positional[1:], stdout, stderr)
		} else if !asJSON {
			cmd.printHelp(stderr)
		}
		return reportError(err, asJSON, stdout, stderr)
	}
	if !asJSON {
		printUsage(stderr)
	}
	return reportError(err, asJSON, stdout, stderr)
}

func reportError(err error, asJSON bool, stdout, stderr io.Writer) error {
	if err != nil {
		if asJSON {
			json.NewEncoder(stdout).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintf(stderr, "error: %v\n", err)
		}
	}
	return err
}

func splitArgs(args []string, commands map[string]command) (flags, positional []string, asJSON bool) {
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if len(arg) < 2 || arg[0] != '-' {
			positional = append(positional, arg)
			continue
		}
		if arg == "--" {
			return flags, append(positional, args...), asJSON
		}
		flags = append(flags, arg)
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg[1:], "-"), "=")
		if name == "json" {
			if !hasValue {
				asJSON = true
			} else if b, err := strconv.ParseBool(value); err == nil {
				asJSON = b
			}
		}
		if !hasValue && len(args) > 0 && takesValue(lookupFlag(commands, positional, name)) {
			flags, args = append(flags, args[0]), args[1:]
		}
	}
	return flags, positional, asJSON
}

func lookupFlag(commands map[string]command, positional []string, name string) *flag.Flag {
	if len(positional) > 0 {
		if cmd, ok := commands[positional[0]]; ok {
			return cmd.flags.Lookup(name)
		}
	}
	for _, cmd := range commands {
		if f := cmd.flags.Lookup(name); f != nil {
			return f
		}
	}
	return nil
}

func takesValue(f *flag.Flag) bool {
	if f == nil {
		return false
	}
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return !ok || !b.IsBoolFlag()
}

func runSkill(_ context.Context, _ *options, args []string, stdout, _ io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("skill takes no operands")
	}
	_, err := io.WriteString(stdout, snow.Markdown)
	return err
}
