package host

import (
	"fmt"
	"net"
	"net/netip"

	"golang.org/x/sys/windows"
)

type Address struct {
	Name     string `json:"name"`
	IP       string `json:"ip"`
	Wireless bool   `json:"wireless"`
}

// LocalIPs includes virtual and loopback interfaces for Host validation.
func LocalIPs() ([]netip.Addr, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("read local addresses: %w", err)
	}
	ips := make([]netip.Addr, 0, len(addrs))
	for _, addr := range addrs {
		if network, ok := addr.(*net.IPNet); ok {
			ip, _ := netip.AddrFromSlice(network.IP)
			ips = append(ips, ip.Unmap())
		}
	}
	return ips, nil
}

// Addresses returns LAN addresses for display, preferring IPv4 for the first QR code.
func Addresses() ([]Address, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network adapters: %w", err)
	}
	ipv4, ipv6 := []Address{}, []Address{}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		row := windows.MibIfRow2{InterfaceIndex: uint32(iface.Index)}
		if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &row); err != nil {
			return nil, fmt.Errorf("read network adapter %q: %w", iface.Name, err)
		}
		if !physicalLAN(&row) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			return nil, fmt.Errorf("read addresses for %q: %w", iface.Name, err)
		}
		for _, addr := range addrs {
			network, ok := addr.(*net.IPNet)
			if !ok || !network.IP.IsGlobalUnicast() {
				continue
			}
			address := Address{
				Name:     iface.Name,
				IP:       network.IP.String(),
				Wireless: row.Type == windows.IF_TYPE_IEEE80211,
			}
			if network.IP.To4() != nil {
				ipv4 = append(ipv4, address)
			} else {
				ipv6 = append(ipv6, address)
			}
		}
	}
	return append(ipv4, ipv6...), nil
}

func physicalLAN(row *windows.MibIfRow2) bool {
	// MIB_IF_ROW2's HardwareInterface bit distinguishes a physical NIC even
	// when a virtual adapter reports itself as Ethernet or has a localized name.
	const hardwareInterface = 1
	return row.InterfaceAndOperStatusFlags&hardwareInterface != 0 &&
		(row.Type == windows.IF_TYPE_ETHERNET_CSMACD || row.Type == windows.IF_TYPE_IEEE80211)
}
