package cli

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

var errNoDevices = errors.New("no devices found. Check that the lights have power, that this computer is on\n" +
	"their network, and that no VPN or firewall blocks UDP port 38899")

// target is a DEVICE argument: either an address, or a pattern for the MAC.
type target struct {
	arg       string
	ip        netip.Addr // valid only for an IP address argument
	macSuffix string
}

func (t target) matches(d wiz.Device) bool {
	return t.macSuffix != "" && strings.HasSuffix(d.MAC, t.macSuffix)
}

// parseTarget interprets a DEVICE argument, given the user's device names by MAC. It needs
// no network access, so a misspelt name fails at once.
func parseTarget(names map[string]string, arg string) (target, error) {
	if ip, err := netip.ParseAddr(arg); err == nil && ip.Is4() {
		return target{arg: arg, ip: ip}, nil
	}
	for mac, name := range names {
		if strings.EqualFold(name, arg) {
			return target{arg: arg, macSuffix: mac}, nil
		}
	}
	// The last word, so that default names such as "RGB tunable 1A2B3C" work too.
	last := arg[strings.LastIndex(arg, " ")+1:]
	mac := strings.ToLower(strings.NewReplacer(":", "", "-", "").Replace(last))
	if (len(mac) == 12 || len(mac) == 6) && strings.Trim(mac, "0123456789abcdef") == "" {
		return target{arg: arg, macSuffix: mac}, nil
	}
	return target{}, fmt.Errorf("unknown device %q; \"owl list\" shows the devices on your network", arg)
}

type deviceSeq = iter.Seq2[wiz.Device, error]

// selectDevices finds the devices the arguments name, or every device with --all. Devices
// are yielded as they're found, so commands can act on them during the scan.
func (s session) selectDevices(ctx context.Context, opts options, args []string) (deviceSeq, error) {
	switch {
	case opts.all && len(args) > 0:
		return nil, usageError("name devices or use --all, not both")
	case opts.all:
		return s.discoverAll(ctx, opts), nil
	case len(args) == 0:
		return nil, usageError("name a device, or use --all")
	}
	targets, err := mapAll(args, func(arg string) (target, error) { return parseTarget(s.config.Names, arg) })
	if err != nil {
		return nil, err
	}
	return s.locate(ctx, opts, targets), nil
}

func mapAll[A, B any](items []A, f func(A) (B, error)) ([]B, error) {
	var results []B
	var errs []error
	for _, item := range items {
		result, err := f(item)
		results, errs = append(results, result), append(errs, err)
	}
	return results, errors.Join(errs...)
}

// discoverAll yields every device found, or errNoDevices if there are none.
func (s session) discoverAll(ctx context.Context, opts options) deviceSeq {
	return func(yield func(wiz.Device, error) bool) {
		found := false
		for device, err := range s.client.Discover(ctx, opts.window) {
			found = true
			if !yield(device, err) {
				return
			}
		}
		if !found {
			yield(wiz.Device{}, errNoDevices)
		}
	}
}

// locate yields the device for each target once: addresses are asked directly, and the rest
// are discovered, stopping as soon as all have answered.
func (s session) locate(ctx context.Context, opts options, targets []target) deviceSeq {
	return func(yield func(wiz.Device, error) bool) {
		yielded := map[string]bool{}
		var missing []target
		for _, t := range targets {
			if !t.ip.IsValid() {
				missing = append(missing, t)
				continue
			}
			device, err := s.client.Identify(ctx, t.ip)
			if err != nil {
				err = fmt.Errorf("%s: %w", t.arg, err)
			} else if yielded[device.MAC] {
				continue
			}
			yielded[device.MAC] = true
			if !yield(device, err) {
				return
			}
		}
		if len(missing) == 0 {
			return
		}
		for device, err := range s.client.Discover(ctx, opts.window) {
			if err != nil {
				yield(device, err)
				return
			}
			remaining := slices.DeleteFunc(slices.Clone(missing), func(t target) bool { return t.matches(device) })
			if len(remaining) == len(missing) {
				continue
			}
			missing = remaining
			if !yielded[device.MAC] && !yield(device, nil) {
				return
			}
			yielded[device.MAC] = true
			if len(missing) == 0 {
				return
			}
		}
		for _, t := range missing {
			err := fmt.Errorf("%s: not found. Check that it has power and that no VPN or firewall blocks UDP port 38899", t.arg)
			if !yield(wiz.Device{}, err) {
				return
			}
		}
	}
}

// each calls f for all devices at once and returns the successful results and joined errors.
func each[T any](devices deviceSeq, f func(wiz.Device) (T, error)) ([]T, error) {
	var (
		running sync.WaitGroup
		lock    sync.Mutex
		results []T
		errs    []error
	)
	for device, err := range devices {
		if err != nil {
			lock.Lock()
			errs = append(errs, err)
			lock.Unlock()
			continue
		}
		running.Go(func() {
			result, err := f(device)
			lock.Lock()
			defer lock.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			results = append(results, result)
		})
	}
	running.Wait()
	return results, errors.Join(errs...)
}

// nameOf returns the user's name for a device, or else its kind and the end of its MAC. The
// devices store no name themselves.
func (s session) nameOf(d wiz.Device, caps *wiz.Capabilities) string {
	if name, ok := s.config.Names[d.MAC]; ok {
		return name
	}
	var class wiz.Class
	if caps != nil {
		class = caps.Class
	}
	return class.Label() + " " + strings.ToUpper(d.MAC[len(d.MAC)-6:])
}

// explain names the device in a request's error, and says what to do about signing errors.
func (s session) explain(name string, err error) error {
	deviceErr, ok := errors.AsType[*wiz.DeviceError](err)
	switch {
	case err == nil:
		return nil
	case ok && deviceErr.Code == wiz.CodeInvalidParams && s.config.SigningKey == "":
		return fmt.Errorf("%s: command rejected. Newer firmware needs a signing key; set one with \"owl key set\"", name)
	case ok && deviceErr.Code == wiz.CodeSecurity:
		return fmt.Errorf("%s: signing key rejected. It's the wrong key, or this computer's clock is off", name)
	}
	return fmt.Errorf("%s: %w", name, err)
}

// capabilities returns what a device supports, asking it only if that isn't cached. It
// returns nil if the device can't be identified.
func (s session) capabilities(ctx context.Context, d wiz.Device) (*wiz.Capabilities, error) {
	if caps := s.Store.CachedCaps(d.MAC); caps != nil {
		return caps, nil
	}
	details, err := s.details(ctx, d)
	return details.Caps, err
}

// details asks a device for its details and caches its capabilities. Failing to write the
// cache only means asking again next time.
func (s session) details(ctx context.Context, d wiz.Device) (wiz.Details, error) {
	details, err := s.client.GetDetails(ctx, d.IP)
	if err != nil || details.Caps == nil {
		return details, err
	}
	_ = s.Store.CacheCaps(d.MAC, *details.Caps)
	return details, nil
}
