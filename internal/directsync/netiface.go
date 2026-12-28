package directsync

import (
	"fmt"
	"net"
	"sort"
	"strings"
)

// DefaultPort is the default HTTPS listen port for the direct LAN sync hub.
const DefaultPort = 48731

// LANInterface describes a physical/usable local network interface and its primary IPv4 address.
type LANInterface struct {
	Name         string
	Index        int
	IP           net.IP
	NetInterface net.Interface
	Priority     int
}

var virtualOrVPNPrefixes = []string{
	"hyper-v",
	"vethernet",
	"wsl",
	"virtualbox",
	"vbox",
	"vmware",
	"vmnet",
	"tap",
	"tun",
	"wintun",
	"tailscale",
	"wireguard",
	"zerotier",
	"hamachi",
	"nordlynx",
	"openvpn",
	"loopback",
	"docker",
	"br-",
	"veth",
	"teredo",
	"isatap",
	"km-test",
}

// IsVirtualOrVPNInterfaceName reports whether an OS network adapter name belongs to a virtual/VPN interface.
func IsVirtualOrVPNInterfaceName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	for _, pat := range virtualOrVPNPrefixes {
		if strings.Contains(lower, pat) {
			return true
		}
	}
	return false
}

// IsUsableLANIPv4 reports whether ip is a private IPv4 address suitable for home/office LAN sync
// (excluding loopback, link-local 169.254.x.x, multicast, and unspecified addresses).
func IsUsableLANIPv4(ip net.IP) bool {
	if ip == nil {
		return false
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	if ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsMulticast() || ip4.IsUnspecified() {
		return false
	}
	// Explicitly guard against 169.254.0.0/16 regardless of standard library helper behavior.
	if ip4[0] == 169 && ip4[1] == 254 {
		return false
	}
	return ip4.IsPrivate()
}

func interfacePriority(name string) int {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "wi-fi") || strings.Contains(lower, "wifi") ||
		strings.Contains(lower, "wlan") || strings.Contains(lower, "wireless") ||
		strings.Contains(lower, "беспровод"):
		return 0
	case strings.Contains(lower, "ethernet") || strings.HasPrefix(lower, "eth") || strings.HasPrefix(lower, "en"):
		return 1
	default:
		return 2
	}
}

// InterfaceInput allows deterministic unit testing of LAN interface selection without host NICs.
type InterfaceInput struct {
	Name         string
	Index        int
	Flags        net.Flags
	IPs          []net.IP
	NetInterface net.Interface
}

// SelectLANInterfacesFrom filters a supplied list of network interfaces to usable LAN IPv4 adapters,
// sorted by priority (Wi-Fi first, then Ethernet, then other private LAN adapters).
func SelectLANInterfacesFrom(inputs []InterfaceInput) []LANInterface {
	var out []LANInterface
	for _, in := range inputs {
		if in.Flags&net.FlagUp == 0 {
			continue
		}
		if in.Flags&net.FlagLoopback != 0 {
			continue
		}
		if in.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if IsVirtualOrVPNInterfaceName(in.Name) {
			continue
		}
		for _, ip := range in.IPs {
			if !IsUsableLANIPv4(ip) {
				continue
			}
			ip4 := ip.To4()
			ipCopy := make(net.IP, len(ip4))
			copy(ipCopy, ip4)
			out = append(out, LANInterface{
				Name:         in.Name,
				Index:        in.Index,
				IP:           ipCopy,
				NetInterface: in.NetInterface,
				Priority:     interfacePriority(in.Name),
			})
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// SelectLANInterfaces inspects host network interfaces and returns usable LAN IPv4 adapters.
func SelectLANInterfaces() ([]LANInterface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	inputs := make([]InterfaceInput, 0, len(ifaces))
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		ips := make([]net.IP, 0, len(addrs))
		for _, addr := range addrs {
			switch v := addr.(type) {
			case *net.IPNet:
				ips = append(ips, v.IP)
			case *net.IPAddr:
				ips = append(ips, v.IP)
			}
		}
		inputs = append(inputs, InterfaceInput{
			Name:         iface.Name,
			Index:        iface.Index,
			Flags:        iface.Flags,
			IPs:          ips,
			NetInterface: iface,
		})
	}
	return SelectLANInterfacesFrom(inputs), nil
}

// PickListenPort binds a TCP4 listener on bindIP:preferredPort, falling back to an ephemeral port if busy.
func PickListenPort(bindIP net.IP, preferredPort int) (net.Listener, int, error) {
	host := "127.0.0.1"
	if bindIP != nil {
		if ip4 := bindIP.To4(); ip4 != nil {
			host = ip4.String()
		}
	}
	if preferredPort > 0 {
		if ln, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", host, preferredPort)); err == nil {
			port := ln.Addr().(*net.TCPAddr).Port
			return ln, port, nil
		}
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf("%s:0", host))
	if err != nil {
		return nil, 0, fmt.Errorf("listen on %s: %w", host, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	return ln, port, nil
}
