package syncer

import (
	"net"
	"slices"
	"strings"

	"github.com/hashicorp/mdns"
)

// Finding the desktop on the network (docs/android/DESIGN.md, section
// 6.2): the desktop announces itself over mDNS while it serves, named by
// its device id; the phone (Android's NsdManager) finds the paired one's
// address there, so a new address from the router doesn't mean pairing
// again. The addresses already known still work without it, and the
// certificate is pinned whoever answers.

// ServiceType is No-Game's mDNS service.
const ServiceType = "_nogame._tcp"

// Announcer announces the desktop over mDNS until closed.
type Announcer struct{ srv *mdns.Server }

// Announce announces this desktop (its device id and name) serving on
// port, on the addresses of its local networks.
func Announce(deviceID, name string, port int) (*Announcer, error) {
	var ips []net.IP
	for _, hp := range LocalAddrs(port) {
		host, _, _ := net.SplitHostPort(hp)
		if ip := net.ParseIP(host); ip != nil {
			ips = append(ips, ip)
		}
	}
	return announce(deviceID, name, port, ips)
}

func announce(deviceID, name string, port int, ips []net.IP) (*Announcer, error) {
	svc, err := mdns.NewMDNSService(deviceID, ServiceType, "", hostLabel(deviceID), port, ips, []string{"id=" + deviceID, "name=" + name})
	if err != nil {
		return nil, err
	}
	srv, err := mdns.NewServer(&mdns.Config{Zone: svc})
	if err != nil {
		return nil, err
	}
	return &Announcer{srv: srv}, nil
}

// hostLabel is the host name announced: one of its own, so it needn't
// resolve (Windows' computer name may not).
func hostLabel(deviceID string) string {
	return "nogame-" + deviceID[:min(12, len(deviceID))] + ".local."
}

// Close stops announcing.
func (a *Announcer) Close() error {
	if a == nil || a.srv == nil {
		return nil
	}
	return a.srv.Shutdown()
}

// Found records where a desktop answered on the network (mDNS): if it is
// the paired one, addr goes first in its addresses, to be tried first.
// It reports whether it was the paired desktop.
func (c *Client) Found(deviceID, addr string) (bool, error) {
	p, err := c.peer()
	if err != nil || p.ID != deviceID {
		return false, nil
	}
	addrs := append([]string{addr}, slices.DeleteFunc(slices.Clone(p.addrs), func(a string) bool { return a == addr })...)
	_, err = c.st.DB().Exec(`UPDATE devices SET addrs = ? WHERE id = ?`, strings.Join(addrs, ","), p.ID)
	return true, err
}
