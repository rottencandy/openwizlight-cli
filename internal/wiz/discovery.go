package wiz

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net"
	"net/netip"
	"time"
)

const probeInterval = time.Second

// probe asks devices to unregister a made-up phone. That is harmless, and they answer with
// their MAC.
const probe = `{"method":"registration","params":{"phoneMac":"AAAAAAAAAAAA","register":false,"phoneIp":"1.2.3.4","id":"1"}}`

// Discover broadcasts a probe every second for the given time and yields each device once,
// as soon as it answers. Stop iterating to end the scan early.
func (c Client) Discover(ctx context.Context, window time.Duration) iter.Seq2[Device, error] {
	return func(yield func(Device, error) bool) {
		conn, err := listen(ctx, c.DiscoveryPort)
		if err != nil {
			yield(Device{}, err)
			return
		}
		defer conn.Close()

		seen := map[string]bool{}
		end := time.Now().Add(window)
		for time.Now().Before(end) {
			if err := c.sendProbe(conn); err != nil {
				yield(Device{}, contextError(ctx, err))
				return
			}
			probeEnd := time.Now().Add(probeInterval)
			if probeEnd.After(end) {
				probeEnd = end
			}
			for {
				device, ok, err := receive(conn, probeEnd, toDevice)
				if err != nil {
					yield(Device{}, contextError(ctx, err))
					return
				}
				if !ok {
					break
				}
				if seen[device.MAC] {
					continue
				}
				seen[device.MAC] = true
				if !yield(device, nil) {
					return
				}
			}
		}
	}
}

// sendProbe broadcasts to every address, failing only if none of them could be reached.
func (c Client) sendProbe(conn *net.UDPConn) error {
	var errs []error
	addrs := c.Broadcast()
	for _, addr := range addrs {
		if _, err := conn.WriteToUDPAddrPort([]byte(probe), netip.AddrPortFrom(addr, c.DevicePort)); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) < len(addrs) {
		return nil
	}
	return errors.Join(errs...)
}

// toDevice reads a discovery reply. Our own broadcast loops back without a result, and is
// rejected.
func toDevice(message envelope, from netip.Addr) (Device, bool) {
	var result struct {
		MAC string `json:"mac"`
	}
	if message.Result == nil || json.Unmarshal(message.Result, &result) != nil {
		return Device{}, false
	}
	mac := normalizeMAC(result.MAC)
	return Device{MAC: mac, IP: from}, validMAC(mac)
}

// broadcastAddrs returns 255.255.255.255 plus every interface's subnet broadcast address.
// The former leaves through one interface only, which may be the wrong one with a VPN or
// Docker.
func broadcastAddrs() []netip.Addr {
	addrs := []netip.Addr{netip.AddrFrom4([4]byte{255, 255, 255, 255})}
	interfaces, err := net.Interfaces()
	if err != nil {
		return addrs
	}
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		assigned, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range assigned {
			if ipNet, ok := a.(*net.IPNet); ok {
				if addr, ok := subnetBroadcast(ipNet); ok {
					addrs = append(addrs, addr)
				}
			}
		}
	}
	return addrs
}

// subnetBroadcast returns the last address of an IPv4 subnet; /31 and /32 have no broadcast.
func subnetBroadcast(subnet *net.IPNet) (netip.Addr, bool) {
	ip := subnet.IP.To4()
	ones, bits := subnet.Mask.Size()
	if ip == nil || bits != 32 || ones > 30 {
		return netip.Addr{}, false
	}
	var last [4]byte
	for i := range last {
		last[i] = ip[i] | ^subnet.Mask[i]
	}
	return netip.AddrFrom4(last), true
}
