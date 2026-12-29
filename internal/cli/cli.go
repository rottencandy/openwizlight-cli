// Package cli implements owl's commands.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/rottencandy/openwizlight-cli/internal/store"
	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

// Exit codes.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// App is everything a command needs from the outside world.
type App struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Store          store.Store
	NewClient      func(key []byte) wiz.Client
	Version        string
}

// session is an App with the user's settings loaded.
type session struct {
	App
	config store.Config
	client wiz.Client
}

type options struct {
	all    bool
	json   bool
	window time.Duration
}

type command struct {
	name, args, summary string
	flags               []flagDef
	run                 func(context.Context, session, options, []string) error
}

type flagDef func(*flag.FlagSet, *options)

func allFlag(fs *flag.FlagSet, o *options) {
	fs.BoolVar(&o.all, "all", false, "apply to every device found")
}

func jsonFlag(fs *flag.FlagSet, o *options) { fs.BoolVar(&o.json, "json", false, "print JSON") }

func timeoutFlag(fs *flag.FlagSet, o *options) {
	fs.DurationVar(&o.window, "timeout", 5*time.Second, "how long to look for devices")
}

func commands() []command {
	control := []flagDef{allFlag, timeoutFlag}
	query := []flagDef{jsonFlag, timeoutFlag}
	return []command{
		{"list", "", "Find devices and show their state", query, list},
		{"info", "DEVICE...", "Show a device's state, model and capabilities", query, info},
		{"watch", "[DEVICE...]", "Print state changes as they happen", query, watch},
		{"on", "DEVICE...", "Switch on", control, power(true)},
		{"off", "DEVICE...", "Switch off", control, power(false)},
		{"toggle", "DEVICE...", "Switch on if off, and off if on", control, toggle},
		{"brightness", "PERCENT DEVICE...", "Set brightness, 1-100", control, brightness},
		{"temp", "KELVIN DEVICE...", "Set white colour temperature, e.g. 2700", control, temp},
		{"color", "COLOR DEVICE...", "Set colour: a name, RRGGBB or HUE,SATURATION", control, color},
		{"scene", "SCENE DEVICE...", "Start a scene, by name or ID", control, scene},
		{"speed", "SPEED DEVICE...", "Set how fast the scene changes, 10-200", control, speed},
		{"scenes", "[DEVICE]", "List scenes, or those a device supports", query, scenes},
		{"rename", "DEVICE NAME", `Name a device; "" restores its default name`, []flagDef{timeoutFlag}, rename},
		{"reboot", "DEVICE...", "Restart", control, reboot},
		{"key", "[set | import FILE | clear]", "Show whether a signing key is set, or change it", nil, key},
		{"version", "", "Print the version", nil, version},
	}
}

// usageError is a mistake in how a command was called.
type usageError string

func (e usageError) Error() string { return string(e) }

// Run executes one command line, without the program name, and returns the exit code.
func (a App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		a.printHelp(a.Stderr)
		return exitUsage
	}
	name, args := args[0], args[1:]
	if name == "help" || name == "-h" || name == "--help" {
		if len(args) == 0 {
			a.printHelp(a.Stdout)
			return exitOK
		}
		name, args = args[0], []string{"-h"}
	}
	i := slices.IndexFunc(commands(), func(c command) bool { return c.name == name })
	if i < 0 {
		fmt.Fprintf(a.Stderr, "owl: unknown command %q; see \"owl help\"\n", name)
		return exitUsage
	}
	cmd := commands()[i]

	opts, positional, err := parseArgs(cmd, args)
	if errors.Is(err, flag.ErrHelp) {
		printCommandHelp(a.Stdout, cmd)
		return exitOK
	}
	if err == nil {
		err = a.execute(ctx, cmd, opts, positional)
	}
	if err == nil {
		return exitOK
	}
	for line := range strings.Lines(err.Error()) {
		fmt.Fprintf(a.Stderr, "owl: %s\n", strings.TrimSuffix(line, "\n"))
	}
	if _, ok := errors.AsType[usageError](err); ok {
		fmt.Fprintf(a.Stderr, "usage: %s\n", usageLine(cmd))
		return exitUsage
	}
	return exitFailure
}

func (a App) execute(ctx context.Context, cmd command, opts options, args []string) error {
	config, err := a.Store.LoadConfig()
	if err != nil {
		return err
	}
	var key []byte
	// The key command must still run with a bad key, to replace it.
	if config.SigningKey != "" && cmd.name != "key" {
		if key, err = wiz.ParseKey(config.SigningKey); err != nil {
			return fmt.Errorf("%s: %w", a.Store.ConfigFile, err)
		}
	}
	return cmd.run(ctx, session{a, config, a.NewClient(key)}, opts, args)
}

// parseArgs separates flags from positional arguments. Unlike package flag alone, it accepts
// flags after positional arguments too, until a "--".
func parseArgs(cmd command, args []string) (options, []string, error) {
	var opts options
	fs := newFlagSet(cmd, &opts)
	var positional []string
	for {
		if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
			return opts, nil, err
		} else if err != nil {
			return opts, nil, usageError(err.Error())
		}
		rest := fs.Args()
		consumed := len(args) - len(rest)
		if len(rest) == 0 || (consumed > 0 && args[consumed-1] == "--") {
			return opts, append(positional, rest...), nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

func newFlagSet(cmd command, opts *options) *flag.FlagSet {
	fs := flag.NewFlagSet(cmd.name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for _, define := range cmd.flags {
		define(fs, opts)
	}
	return fs
}

func usageLine(cmd command) string {
	line := "owl " + cmd.name
	if cmd.args != "" {
		line += " " + cmd.args
	}
	if len(cmd.flags) > 0 {
		line += " [flags]"
	}
	return line
}

func (a App) printHelp(w io.Writer) {
	fmt.Fprint(w, "owl controls WiZ smart lights over the local network.\n\nCommands:\n")
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, cmd := range commands() {
		fmt.Fprintf(table, "  %s\t%s\n", strings.TrimSpace(cmd.name+" "+cmd.args), cmd.summary)
	}
	table.Flush()
	fmt.Fprint(w, `
DEVICE is a name, a MAC address or its last 6 digits, or an IP address. Commands that
change devices also accept --all. Run "owl help COMMAND" for a command's flags.
`)
}

func printCommandHelp(w io.Writer, cmd command) {
	fmt.Fprintf(w, "%s\n\nusage: %s\n", cmd.summary, usageLine(cmd))
	fs := newFlagSet(cmd, &options{})
	fs.SetOutput(w)
	if len(cmd.flags) > 0 {
		fmt.Fprint(w, "\nFlags:\n")
		fs.PrintDefaults()
	}
}

func version(_ context.Context, s session, _ options, args []string) error {
	if len(args) > 0 {
		return usageError("version takes no arguments")
	}
	_, err := fmt.Fprintln(s.Stdout, "owl", s.Version)
	return err
}
