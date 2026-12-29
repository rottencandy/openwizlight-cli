package wiz_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/rottencandy/openwizlight-cli/internal/fakebulb"
	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

var loopback = netip.MustParseAddr("127.0.0.1")

func mustKey(t *testing.T, s string) []byte {
	t.Helper()
	key, err := wiz.ParseKey(s)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestRequestIsResent(t *testing.T) {
	t.Parallel()
	bulb := fakebulb.Start(t, fakebulb.Options{Drop: 1})
	pilot, err := bulb.Client(nil).GetPilot(t.Context(), loopback)
	if err != nil || !pilot.On || len(bulb.Received()) != 2 {
		t.Errorf("got %+v, %v after %v", pilot, err, bulb.Received())
	}
}

func TestRequestGivesUp(t *testing.T) {
	t.Parallel()
	bulb := fakebulb.Start(t, fakebulb.Options{Drop: 100})
	_, err := bulb.Client(nil).GetPilot(t.Context(), loopback)
	if !errors.Is(err, wiz.ErrNoResponse) || len(bulb.Received()) != 2 {
		t.Errorf("got %v after %v", err, bulb.Received())
	}
}

func TestRequestIsCancelled(t *testing.T) {
	t.Parallel()
	bulb := fakebulb.Start(t, fakebulb.Options{Drop: 100})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := bulb.Client(nil).GetPilot(ctx, loopback); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

func TestSigning(t *testing.T) {
	t.Parallel()
	right := mustKey(t, "00112233445566778899aabbccddeeff")
	wrong := mustKey(t, "ffffffffffffffffffffffffffffffff")
	bulb := fakebulb.Start(t, fakebulb.Options{Key: right})
	for _, c := range []struct {
		name string
		key  []byte
		code int
	}{{"signed", right, 0}, {"unsigned", nil, wiz.CodeInvalidParams}, {"wrong key", wrong, wiz.CodeSecurity}} {
		err := bulb.Client(c.key).SetPilot(t.Context(), loopback, wiz.Brightness(50, nil))
		var deviceErr *wiz.DeviceError
		errors.As(err, &deviceErr)
		if c.code == 0 && err != nil || c.code != 0 && (deviceErr == nil || deviceErr.Code != c.code) {
			t.Errorf("%s: got %v, want code %d", c.name, err, c.code)
		}
	}
}

func TestDetailsOnOldFirmware(t *testing.T) {
	t.Parallel()
	bulb := fakebulb.Start(t, fakebulb.Options{OldFW: true})
	details, err := bulb.Client(nil).GetDetails(t.Context(), loopback)
	if err != nil {
		t.Fatal(err)
	}
	if want := (wiz.KelvinRange{Min: 2700, Max: 6500}); details.Caps == nil || *details.Caps.Kelvin != want {
		t.Errorf("got %+v, want range %v from getUserConfig", details.Caps, want)
	}
}

func TestDiscoverYieldsEachDeviceOnce(t *testing.T) {
	t.Parallel()
	bulb := fakebulb.Start(t, fakebulb.Options{})
	found := 0
	for device, err := range bulb.Client(nil).Discover(t.Context(), 1200*time.Millisecond) {
		if err != nil {
			t.Fatal(err)
		}
		found++
		if device.MAC != "a8bb50aabbcc" || device.IP != loopback {
			t.Errorf("got %+v", device)
		}
	}
	if probes := len(bulb.Received()); found != 1 || probes != 2 {
		t.Errorf("found %d devices with %d probes, want 1 with 2", found, probes)
	}
}

func TestWatch(t *testing.T) {
	t.Parallel()
	bulb := fakebulb.Start(t, fakebulb.Options{})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	device := wiz.Device{MAC: "a8bb50aabbcc", IP: loopback}
	var dimmings []int
	err := bulb.Client(nil).Watch(ctx, []wiz.Device{device}, func(e wiz.Event) {
		if e.Err != nil {
			t.Error(e.Err)
			cancel()
			return
		}
		dimmings = append(dimmings, *e.Pilot.Dimming)
		if len(dimmings) == 1 {
			bulb.Change(map[string]any{"dimming": 30})
		} else {
			cancel()
		}
	})
	if err != nil || len(dimmings) != 2 || dimmings[0] != 80 || dimmings[1] != 30 {
		t.Errorf("got %v, %v; want the initial state then the push", dimmings, err)
	}
}
