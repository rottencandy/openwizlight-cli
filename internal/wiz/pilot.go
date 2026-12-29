package wiz

import "encoding/json"

// Pilot is a light's state, as reported by getPilot and syncPilot. Nil fields weren't
// reported or don't apply to the current mode.
type Pilot struct {
	On      bool    `json:"on"`
	Dimming *int    `json:"dimming,omitempty"` // percent; nil on devices that don't dim
	Temp    *int    `json:"temp,omitempty"`    // Kelvin; nil outside white mode
	Color   *HueSat `json:"color,omitempty"`   // nil unless showing a colour
	SceneID *int    `json:"sceneId,omitempty"` // nil when no scene is running
	Speed   *int    `json:"speed,omitempty"`   // effect speed, 10–200
}

type rawPilot struct {
	MAC        string           `json:"mac"`
	State      bool             `json:"state"`
	Dimming    *int             `json:"dimming"`
	Temp       int              `json:"temp"`
	R          *int             `json:"r"`
	G          *int             `json:"g"`
	B          *int             `json:"b"`
	W          int              `json:"w"`
	SceneID    int              `json:"sceneId"`
	SchdPsetID *json.RawMessage `json:"schdPsetId"`
	Speed      *int             `json:"speed"`
}

// parsePilot reads light state and the sender's MAC from a getPilot result or syncPilot params.
func parsePilot(data []byte) (Pilot, string, error) {
	var raw rawPilot
	if err := json.Unmarshal(data, &raw); err != nil {
		return Pilot{}, "", err
	}
	pilot := Pilot{
		On:      raw.State,
		Dimming: raw.Dimming,
		Temp:    positive(raw.Temp),
		SceneID: positive(raw.SceneID),
		Speed:   raw.Speed,
	}
	if raw.R != nil && raw.G != nil && raw.B != nil {
		color := RGBW{*raw.R, *raw.G, *raw.B, raw.W}.HueSat()
		pilot.Color = &color
	}
	// Like pywizlight, a Rhythm schedule takes precedence over any scene.
	if raw.SchdPsetID != nil {
		pilot.SceneID = positive(RhythmSceneID)
	}
	return pilot, normalizeMAC(raw.MAC), nil
}

// positive returns nil for zero, which devices report for modes they aren't in.
func positive(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

// The functions below build setPilot params. All but Power(false) and Speed also switch the
// light on, as pywizlight's turn_on does. Clamping uses caps, or defaults if it's nil.

func Power(on bool) Params { return Params{"state": on} }

func Brightness(percent int, caps *Capabilities) Params {
	lowest := defaultMinDimming
	if caps != nil {
		lowest = caps.MinDimming
	}
	return Params{"state": true, "dimming": clamp(percent, lowest, maxDimming)}
}

func Temp(kelvin int, caps *Capabilities) Params {
	limits := defaultKelvin
	if caps != nil && caps.Kelvin != nil {
		limits = *caps.Kelvin
	}
	return Params{"state": true, "temp": clamp(kelvin, limits.Min, limits.Max)}
}

func Color(color HueSat) Params {
	c := color.RGBW()
	return Params{"state": true, "r": c.R, "g": c.G, "b": c.B, "w": c.W}
}

func SetScene(id int) Params { return Params{"state": true, "sceneId": id} }

func Speed(speed int) Params { return Params{"speed": clamp(speed, minSpeed, maxSpeed)} }

func clamp(n, lowest, highest int) int { return min(max(n, lowest), highest) }
