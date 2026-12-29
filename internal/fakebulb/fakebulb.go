// Package fakebulb runs a WiZ device on the loopback interface, for tests.
package fakebulb

import (
	"encoding/json"
	"maps"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/rottencandy/openwizlight-cli/internal/wiz"
)

// Options describe the device. Zero values give an unsigned RGB bulb.
type Options struct {
	MAC    string
	Module string
	Key    []byte         // if set, unsigned writes and wrongly signed requests are rejected
	State  map[string]any // initial getPilot result
	Drop   int            // number of requests to ignore before answering
	OldFW  bool           // lacks getModelConfig, like firmware before 1.22
}

type Bulb struct {
	conn     *net.UDPConn
	opts     Options
	pushPort uint16

	mu       sync.Mutex
	state    map[string]any
	received []string // methods, in order
	pushTo   netip.AddrPort
}

// Start runs a bulb until the test ends.
func Start(t *testing.T, opts Options) *Bulb {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if opts.MAC == "" {
		opts.MAC = "a8bb50aabbcc"
	}
	if opts.Module == "" {
		opts.Module = "ESP01_SHRGB1C_31"
	}
	state := map[string]any{"state": true, "dimming": 80, "temp": 2700, "sceneId": 0}
	if opts.State != nil {
		state = maps.Clone(opts.State)
	}
	state["mac"] = opts.MAC
	b := &Bulb{conn: conn, opts: opts, state: state, pushPort: freePort(t)}
	done := make(chan struct{})
	go func() { defer close(done); b.serve() }()
	t.Cleanup(func() { conn.Close(); <-done })
	return b
}

func freePort(t *testing.T) uint16 {
	t.Helper()
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Port()
}

// Client returns a client whose ports and broadcasts lead only to this bulb.
func (b *Bulb) Client(key []byte) wiz.Client {
	return wiz.Client{
		Key:           key,
		DevicePort:    b.conn.LocalAddr().(*net.UDPAddr).AddrPort().Port(),
		PushPort:      b.pushPort,
		Broadcast:     func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("127.0.0.1")} },
		SendIntervals: []time.Duration{200 * time.Millisecond, 200 * time.Millisecond},
	}
}

// State returns a copy of the current getPilot result.
func (b *Bulb) State() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	return maps.Clone(b.state)
}

// Received returns the methods of all requests so far.
func (b *Bulb) Received() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.received...)
}

// Change alters the state as if from another app, and pushes it if a host is registered.
func (b *Bulb) Change(params map[string]any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.apply(params)
	if b.pushTo.IsValid() {
		b.send(map[string]any{"method": "syncPilot", "env": "pro", "params": b.state}, b.pushTo)
	}
}

type request struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	HMAC   string          `json:"hmac"`
}

func (b *Bulb) serve() {
	buf := make([]byte, 4096)
	for {
		n, from, err := b.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		var req request
		var params map[string]any
		if json.Unmarshal(buf[:n], &req) != nil || json.Unmarshal(req.Params, &params) != nil {
			continue
		}
		b.mu.Lock()
		b.received = append(b.received, req.Method)
		if len(b.received) > b.opts.Drop {
			b.send(b.reply(req, params), from)
		}
		b.mu.Unlock()
	}
}

func (b *Bulb) reply(req request, params map[string]any) map[string]any {
	fail := func(code int, message string) map[string]any {
		return map[string]any{"method": req.Method, "env": "pro", "error": map[string]any{"code": code, "message": message}}
	}
	succeed := func(result map[string]any) map[string]any {
		return map[string]any{"method": req.Method, "env": "pro", "result": result}
	}
	if b.opts.Key != nil {
		switch {
		case req.HMAC == "" && req.Method == "setPilot":
			return fail(wiz.CodeInvalidParams, "Invalid params")
		case req.HMAC != "" && req.HMAC != wiz.Sign(b.opts.Key, req.Params):
			return fail(wiz.CodeSecurity, "Security error")
		}
	}
	switch req.Method {
	case "getPilot":
		return succeed(b.state)
	case "setPilot":
		b.apply(params)
		return succeed(map[string]any{"success": true})
	case "registration":
		if params["register"] == true {
			b.pushTo = netip.AddrPortFrom(netip.MustParseAddr(params["phoneIp"].(string)), b.pushPort)
		}
		return succeed(map[string]any{"mac": b.opts.MAC, "success": true})
	case "getSystemConfig":
		return succeed(map[string]any{"mac": b.opts.MAC, "moduleName": b.opts.Module, "fwVersion": "1.31.0"})
	case "getModelConfig":
		if !b.opts.OldFW {
			return succeed(map[string]any{"cctRange": []int{2200, 2700, 6500, 6500}, "minDimLevel": 5})
		}
	case "getUserConfig":
		return succeed(map[string]any{"extRange": []int{2700, 6500}})
	case "reboot":
		return succeed(map[string]any{"success": true})
	}
	return fail(wiz.CodeMethodNotFound, "Method not found")
}

// apply merges params into the state, leaving the modes that a real light would leave.
func (b *Bulb) apply(params map[string]any) {
	_, temp := params["temp"]
	_, color := params["r"]
	_, scene := params["sceneId"]
	if temp || color || scene {
		for _, field := range []string{"temp", "r", "g", "b", "w", "sceneId"} {
			delete(b.state, field)
		}
	}
	maps.Copy(b.state, params)
	delete(b.state, "sigTs")
}

func (b *Bulb) send(message map[string]any, to netip.AddrPort) {
	data, err := json.Marshal(message)
	if err != nil {
		panic(err)
	}
	b.conn.WriteToUDPAddrPort(data, to)
}
