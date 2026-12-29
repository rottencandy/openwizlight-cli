package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

// deviceView is a device as shown by list and info, and their JSON format. Fields the device
// didn't answer for are left out.
type deviceView struct {
	Name         string            `json:"name"`
	MAC          string            `json:"mac"`
	IP           string            `json:"ip"`
	Model        string            `json:"model,omitempty"`
	Firmware     string            `json:"firmware,omitempty"`
	Capabilities *wiz.Capabilities `json:"capabilities,omitempty"`
	State        *stateView        `json:"state,omitempty"`
	device       wiz.Device
	system       map[string]any
}

// stateView adds the scene's name to a light's state.
type stateView struct {
	wiz.Pilot
	Scene string `json:"scene,omitempty"`
}

func viewState(p wiz.Pilot) *stateView {
	if p.SceneID == nil {
		return &stateView{Pilot: p}
	}
	return &stateView{p, wiz.SceneName(*p.SceneID)}
}

// view reads a device's details and state at the same time. The view is usable, but
// incomplete, even with an error.
func (s session) view(ctx context.Context, d wiz.Device) (deviceView, error) {
	type pilotResult struct {
		pilot wiz.Pilot
		err   error
	}
	pilots := make(chan pilotResult, 1)
	go func() {
		pilot, err := s.client.GetPilot(ctx, d.IP)
		pilots <- pilotResult{pilot, err}
	}()
	details, err := s.details(ctx, d)
	result := <-pilots

	view := deviceView{
		Name:         s.nameOf(d, details.Caps),
		MAC:          d.MAC,
		IP:           d.IP.String(),
		Model:        details.Model,
		Firmware:     details.Firmware,
		Capabilities: details.Caps,
		device:       d,
		system:       details.System,
	}
	if result.err == nil {
		view.State = viewState(result.pilot)
	}
	return view, s.explain(view.Name, cmp.Or(err, result.err))
}

func byIP(a, b deviceView) int { return a.device.IP.Compare(b.device.IP) }

