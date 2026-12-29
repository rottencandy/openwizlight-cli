package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rottencandy/openwizlight-cli/internal/fakebulb"
	"github.com/rottencandy/openwizlight-cli/internal/store"
	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

const testKey = "00112233445566778899aabbccddeeff"

// harness runs command lines against one fake bulb, with settings in a temporary directory.
type harness struct {
	t     *testing.T
	bulb  *fakebulb.Bulb
	store store.Store
}

func newHarness(t *testing.T, opts fakebulb.Options) harness {
	dir := t.TempDir()
	return harness{t, fakebulb.Start(t, opts), store.Store{
		ConfigFile: filepath.Join(dir, "config", "config.json"),
		CacheDir:   filepath.Join(dir, "cache"),
	}}
}

func (h harness) run(stdin string, args ...string) (code int, stdout, stderr string) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	code = App{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut,
		Store: h.store, NewClient: h.bulb.Client, Version: "test",
	}.Run(h.t.Context(), args)
	return code, out.String(), errOut.String()
}

// expect runs a command that must succeed with exactly the given output.
func (h harness) expect(want string, args ...string) {
	h.t.Helper()
	if code, out, errOut := h.run("", args...); code != exitOK || out != want {
		h.t.Errorf("owl %s: exit %d\ngot  %q\nwant %q\nstderr %s", strings.Join(args, " "), code, out, want, errOut)
	}
}

// expectError runs a command that must fail with a message containing want.
func (h harness) expectError(code int, want string, args ...string) {
	h.t.Helper()
	if got, out, errOut := h.run("", args...); got != code || !strings.Contains(errOut, want) {
		h.t.Errorf("owl %s: exit %d, want %d with %q\nstdout %s\nstderr %s", strings.Join(args, " "), got, code, want, out, errOut)
	}
}

func TestControl(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{})
	const name = "RGB tunable AABBCC: "
	h.expect(name+"off\n", "off", "aabbcc")
	h.expect(name+"on\n", "toggle", "A8:BB:50:AA:BB:CC")
	h.expect(name+"off\n", "toggle", "127.0.0.1")
	h.expect(name+"brightness 40%\n", "brightness", "40%", "RGB tunable AABBCC")
	h.expect(name+"brightness 5%\n", "brightness", "1", "aabbcc") // raised to minDimLevel
	h.expect(name+"6500 K\n", "temp", "9000K", "aabbcc")          // lowered to the device's range
	h.expect(name+"hue 120 saturation 75%\n", "color", "120,75", "aabbcc")
	h.expect(name+"scene TV time\n", "scene", "tv-time", "aabbcc")
	h.expect(name+"speed 150\n", "speed", "150", "aabbcc")
	h.expect(name+"restarting\n", "reboot", "aabbcc")
	h.expect(name+"on\n", "on", "aabbcc", "127.0.0.1") // the same device twice

	state := h.bulb.State()
	for field, want := range map[string]any{"state": true, "sceneId": 18.0, "speed": 150.0, "dimming": 5.0} {
		if state[field] != want {
			t.Errorf("%s = %v, want %v", field, state[field], want)
		}
	}
}

func TestAll(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{})
	h.expect("RGB tunable AABBCC: off\n", "off", "--all", "--timeout", "100ms")
	h.expectError(exitUsage, "not both", "off", "--all", "aabbcc")
	h.expectError(exitUsage, "name a device", "off")
}

func TestUnsupportedFeatures(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{Module: "ESP10_SOCKET_06", State: map[string]any{"state": false}})
	h.expectError(exitFailure, "Socket AABBCC: brightness isn't supported", "brightness", "50", "aabbcc")
	h.expectError(exitFailure, "colour temperature isn't supported", "temp", "2700", "aabbcc")
	h.expectError(exitFailure, "colour isn't supported", "color", "red", "aabbcc")
	h.expectError(exitFailure, "Party scene isn't supported", "scene", "party", "aabbcc")
	h.expect("Socket AABBCC: on\n", "on", "aabbcc")
}

func TestList(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{})
	h.expect("NAME                MAC           IP         STATE\n"+
		"RGB tunable AABBCC  a8bb50aabbcc  127.0.0.1  on, 80%, 2700 K\n", "list", "--timeout", "300ms")

	_, out, _ := h.run("", "list", "--json", "--timeout=300ms")
	var views []map[string]any
	if err := json.Unmarshal([]byte(out), &views); err != nil || len(views) != 1 {
		t.Fatalf("got %s, %v", out, err)
	}
	if state := views[0]["state"].(map[string]any); state["on"] != true || state["temp"] != 2700.0 {
		t.Errorf("state = %v", state)
	}
}

