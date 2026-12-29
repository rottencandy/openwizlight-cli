package cli

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

// change is a setPilot call for one device, and how to report it.
type change struct {
	params wiz.Params
	done   string
}

// apply runs f on each selected device and prints what it reports, by device name.
func (s session) apply(ctx context.Context, opts options, args []string,
	f func(wiz.Device, *wiz.Capabilities) (string, error)) error {
	devices, err := s.selectDevices(ctx, opts, args)
	if err != nil {
		return err
	}
	lines, err := each(devices, func(d wiz.Device) (string, error) {
		// If the lookup fails, still try the command with default limits: capabilities only
		// refine it, and a device that's really gone will fail it anyway.
		caps, _ := s.capabilities(ctx, d)
		name := s.nameOf(d, caps)
		done, err := f(d, caps)
		return name + ": " + done, s.explain(name, err)
	})
	for _, line := range slices.Sorted(slices.Values(lines)) {
		fmt.Fprintln(s.Stdout, line)
	}
	return err
}

// set applies the change that plan makes for each device's capabilities, which are nil if
// the device couldn't be identified.
func (s session) set(ctx context.Context, opts options, args []string,
	plan func(*wiz.Capabilities) (change, error)) error {
	return s.apply(ctx, opts, args, func(d wiz.Device, caps *wiz.Capabilities) (string, error) {
		c, err := plan(caps)
		if err != nil {
			return "", err
		}
		return c.done, s.client.SetPilot(ctx, d.IP, c.params)
	})
}

// supports reports whether the device has a feature. Unidentified devices are given the
// benefit of the doubt.
func supports(caps *wiz.Capabilities, feature func(wiz.Class) bool) bool {
	return caps == nil || feature(caps.Class)
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func power(on bool) func(context.Context, session, options, []string) error {
	return func(ctx context.Context, s session, opts options, args []string) error {
		return s.set(ctx, opts, args, func(*wiz.Capabilities) (change, error) {
			return change{wiz.Power(on), onOff(on)}, nil
		})
	}
}

func toggle(ctx context.Context, s session, opts options, args []string) error {
	return s.apply(ctx, opts, args, func(d wiz.Device, _ *wiz.Capabilities) (string, error) {
		pilot, err := s.client.GetPilot(ctx, d.IP)
		if err != nil {
			return "", err
		}
		return onOff(!pilot.On), s.client.SetPilot(ctx, d.IP, wiz.Power(!pilot.On))
	})
}

func reboot(ctx context.Context, s session, opts options, args []string) error {
	return s.apply(ctx, opts, args, func(d wiz.Device, _ *wiz.Capabilities) (string, error) {
		return "restarting", s.client.Reboot(ctx, d.IP)
	})
}

// splitValue separates a command's leading value from its device arguments.
func splitValue(args []string, what string) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, usageError("missing " + what)
	}
	return args[0], args[1:], nil
}

// parseNumber reads a whole number within limits, ignoring a unit suffix such as "%".
func parseNumber(arg, what, unit string, lowest, highest int) (int, error) {
	n, err := strconv.Atoi(strings.TrimSuffix(strings.ToUpper(arg), unit))
	if err != nil || n < lowest || n > highest {
		return 0, usageError(fmt.Sprintf("%s must be a number from %d to %d, not %q", what, lowest, highest, arg))
	}
	return n, nil
}

func brightness(ctx context.Context, s session, opts options, args []string) error {
	value, devices, err := splitValue(args, "brightness")
	if err != nil {
		return err
	}
	percent, err := parseNumber(value, "brightness", "%", 1, 100)
	if err != nil {
		return err
	}
	return s.set(ctx, opts, devices, func(caps *wiz.Capabilities) (change, error) {
		if !supports(caps, wiz.Class.HasBrightness) {
			return change{}, fmt.Errorf("brightness isn't supported")
		}
		params := wiz.Brightness(percent, caps)
		return change{params, fmt.Sprintf("brightness %d%%", params["dimming"])}, nil
	})
}

func temp(ctx context.Context, s session, opts options, args []string) error {
	value, devices, err := splitValue(args, "colour temperature")
	if err != nil {
		return err
	}
	kelvin, err := parseNumber(value, "colour temperature", "K", 1000, 10000)
	if err != nil {
		return err
	}
	return s.set(ctx, opts, devices, func(caps *wiz.Capabilities) (change, error) {
		if !supports(caps, wiz.Class.HasTemp) {
			return change{}, fmt.Errorf("colour temperature isn't supported")
		}
		params := wiz.Temp(kelvin, caps)
		return change{params, fmt.Sprintf("%d K", params["temp"])}, nil
	})
}

