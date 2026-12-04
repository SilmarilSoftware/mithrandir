package auth

import (
	"crypto/sha256"
	"net"
	"net/url"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/config"
)

// ClaimableHost reports whether the first admin may set up the instance
// from a page at host, a request's Host with or without its port: an IP
// address, or a name that only resolves inside a home network (loopback, a
// single-label name, or a name ending in .local, .lan, .home.arpa or
// .internal). A DNS-rebinding page always has a public name, so it cannot
// claim the instance while nobody has (ADR 0028).
func ClaimableHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return true
	}
	return config.PlainHTTPHost(host)
}

// ClaimableOrigin is ClaimableHost for an origin such as
// "http://192.168.1.10:8484".
func ClaimableOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return ClaimableHost(u.Host)
}

// HashCapability returns the SHA-256 hash under which an invitation link's
// capability is stored.
func HashCapability(capability string) []byte {
	h := sha256.Sum256([]byte(capability))
	return h[:]
}
