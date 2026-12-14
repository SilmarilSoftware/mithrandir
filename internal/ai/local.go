package ai

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// localSuffixes end host names that only resolve inside a home network.
var localSuffixes = []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".localdomain"}

// RunsLocally reports whether p's models run on the instance's own network,
// so what it is sent stays there: the builtin provider, and any host at a
// loopback or private address, at localhost, at a name with no dots (such
// as a Docker service or a LAN machine) or at a name only a home network
// resolves. A cloud provider's default endpoint, and any other public name,
// is not. It goes by the address alone and looks nothing up, so people see
// the same answer an admin does.
func RunsLocally(p store.AIProvider) bool {
	if p.Type == TypeBuiltin {
		return true
	}
	u, err := url.Parse(defaultBaseURL(p))
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") {
		return true
	}
	for _, s := range localSuffixes {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}
