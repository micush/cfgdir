package files

import (
	"net"
	"net/netip"
	"testing"
)

func TestFetchBlocksThisHost(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		ip, _ := netip.AddrFromSlice(a.(*net.IPNet).IP)
		if !FdFetchBlocked(ip) {
			t.Errorf("%v is this host's and may be fetched from", ip)
		}
	}
	for _, s := range []string{"127.0.0.1", "::1", "169.254.169.254", "fd00:ec2::254", "::ffff:127.0.0.1"} {
		if !FdFetchBlocked(netip.MustParseAddr(s)) {
			t.Errorf("%s may be fetched from", s)
		}
	}
	for _, s := range []string{"198.51.100.7", "2001:db8::7"} { // documentation addresses: nobody's here
		if FdFetchBlocked(netip.MustParseAddr(s)) {
			t.Errorf("%s may not be fetched from", s)
		}
	}
}