func list(ctx context.Context, s session, opts options, args []string) error {
	if len(args) > 0 {
		return usageError("list takes no arguments")
	}
	// A device that answered discovery is listed even if it doesn't answer anything else.
	views, err := each(s.discoverAll(ctx, opts), func(d wiz.Device) (deviceView, error) {
		view, _ := s.view(ctx, d)
		return view, nil
	})
	slices.SortFunc(views, byIP)
	if opts.json {
		return cmp.Or(printJSON(s.Stdout, append([]deviceView{}, views...)), err)
	}
	if len(views) > 0 {
		table := tabwriter.NewWriter(s.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(table, "NAME\tMAC\tIP\tSTATE")
		for _, v := range views {
			fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", v.Name, v.MAC, v.IP, describe(v.State))
		}
		table.Flush()
	}
	return err
}

func info(ctx context.Context, s session, opts options, args []string) error {
	devices, err := s.selectDevices(ctx, opts, args)
	if err != nil {
		return err
	}
	views, err := each(devices, func(d wiz.Device) (deviceView, error) { return s.view(ctx, d) })
	slices.SortFunc(views, byIP)
	if opts.json {
		return cmp.Or(printJSON(s.Stdout, append([]deviceView{}, views...)), err)
	}
	for i, v := range views {
		if i > 0 {
			fmt.Fprintln(s.Stdout)
		}
		printInfo(s.Stdout, v)
	}
	return err
}

func printInfo(w io.Writer, v deviceView) {
	fmt.Fprintln(w, v.Name)
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	row := func(label, value string) {
		if value != "" {
			fmt.Fprintf(table, "  %s\t%s\n", label, value)
		}
	}
	row("State", describe(v.State))
	row("Kind", describeCaps(v.Capabilities))
	row("IP", v.IP)
	for _, field := range slices.Sorted(maps.Keys(v.system)) {
		value, isString := v.system[field].(string)
		if !isString {
			encoded, _ := json.Marshal(v.system[field]) // came from JSON, so can't fail
			value = string(encoded)
		}
		row(field, value)
	}
	table.Flush()
}

func describeCaps(caps *wiz.Capabilities) string {
	if caps == nil {
		return "unknown"
	}
	parts := []string{caps.Class.Label()}
	if caps.Class.HasTemp() && caps.Kelvin != nil {
		parts = append(parts, fmt.Sprintf("%d-%d K", caps.Kelvin.Min, caps.Kelvin.Max))
	}
	if caps.Class.HasBrightness() {
		parts = append(parts, fmt.Sprintf("dims to %d%%", caps.MinDimming))
	}
	if caps.DualHead {
		parts = append(parts, "dual head")
	}
	return strings.Join(parts, "; ")
}

// describe summarises a light's state, e.g. "on, 80%, 2700 K".
func describe(state *stateView) string {
	if state == nil {
		return "unknown"
	}
	if !state.On {
		return "off"
	}
	parts := []string{"on"}
	if state.Dimming != nil {
		parts = append(parts, fmt.Sprintf("%d%%", *state.Dimming))
	}
	switch {
	case state.SceneID != nil:
		parts = append(parts, state.Scene)
		if state.Speed != nil {
			parts = append(parts, fmt.Sprintf("speed %d", *state.Speed))
		}
	case state.Color != nil:
		parts = append(parts, describeColor(*state.Color))
	case state.Temp != nil:
		parts = append(parts, fmt.Sprintf("%d K", *state.Temp))
	}
	return strings.Join(parts, ", ")
}

func describeColor(c wiz.HueSat) string {
	return fmt.Sprintf("hue %d saturation %d%%", c.Hue, c.Saturation)
}

func scenes(ctx context.Context, s session, opts options, args []string) error {
	available := wiz.Scenes()
	switch len(args) {
	case 0:
	case 1:
		devices, err := s.selectDevices(ctx, opts, args)
		if err != nil {
			return err
		}
		perDevice, err := each(devices, func(d wiz.Device) ([]wiz.Scene, error) {
			caps, err := s.capabilities(ctx, d)
			if err == nil && caps == nil {
				err = fmt.Errorf("couldn't tell what kind of device this is")
			}
			if err != nil {
				return nil, s.explain(args[0], err)
			}
			return caps.Scenes(), nil
		})
		if err != nil {
			return err
		}
		available = slices.Concat(perDevice...)
	default:
		return usageError("name at most one device")
	}
	if opts.json {
		return printJSON(s.Stdout, append([]wiz.Scene{}, available...))
	}
	for _, scene := range available {
		fmt.Fprintf(s.Stdout, "%3d  %s\n", scene.ID, scene.Name)
	}
	return nil
}

// stateEvent is one line of watch's JSON output.
type stateEvent struct {
	Time  time.Time  `json:"time"`
	Name  string     `json:"name"`
	MAC   string     `json:"mac"`
	State *stateView `json:"state,omitempty"`
	Error string     `json:"error,omitempty"`
}

func watch(ctx context.Context, s session, opts options, args []string) error {
	opts.all = len(args) == 0
	selected, err := s.selectDevices(ctx, opts, args)
	if err != nil {
		return err
	}
	names := map[string]string{}
	var devices []wiz.Device
	for device, err := range selected {
		if err != nil {
			return err
		}
		devices = append(devices, device)
	}
	for _, d := range devices {
		// Only used for the default name, so a device that doesn't answer is still watched.
		caps, _ := s.capabilities(ctx, d)
		names[d.MAC] = s.nameOf(d, caps)
	}

	// Devices report their state repeatedly, so print only what differs from last time.
	last := map[string]string{}
	return s.client.Watch(ctx, devices, func(e wiz.Event) {
		event := stateEvent{Time: time.Now(), Name: names[e.Device.MAC], MAC: e.Device.MAC}
		var line string
		if e.Err != nil {
			event.Error = e.Err.Error()
			line = s.explain(event.Name, e.Err).Error()
		} else {
			event.State = viewState(e.Pilot)
			line = event.Name + ": " + describe(event.State)
		}
		if last[event.MAC] == line {
			return
		}
		last[event.MAC] = line
		if opts.json {
			json.NewEncoder(s.Stdout).Encode(event)
			return
		}
		fmt.Fprintf(s.Stdout, "%s  %s\n", event.Time.Format(time.TimeOnly), line)
	})
}

func printJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
