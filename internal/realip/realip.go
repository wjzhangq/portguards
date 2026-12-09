// Package realip resolves the client address of HTTP requests, trusting
// X-Forwarded-For only from configured proxies.
package realip

import (
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/wjzhangq/portguards/internal/config"
)

type Resolver struct {
	trusted []netip.Prefix
}

func New(proxies []string) (*Resolver, error) {
	r := &Resolver{}
	for _, p := range proxies {
		pr, err := config.ParsePrefix(p)
		if err != nil {
			return nil, err
		}
		r.trusted = append(r.trusted, pr)
	}
	return r, nil
}

func (r *Resolver) isTrusted(a netip.Addr) bool {
	for _, p := range r.trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func peer(req *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		host = req.RemoteAddr
	}
	a, _ := netip.ParseAddr(host)
	return a.Unmap()
}

// ClientIP walks X-Forwarded-For from the right, skipping trusted proxies,
// and returns the first untrusted address.
func (r *Resolver) ClientIP(req *http.Request) string {
	addr := peer(req)
	if !r.isTrusted(addr) {
		return addr.String()
	}
	hops := strings.Split(strings.Join(req.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		addr = a.Unmap()
		if !r.isTrusted(addr) {
			break
		}
	}
	return addr.String()
}

// IsHTTPS reports whether the original request used HTTPS.
func (r *Resolver) IsHTTPS(req *http.Request) bool {
	if req.TLS != nil {
		return true
	}
	return r.isTrusted(peer(req)) && strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https")
}
