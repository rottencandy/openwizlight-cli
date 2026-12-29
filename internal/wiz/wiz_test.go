package wiz

import (
	"encoding/json"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const testKey = "00112233445566778899aabbccddeeff"

func ptr[T any](v T) *T { return &v }

// Values were computed by running pywizlight's hs2rgbcw and rgbcw2hs. The conversion isn't
// an exact inverse, so some don't round-trip.
func TestColorMatchesPywizlight(t *testing.T) {
	for _, c := range []struct {
		color HueSat
		rgbw  RGBW
		back  HueSat
	}{
		{HueSat{0, 100}, RGBW{255, 0, 0, 0}, HueSat{0, 100}},
		{HueSat{100, 50}, RGBW{88, 255, 0, 128}, HueSat{100, 44}},
		{HueSat{60, 100}, RGBW{255, 254, 0, 0}, HueSat{60, 100}},
		{HueSat{210, 65}, RGBW{0, 127, 255, 89}, HueSat{210, 65}},
		{HueSat{300, 25}, RGBW{127, 0, 127, 128}, HueSat{300, 25}},
		{HueSat{0, 0}, RGBW{0, 0, 0, 128}, HueSat{0, 0}},
		{HueSat{120, 75}, RGBW{0, 255, 0, 64}, HueSat{120, 75}},
		{HueSat{359, 90}, RGBW{255, 0, 5, 25}, HueSat{359, 90}},
		{HueSat{240, 100}, RGBW{0, 0, 255, 0}, HueSat{240, 100}},
		{HueSat{30, 50}, RGBW{255, 127, 0, 128}, HueSat{30, 43}},
	} {
		if got := c.color.RGBW(); got != c.rgbw {
			t.Errorf("%v.RGBW() = %v, want %v", c.color, got, c.rgbw)
		}
		if got := c.rgbw.HueSat(); got != c.back {
			t.Errorf("%v.HueSat() = %v, want %v", c.rgbw, got, c.back)
		}
	}
	if got, want := (RGBW{127, 0, 127, 255}).HueSat(), (RGBW{127, 0, 127, 128}).HueSat(); got != want {
		t.Errorf("white above the maximum gives %v, want %v", got, want)
	}
}

func TestSignature(t *testing.T) {
	key, err := ParseKey(testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := encodeRequest("getPilot", nil, key, time.Unix(1790441723, 0))
	if err != nil {
		t.Fatal(err)
	}
	// Computed with Python's hmac module.
	want := `{"method":"getPilot","env":"pro","params":{"sigTs":1790441723},"hmac":"3ozvewuakaU3A3nJHhEaiMLpzgXq2fMoQqscMPuu1bI="}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestSignatureCoversParamsAsSent(t *testing.T) {
	key, _ := ParseKey(testKey)
	params := Params{"state": true, "note": "<&>"} // characters that encoding/json escapes
	message, err := encodeRequest("setPilot", params, key, time.Unix(1790441723, 0))
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Params json.RawMessage
		HMAC   string
	}
	if err := json.Unmarshal(message, &sent); err != nil {
		t.Fatal(err)
	}
	if want := Sign(key, sent.Params); sent.HMAC != want {
		t.Errorf("hmac = %s, want %s for %s", sent.HMAC, want, sent.Params)
	}
	if _, ok := params["sigTs"]; ok {
		t.Error("signing changed the caller's params")
	}
}

func TestUnsignedRequest(t *testing.T) {
	got, err := encodeRequest("getPilot", nil, nil, time.Time{})
	if want := `{"method":"getPilot","params":{}}`; err != nil || string(got) != want {
		t.Errorf("got %s, %v; want %s", got, err, want)
	}
}

func TestParseKey(t *testing.T) {
	for _, valid := range []string{testKey, strings.ToUpper(testKey), " " + testKey + "\n"} {
		if key, err := ParseKey(valid); err != nil || len(key) != 16 {
			t.Errorf("ParseKey(%q) = %v, %v", valid, key, err)
		}
	}
	for _, invalid := range []string{"", testKey[2:], testKey + "00", "g" + testKey[1:]} {
		if _, err := ParseKey(invalid); err == nil {
			t.Errorf("ParseKey(%q) succeeded", invalid)
		}
	}
}

func TestFindKeys(t *testing.T) {
	const other = "ffeeddccbbaa99887766554433221100"
	export := `{"homes":[{"udp_signing_key":"` + strings.ToUpper(testKey) + `"},
		{"config":{"udp_signing_key":"` + testKey + `"}},{"udp_signing_key":"` + other + `"}],
		"other":{"udp_signing_key":"not-a-key"}}`
	keys, err := FindKeys([]byte(export))
	if want := []string{testKey, other}; err != nil || !slices.Equal(keys, want) {
		t.Errorf("got %v, %v; want %v", keys, err, want)
	}
	if _, err := FindKeys([]byte(`{"udp_signing_key":`)); err == nil {
		t.Error("malformed JSON was accepted")
	}
}

// Replies come from pywizlight's fake bulb and captures.
func TestParsePilot(t *testing.T) {
	for name, c := range map[string]struct {
		reply string
		want  Pilot
	}{
		"colour": {
			`{"mac":"ABCABCABCABC","state":false,"sceneId":0,"r":255,"g":127,"b":0,"c":0,"w":0,"temp":0,"dimming":13}`,
			Pilot{Dimming: ptr(13), Color: ptr(RGBW{255, 127, 0, 0}.HueSat())},
		},
		"white": {
			`{"mac":"abcabcabcabc","rssi":-54,"cnx":"0000","src":"","state":true,"sceneId":0,"temp":2700,"dimming":100}`,
			Pilot{On: true, Dimming: ptr(100), Temp: ptr(2700)},
		},
		"scene": {
			`{"mac":"abcabcabcabc","state":true,"sceneId":5,"speed":120,"dimming":50}`,
			Pilot{On: true, Dimming: ptr(50), SceneID: ptr(5), Speed: ptr(120)},
		},
		"rhythm":            {`{"mac":"abcabcabcabc","state":true,"sceneId":0,"schdPsetId":3}`, Pilot{On: true, SceneID: ptr(1000)}},
		"socket, on or off": {`{"mac":"abcabcabcabc","state":true}`, Pilot{On: true}},
	} {
		got, mac, err := parsePilot([]byte(c.reply))
		if err != nil || mac != "abcabcabcabc" || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v from %s, %v; want %+v", name, got, mac, err, c.want)
		}
	}
}

// Config replies and expected types come from pywizlight's fake_bulb.py and test_bulb_*.py.
func TestDetectCapabilities(t *testing.T) {
	for _, c := range []struct {
		system, ranges string
		want           *Capabilities
	}{
		{`{"moduleName":"ESP20_SHRGB_01ABI"}`, `{"cctRange":[2700,2700,6500,6500]}`,
			&Capabilities{RGB, true, false, &KelvinRange{2700, 6500}, 10}},
		{`{"moduleName":"ESP20_DHRGB_01B"}`, `{"whiteRange":[2700,6500],"extRange":[2200,6500]}`,
			&Capabilities{RGB, true, true, &KelvinRange{2200, 6500}, 10}},
		{`{"moduleName":"ESP05_SHTW_21"}`, `{"extRange":[2700,6500]}`,
			&Capabilities{TunableWhite, true, false, &KelvinRange{2700, 6500}, 10}},
		{`{"moduleName":"ESP06_SHDW9_01"}`, `{}`, &Capabilities{DimmableWhite, true, false, nil, 10}},
		{`{"moduleName":"ESP01_DIMTRIACS_01"}`, `{}`, &Capabilities{DimmableWhite, false, false, nil, 10}},
		{`{"moduleName":"ESP10_SOCKET_06"}`, `{}`, &Capabilities{Socket, false, false, nil, 10}},
		{`{"moduleName":"ESP03_FANDIMS_31"}`, `{}`, &Capabilities{FanDimmable, false, false, nil, 10}},
		{`{"moduleName":"ESP03_DDTW_01"}`, `{}`, &Capabilities{FanTunableWhite, true, false, nil, 10}},
		{`{"moduleName":"ESP25_SHRGB_01"}`, `{"minDimLevel":1}`, &Capabilities{RGB, true, false, nil, 1}},
		{`{"typeId":0,"fwVersion":"1.8.0"}`, `{"whiteRange":[2700,2700]}`, &Capabilities{DimmableWhite, true, false, nil, 10}},
		{`{"moduleName":"INVALID"}`, `{}`, nil},
		{`{"mac":"a8bb50000000"}`, `{}`, nil},
	} {
		var system systemConfig
		var ranges rangeConfig
		if err := json.Unmarshal([]byte(c.system), &system); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(c.ranges), &ranges); err != nil {
			t.Fatal(err)
		}
		if got := detectCapabilities(system, ranges); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s: got %+v, want %+v", c.system, c.ranges, got, c.want)
		}
	}
}

func TestScenes(t *testing.T) {
	for class, want := range map[Class]int{RGB: 37, TunableWhite: 17, DimmableWhite: 8, Socket: 0, FanDimmable: 0, FanTunableWhite: 0} {
		got := Capabilities{Class: class, Effects: true}.Scenes()
		if len(got) != want {
			t.Errorf("%s has %d scenes, want %d", class, len(got), want)
		}
		if !slices.IsSortedFunc(got, func(a, b Scene) int { return strings.Compare(a.Name, b.Name) }) {
			t.Errorf("%s scenes aren't sorted by name", class)
		}
	}
	for id, want := range map[int]string{4: "Party", 1000: "Rhythm", 265: "Custom Mode 10", 201: "Cinematic", 999: "Scene 999"} {
		if got := SceneName(id); got != want {
			t.Errorf("SceneName(%d) = %q, want %q", id, got, want)
		}
	}
}

func TestSubnetBroadcast(t *testing.T) {
	for cidr, want := range map[string]string{"192.168.1.20/24": "192.168.1.255", "10.1.2.3/20": "10.1.15.255", "10.0.0.1/32": "", "fe80::1/64": ""} {
		ip, subnet, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := subnetBroadcast(&net.IPNet{IP: ip, Mask: subnet.Mask})
		if ok != (want != "") || ok && got != netip.MustParseAddr(want) {
			t.Errorf("subnetBroadcast(%s) = %v, %v; want %q", cidr, got, ok, want)
		}
	}
}

func TestToDevice(t *testing.T) {
	for reply, want := range map[string]bool{
		`{"method":"registration","result":{"mac":"A8BB50AABBCC","success":true}}`: true,
		probe: false, // our own broadcast, looped back
		`{"method":"registration","result":{"mac":"../../../etc"}}`: false,
	} {
		var message envelope
		if err := json.Unmarshal([]byte(reply), &message); err != nil {
			t.Fatal(err)
		}
		if _, ok := toDevice(message, netip.Addr{}); ok != want {
			t.Errorf("toDevice(%s) accepted: %v, want %v", reply, ok, want)
		}
	}
}
