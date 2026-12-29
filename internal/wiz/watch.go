package wiz

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/netip"
	"sync"
	"time"
)

// keepAlive is how often registration must be renewed for a device to keep pushing.
const keepAlive = 20 * time.Second

// Event is a device's state, or Err if the device couldn't be reached.
type Event struct {
	Device Device
	Pilot  Pilot
	Err    error
}

// Watch registers for the devices' pushes and passes each reported state to emit until ctx
// is cancelled. It also reads the state on every registration, to report the initial state
// and catch lost pushes, so the same state can be emitted repeatedly.
func (c Client) Watch(ctx context.Context, devices []Device, emit func(Event)) error {
	ctx, cancel := context.WithCancel(ctx)
	conn, err := listen(ctx, c.PushPort)
	if err != nil {
		cancel()
		return err
	}
	var workers sync.WaitGroup
	defer func() {
		cancel()
		conn.Close()
		workers.Wait()
	}()

	events := make(chan Event)
	send := func(e Event) {
		select {
		case events <- e:
		case <-ctx.Done():
		}
	}
	failed := make(chan error, 1)
	workers.Go(func() { failed <- receivePushes(conn, devices, send) })

	id := make([]byte, 6)
	rand.Read(id)
	phoneMAC := hex.EncodeToString(id) // any MAC will do
	for _, device := range devices {
		workers.Go(func() {
			for ctx.Err() == nil {
				pilot, err := c.registerAndRead(ctx, device.IP, phoneMAC)
				send(Event{device, pilot, err})
				select {
				case <-time.After(keepAlive):
				case <-ctx.Done():
				}
			}
		})
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-failed:
			if ctx.Err() != nil {
				return nil
			}
			return err
		case e := <-events:
			if ctx.Err() == nil { // requests cut short by cancellation are not failures
				emit(e)
			}
		}
	}
}

// receivePushes sends the state in each syncPilot message from one of the devices, until
// the connection fails or is closed. Anything else on the port, such as the WiZ app's
// probes, is ignored.
func receivePushes(conn *net.UDPConn, devices []Device, send func(Event)) error {
	byMAC := map[string]Device{}
	for _, d := range devices {
		byMAC[d.MAC] = d
	}
	toEvent := func(message envelope, _ netip.Addr) (Event, bool) {
		if message.Method != "syncPilot" {
			return Event{}, false
		}
		pilot, mac, err := parsePilot(message.Params)
		device, known := byMAC[mac]
		return Event{Device: device, Pilot: pilot}, err == nil && known
	}
	for {
		event, _, err := receive(conn, time.Time{}, toEvent)
		if err != nil {
			return err
		}
		send(event)
	}
}

// registerAndRead asks a device to push its state changes to this computer, then reads its
// current state.
func (c Client) registerAndRead(ctx context.Context, ip netip.Addr, phoneMAC string) (Pilot, error) {
	phoneIP, err := c.sourceIP(ip)
	if err != nil {
		return Pilot{}, err
	}
	params := Params{"phoneIp": phoneIP.String(), "register": true, "phoneMac": phoneMAC}
	if _, err := c.Request(ctx, ip, "registration", params); err != nil {
		return Pilot{}, err
	}
	return c.GetPilot(ctx, ip)
}

// sourceIP returns the local address that routes to ip. Connecting a UDP socket sends
// nothing; it only selects the route.
func (c Client) sourceIP(ip netip.Addr) (netip.Addr, error) {
	conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, c.DevicePort)))
	if err != nil {
		return netip.Addr{}, err
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap(), nil
}
