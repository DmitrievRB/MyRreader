package directsync

import (
	"fmt"
	"net"
	"strings"

	"github.com/grandcat/zeroconf"
)

const (
	// MDNSServiceType is the DNS-SD service type advertised by the PC hub.
	MDNSServiceType = "_istochnik-sync._tcp"
	// MDNSDomain is the local multicast DNS domain.
	MDNSDomain = "local."
)

// Advertiser wraps the pure-Go mDNS/DNS-SD server lifecycle.
type Advertiser struct {
	server *zeroconf.Server
}

// StartMDNS announces _istochnik-sync._tcp.local. with TXT record deviceId=<id> strictly on ifaces.
func StartMDNS(instance, deviceID string, port int, ifaces []LANInterface) (*Advertiser, error) {
	if port <= 0 {
		return nil, fmt.Errorf("mdns: invalid port %d", port)
	}
	name := sanitizeMDNSInstance(instance)
	txt := []string{
		"deviceId=" + strings.TrimSpace(deviceID),
		"v=1",
	}

	var ips []string
	var netIfaces []net.Interface
	for _, item := range ifaces {
		if item.IP != nil {
			ips = append(ips, item.IP.String())
		}
		if item.NetInterface.Index != 0 {
			netIfaces = append(netIfaces, item.NetInterface)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("mdns: no usable LAN IPv4 addresses")
	}

	hostLabel := name + ".local."
	srv, err := zeroconf.RegisterProxy(
		name,
		MDNSServiceType,
		MDNSDomain,
		port,
		hostLabel,
		ips,
		txt,
		netIfaces,
	)
	if err != nil {
		return nil, fmt.Errorf("mdns register: %w", err)
	}
	return &Advertiser{server: srv}, nil
}

// Stop sends mDNS goodbye packets and releases UDP sockets.
func (a *Advertiser) Stop() {
	if a != nil && a.server != nil {
		a.server.Shutdown()
		a.server = nil
	}
}

func sanitizeMDNSInstance(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "Istochnik"
	}
	var b strings.Builder
	for _, r := range trimmed {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "Istochnik"
	}
	return res
}