func color(ctx context.Context, s session, opts options, args []string) error {
	value, devices, err := splitValue(args, "colour")
	if err != nil {
		return err
	}
	hs, err := parseColor(value)
	if err != nil {
		return err
	}
	return s.set(ctx, opts, devices, func(caps *wiz.Capabilities) (change, error) {
		if !supports(caps, wiz.Class.HasColor) {
			return change{}, fmt.Errorf("colour isn't supported")
		}
		return change{wiz.Color(hs), describeColor(hs)}, nil
	})
}

var namedColors = map[string]wiz.HueSat{
	"red": {Hue: 0, Saturation: 100}, "orange": {Hue: 30, Saturation: 100},
	"yellow": {Hue: 60, Saturation: 100}, "green": {Hue: 120, Saturation: 100},
	"cyan": {Hue: 180, Saturation: 100}, "blue": {Hue: 240, Saturation: 100},
	"purple": {Hue: 270, Saturation: 100}, "magenta": {Hue: 300, Saturation: 100},
	"pink": {Hue: 330, Saturation: 60},
}

// parseColor reads a colour name, RRGGBB with or without "#", or HUE,SATURATION.
func parseColor(arg string) (wiz.HueSat, error) {
	if hs, ok := namedColors[strings.ToLower(arg)]; ok {
		return hs, nil
	}
	if hue, saturation, ok := strings.Cut(arg, ","); ok {
		h, hueErr := strconv.Atoi(strings.TrimSpace(hue))
		s, satErr := strconv.Atoi(strings.TrimSpace(saturation))
		if hueErr != nil || satErr != nil || h < 0 || h > 360 || s < 0 || s > 100 {
			return wiz.HueSat{}, usageError(fmt.Sprintf("%q isn't a hue from 0 to 360 and a saturation from 0 to 100", arg))
		}
		return wiz.HueSat{Hue: h % 360, Saturation: s}, nil
	}
	hex := strings.TrimPrefix(arg, "#")
	rgb, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || len(hex) != 6 {
		names := strings.Join(slices.Sorted(maps.Keys(namedColors)), ", ")
		return wiz.HueSat{}, usageError(fmt.Sprintf("unknown colour %q; use RRGGBB, HUE,SATURATION or one of: %s", arg, names))
	}
	if rgb == 0 {
		return wiz.HueSat{}, usageError("a light can't show black; use \"owl off\"")
	}
	return rgbToHueSat(float64(rgb>>16), float64(rgb>>8&0xff), float64(rgb&0xff)), nil
}

// rgbToHueSat converts a colour to HSV, dropping its value: brightness is set separately.
func rgbToHueSat(r, g, b float64) wiz.HueSat {
	highest := max(r, g, b)
	spread := highest - min(r, g, b)
	if spread == 0 {
		return wiz.HueSat{}
	}
	var sextant float64
	switch highest {
	case r:
		sextant = math.Mod((g-b)/spread+6, 6)
	case g:
		sextant = (b-r)/spread + 2
	default:
		sextant = (r-g)/spread + 4
	}
	return wiz.HueSat{
		Hue:        int(math.Round(sextant*60)) % 360,
		Saturation: int(math.Round(spread / highest * 100)),
	}
}

func scene(ctx context.Context, s session, opts options, args []string) error {
	value, devices, err := splitValue(args, "scene")
	if err != nil {
		return err
	}
	wanted, err := parseScene(value)
	if err != nil {
		return err
	}
	return s.set(ctx, opts, devices, func(caps *wiz.Capabilities) (change, error) {
		if caps != nil && !slices.Contains(caps.Scenes(), wanted) {
			return change{}, fmt.Errorf("the %s scene isn't supported", wanted.Name)
		}
		return change{wiz.SetScene(wanted.ID), "scene " + wanted.Name}, nil
	})
}

// parseScene finds a scene by ID, or by name ignoring case, spaces and punctuation, so
// "tv-time" is "TV time".
func parseScene(arg string) (wiz.Scene, error) {
	all := wiz.Scenes()
	i := slices.IndexFunc(all, func(s wiz.Scene) bool {
		return strconv.Itoa(s.ID) == arg || letters(s.Name) == letters(arg)
	})
	if i < 0 {
		return wiz.Scene{}, usageError(fmt.Sprintf("unknown scene %q; \"owl scenes\" lists them", arg))
	}
	return all[i], nil
}

func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

func speed(ctx context.Context, s session, opts options, args []string) error {
	value, devices, err := splitValue(args, "speed")
	if err != nil {
		return err
	}
	n, err := parseNumber(value, "speed", "", 10, 200)
	if err != nil {
		return err
	}
	return s.set(ctx, opts, devices, func(caps *wiz.Capabilities) (change, error) {
		if caps != nil && !caps.Effects {
			return change{}, fmt.Errorf("scenes aren't supported")
		}
		return change{wiz.Speed(n), fmt.Sprintf("speed %d", n)}, nil
	})
}
