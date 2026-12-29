package wiz

import (
	"encoding/json"
	"slices"
	"strings"
)

// Class is a kind of WiZ device, mirroring pywizlight's BulbClass.
type Class string

const (
	RGB             Class = "rgb"
	TunableWhite    Class = "tunable-white"
	DimmableWhite   Class = "dimmable-white"
	Socket          Class = "socket"
	FanDimmable     Class = "fan-dimmable"
	FanTunableWhite Class = "fan-tunable-white"
)

// Label is the class's display name, or "WiZ" for an unknown class.
func (c Class) Label() string {
	switch c {
	case RGB:
		return "RGB tunable"
	case TunableWhite:
		return "Tunable white"
	case DimmableWhite:
		return "Dimmable white"
	case Socket:
		return "Socket"
	case FanDimmable:
		return "Fan, dimmable"
	case FanTunableWhite:
		return "Fan, tunable white"
	}
	return "WiZ"
}

func (c Class) HasBrightness() bool { return c != Socket }
func (c Class) HasTemp() bool       { return c == RGB || c == TunableWhite || c == FanTunableWhite }
func (c Class) HasColor() bool      { return c == RGB }

// Limits used when a device doesn't report its own, as in pywizlight.
const (
	defaultMinDimming = 10
	maxDimming        = 100
	minSpeed          = 10
	maxSpeed          = 200
)

var defaultKelvin = KelvinRange{1000, 10000}

type KelvinRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Capabilities is what a device can do, derived from its config replies.
type Capabilities struct {
	Class    Class `json:"class"`
	Effects  bool  `json:"effects"`  // runs scenes
	DualHead bool  `json:"dualHead"` // has separate up and down lights
	// Kelvin is the supported colour temperature range, nil if the device didn't report one.
	Kelvin     *KelvinRange `json:"kelvin,omitempty"`
	MinDimming int          `json:"minDimming"` // lowest brightness percentage accepted
}

type systemConfig struct {
	ModuleName string           `json:"moduleName"`
	FwVersion  string           `json:"fwVersion"`
	TypeID     *json.RawMessage `json:"typeId"` // only on firmware too old to report moduleName
}

// rangeConfig holds the fields used from getModelConfig (cctRange, minDimLevel) and
// getUserConfig (extRange).
type rangeConfig struct {
	ExtRange    []float64 `json:"extRange"`
	CctRange    []float64 `json:"cctRange"`
	MinDimLevel *int      `json:"minDimLevel"`
}

func (r rangeConfig) kelvin() *KelvinRange {
	for _, kelvins := range [][]float64{r.ExtRange, r.CctRange} {
		if len(kelvins) > 0 {
			return &KelvinRange{int(slices.Min(kelvins)), int(slices.Max(kelvins))}
		}
	}
	return nil
}

// detectCapabilities derives capabilities like pywizlight's BulbType.from_data, or returns
// nil if the device can't be identified.
func detectCapabilities(system systemConfig, ranges rangeConfig) *Capabilities {
	caps, ok := Capabilities{Class: DimmableWhite, Effects: true}, system.TypeID != nil
	if system.ModuleName != "" {
		caps, ok = classify(system.ModuleName)
	}
	if !ok {
		return nil
	}
	caps.Kelvin = ranges.kelvin()
	caps.MinDimming = defaultMinDimming
	if ranges.MinDimLevel != nil {
		caps.MinDimming = *ranges.MinDimLevel
	}
	return &caps
}

// classify parses the second "_"-separated part of a module name such as
// "ESP01_SHRGB1C_31". The checks run in pywizlight's order, since "DDTW" also contains "TW".
func classify(moduleName string) (Capabilities, bool) {
	parts := strings.Split(moduleName, "_")
	if len(parts) < 2 {
		return Capabilities{}, false
	}
	has := func(s string) bool { return strings.Contains(parts[1], s) }
	dualHead := has("DH")
	switch {
	case has("RGB"):
		return Capabilities{Class: RGB, Effects: true, DualHead: dualHead}, true
	case has("DDTW"):
		return Capabilities{Class: FanTunableWhite, Effects: true, DualHead: dualHead}, true
	case has("TW"):
		return Capabilities{Class: TunableWhite, Effects: true, DualHead: dualHead}, true
	case has("SOCKET"):
		return Capabilities{Class: Socket, DualHead: dualHead}, true
	case has("FANDIM"):
		return Capabilities{Class: FanDimmable, DualHead: dualHead}, true
	}
	return Capabilities{Class: DimmableWhite, Effects: dualHead || has("SH"), DualHead: dualHead}, true
}