func TestNothingFound(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{Drop: 1000})
	h.expectError(exitFailure, "no devices found", "list", "--timeout", "50ms")
	h.expectError(exitFailure, "112233: not found", "on", "112233", "--timeout", "50ms")
	if _, out, _ := h.run("", "list", "--json", "--timeout", "50ms"); out != "[]\n" {
		t.Errorf("JSON is %q, want an empty list", out)
	}
}

func TestUnknownNameFailsWithoutScanning(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{})
	h.expectError(exitFailure, `unknown device "desk"`, "on", "desk")
	if got := h.bulb.Received(); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestInfoAndScenes(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{Module: "ESP06_SHDW9_01"})
	_, out, _ := h.run("", "info", "aabbcc")
	for _, want := range []string{"Dimmable white AABBCC", "on, 80%, 2700 K", "dims to 5%", "ESP06_SHDW9_01", "1.31.0"} {
		if !strings.Contains(out, want) {
			t.Errorf("info lacks %q:\n%s", want, out)
		}
	}
	if _, out, _ := h.run("", "scenes", "aabbcc"); strings.Count(out, "\n") != 8 {
		t.Errorf("got scenes:\n%s", out)
	}
	if _, out, _ := h.run("", "scenes"); strings.Count(out, "\n") != 37 {
		t.Errorf("got scenes:\n%s", out)
	}
}

func TestRename(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{})
	h.expect("a8bb50aabbcc: now called \"Desk lamp\"\n", "rename", "aabbcc", "Desk lamp")
	h.expect("Desk lamp: on\n", "on", "desk lamp")
	h.expect("a8bb50aabbcc: name removed\n", "rename", "desk lamp", "")
	h.expect("RGB tunable AABBCC: on\n", "on", "aabbcc")
}

func TestSigningKey(t *testing.T) {
	t.Parallel()
	key, _ := wiz.ParseKey(testKey)
	h := newHarness(t, fakebulb.Options{Key: key})
	h.expect("no signing key is set\n", "key")
	h.expectError(exitFailure, "owl key set", "on", "aabbcc")
	h.expectError(exitUsage, "standard input", "key", "set", testKey)

	if code, _, errOut := h.run("ffffffffffffffffffffffffffffffff\n", "key", "set"); code != exitOK {
		t.Fatal(errOut)
	}
	h.expectError(exitFailure, "signing key rejected", "on", "aabbcc")

	export := filepath.Join(t.TempDir(), "export.json")
	if err := os.WriteFile(export, []byte(`{"home":{"udp_signing_key":"`+testKey+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.expect("signing key saved\n", "key", "import", export)
	h.expect("RGB tunable AABBCC: on\n", "on", "aabbcc")
	if stat, err := os.Stat(h.store.ConfigFile); err != nil || stat.Mode().Perm() != 0o600 {
		t.Errorf("config file: %v, %v; want mode 0600", stat.Mode(), err)
	}
	h.expect("signing key removed\n", "key", "clear")
	h.expect("no signing key is set\n", "key")
}

func TestUsage(t *testing.T) {
	t.Parallel()
	h := newHarness(t, fakebulb.Options{})
	h.expectError(exitUsage, "unknown command", "dance")
	h.expectError(exitUsage, "usage: owl list", "list", "--nope")
	h.expectError(exitUsage, "from 1 to 100", "brightness", "101", "aabbcc")
	h.expectError(exitUsage, "unknown scene", "scene", "dscio", "aabbcc")
	if code, out, _ := h.run("", "help", "on"); code != exitOK || !strings.Contains(out, "-all") {
		t.Errorf("exit %d, help:\n%s", code, out)
	}
}

func TestParseColor(t *testing.T) {
	for arg, want := range map[string]wiz.HueSat{
		"Red": {Hue: 0, Saturation: 100}, "#ff8000": {Hue: 30, Saturation: 100}, "0080ff": {Hue: 210, Saturation: 100},
		"804040": {Hue: 0, Saturation: 50}, "ffffff": {}, "ff0001": {Hue: 0, Saturation: 100}, "360,20": {Hue: 0, Saturation: 20},
	} {
		if got, err := parseColor(arg); err != nil || got != want {
			t.Errorf("parseColor(%q) = %v, %v; want %v", arg, got, err, want)
		}
	}
	for _, arg := range []string{"", "#000000", "fff", "361,0", "10,101", "mauve", "1,2,3"} {
		if got, err := parseColor(arg); err == nil {
			t.Errorf("parseColor(%q) = %v, want an error", arg, got)
		}
	}
}
