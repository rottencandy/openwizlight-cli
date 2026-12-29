// Package wiz speaks the WiZ local protocol: JSON over UDP, described in docs/wiz-protocol.md.
package wiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

const maxDatagramSize = 4096

// ErrNoResponse means a device never answered a request.
var ErrNoResponse = errors.New("no response")

// Client talks to WiZ devices. [NewClient] sets the standard values; tests use others.
type Client struct {
	Key           []byte // signs every request, unless nil
	DevicePort    uint16 // where devices listen
	DiscoveryPort uint16 // local port for discovery replies
	PushPort      uint16 // local port for syncPilot pushes
	Broadcast     func() []netip.Addr
	// SendIntervals is how long to wait for a reply after each send of a request. UDP drops
	// packets, so requests are resent with increasing waits.
	SendIntervals []time.Duration
}

// NewClient returns a client using the standard WiZ ports. key may be nil.
func NewClient(key []byte) Client {
	return Client{
		Key:           key,
		DevicePort:    38899,
		DiscoveryPort: 38899,
		PushPort:      38900,
		Broadcast:     broadcastAddrs,
		SendIntervals: []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 2 * time.Second},
	}
}

// Device is a device's address and permanent identity.
type Device struct {
	MAC string // 12 lowercase hex digits
	IP  netip.Addr
}

// Details is what a device says about itself.
type Details struct {
	Model    string
	Firmware string
	System   map[string]any // the whole getSystemConfig result
	Caps     *Capabilities  // nil if the device couldn't be identified
}

// Request sends a request and returns the reply's result, resending until one arrives.
func (c Client) Request(ctx context.Context, ip netip.Addr, method string, params Params) (json.RawMessage, error) {
	message, err := encodeRequest(method, params, c.Key, time.Now())
	if err != nil {
		return nil, err
	}
	conn, err := listen(ctx, 0)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	isReply := func(e envelope, from netip.Addr) (envelope, bool) {
		return e, e.Method == method && from == ip
	}
	for _, wait := range c.SendIntervals {
		if _, err := conn.WriteToUDPAddrPort(message, netip.AddrPortFrom(ip, c.DevicePort)); err != nil {
			return nil, contextError(ctx, err)
		}
		reply, ok, err := receive(conn, time.Now().Add(wait), isReply)
		switch {
		case err != nil:
			return nil, contextError(ctx, err)
		case !ok:
			continue
		case reply.Error != nil:
			reply.Error.Method = method
			return nil, reply.Error
		case reply.Result == nil:
			return nil, fmt.Errorf("%s reply has no result", method)
		}
		return reply.Result, nil
	}
	return nil, ErrNoResponse
}

// SetPilot changes a light's state. Build params with [Power], [Brightness] and so on.
func (c Client) SetPilot(ctx context.Context, ip netip.Addr, params Params) error {
	result, err := c.Request(ctx, ip, "setPilot", params)
	if err != nil {
		return err
	}
	var reply struct {
		Success *bool `json:"success"`
	}
	if err := json.Unmarshal(result, &reply); err != nil {
		return err
	}
	if reply.Success != nil && !*reply.Success {
		return errors.New("the device didn't apply the change")
	}
	return nil
}

// GetPilot returns a light's state.
func (c Client) GetPilot(ctx context.Context, ip netip.Addr) (Pilot, error) {
	pilot, _, err := c.pilotAndMAC(ctx, ip)
	return pilot, err
}

// Identify returns the device at an IP address.
func (c Client) Identify(ctx context.Context, ip netip.Addr) (Device, error) {
	_, mac, err := c.pilotAndMAC(ctx, ip)
	if err == nil && !validMAC(mac) {
		err = errors.New("the device didn't report its MAC address")
	}
	return Device{MAC: mac, IP: ip}, err
}

func (c Client) pilotAndMAC(ctx context.Context, ip netip.Addr) (Pilot, string, error) {
	result, err := c.Request(ctx, ip, "getPilot", nil)
	if err != nil {
		return Pilot{}, "", err
	}
	return parsePilot(result)
}

// Reboot restarts a device. It's unreachable until it rejoins Wi-Fi.
func (c Client) Reboot(ctx context.Context, ip netip.Addr) error {
	_, err := c.Request(ctx, ip, "reboot", nil)
	return err
}

// GetDetails asks a device for its model and firmware, and detects what it supports.
func (c Client) GetDetails(ctx context.Context, ip netip.Addr) (Details, error) {
	result, err := c.Request(ctx, ip, "getSystemConfig", nil)
	if err != nil {
		return Details{}, err
	}
	var system systemConfig
	var all map[string]any
	if err := errors.Join(json.Unmarshal(result, &system), json.Unmarshal(result, &all)); err != nil {
		return Details{}, err
	}
	ranges, err := c.getRanges(ctx, ip)
	if err != nil {
		return Details{}, err
	}
	return Details{
		Model:    system.ModuleName,
		Firmware: system.FwVersion,
		System:   all,
		Caps:     detectCapabilities(system, ranges),
	}, nil
}

// getRanges reads getModelConfig, or getUserConfig on firmware older than 1.22. It returns
// no ranges if the firmware has neither.
func (c Client) getRanges(ctx context.Context, ip netip.Addr) (rangeConfig, error) {
	for _, method := range []string{"getModelConfig", "getUserConfig"} {
		result, err := c.Request(ctx, ip, method, nil)
		if deviceErr, ok := errors.AsType[*DeviceError](err); ok && deviceErr.Code == CodeMethodNotFound {
			continue
		}
		if err != nil {
			return rangeConfig{}, err
		}
		var ranges rangeConfig
		return ranges, json.Unmarshal(result, &ranges)
	}
	return rangeConfig{}, nil
}

// listen opens a UDP socket on port (0 for any) that is closed when ctx is cancelled.
// SO_REUSEADDR lets it share the fixed WiZ ports with other programs that also set it; Go
// already sets SO_BROADCAST on UDP sockets.
func listen(ctx context.Context, port uint16) (*net.UDPConn, error) {
	config := net.ListenConfig{Control: func(_, _ string, raw syscall.RawConn) error {
		var optErr error
		err := raw.Control(func(fd uintptr) {
			optErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		})
		return errors.Join(err, optErr)
	}}
	conn, err := config.ListenPacket(ctx, "udp4", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { conn.Close() })
	return conn.(*net.UDPConn), nil
}

// receive returns the first message that pick accepts, or false if none arrives by the
// deadline. A zero deadline waits forever. Datagrams that aren't JSON are skipped.
func receive[T any](conn *net.UDPConn, deadline time.Time, pick func(envelope, netip.Addr) (T, bool)) (T, bool, error) {
	var none T
	if err := conn.SetReadDeadline(deadline); err != nil {
		return none, false, err
	}
	buf := make([]byte, maxDatagramSize)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
			return none, false, nil
		}
		if err != nil {
			return none, false, err
		}
		var message envelope
		if json.Unmarshal(buf[:n], &message) != nil {
			continue
		}
		if picked, ok := pick(message, from.Addr().Unmap()); ok {
			return picked, true, nil
		}
	}
}

// contextError replaces the "closed connection" error that cancellation causes.
func contextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
