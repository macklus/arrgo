package web

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v5"
)

// ipExtractor reads the client address from the connection, or from X-Forwarded-For only
// when the connection comes from one of the trusted proxies (CIDRs or single addresses).
// Trusting every private network would let any LAN client pick its own address and get
// around the login limiter.
func ipExtractor(trusted []string) echo.IPExtractor {
	var opts []echo.TrustOption
	for _, t := range trusted {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if !strings.Contains(t, "/") {
			if ip := net.ParseIP(t); ip != nil && ip.To4() != nil {
				t += "/32"
			} else {
				t += "/128"
			}
		}
		if _, n, err := net.ParseCIDR(t); err == nil {
			opts = append(opts, echo.TrustIPRange(n))
		}
	}
	if len(opts) == 0 {
		return echo.ExtractIPDirect()
	}
	return echo.ExtractIPFromXFFHeader(append(opts, echo.TrustLoopback(false), echo.TrustLinkLocal(false), echo.TrustPrivateNet(false))...)
}

// localIP reports whether ip is loopback, link-local or in a private network.
func localIP(ip string) bool {
	p := net.ParseIP(ip)
	return p != nil && (p.IsLoopback() || p.IsPrivate() || p.IsLinkLocalUnicast())
}

// hostAllowed reports whether a request's Host is a name arrgo is served under. Without a
// login (open access) this is what stops DNS rebinding: a web page on another domain that
// points its name at arrgo's address would otherwise drive arrgo from the visitor's browser.
// Accepted: IP addresses, localhost, single-label and local names (.local, .lan, .home.arpa,
// .internal), the host of base_url and the allowed_hosts list.
func (s *Server) hostAllowed(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]."))
	if host == "" || host == "localhost" || net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".lan", ".home.arpa", ".internal", ".localhost"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	for _, h := range s.allowedHosts {
		if host == h {
			return true
		}
	}
	return false
}

// allowedHostList builds the extra host names from base_url and allowed_hosts.
func allowedHostList(baseURL string, extra []string) []string {
	var out []string
	if u, err := url.Parse(baseURL); err == nil && u.Hostname() != "" {
		out = append(out, strings.ToLower(u.Hostname()))
	}
	for _, h := range extra {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// openHostError is the answer to a request under an unknown host name in open access mode.
var openHostError = echo.NewHTTPError(http.StatusForbidden,
	"arrgo has no login and this host name is not known: add it to allowed_hosts (or base_url) in config.yaml")

// localOnly lets through only clients on the local network (loopback, private, link-local):
// the first-run setup chooses the access mode and creates the administrator, so an instance
// exposed to the internet must not be claimable by whoever finds it first.
func (s *Server) localOnly(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if !localIP(c.RealIP()) {
			return echo.NewHTTPError(http.StatusForbidden, "finish the setup from your local network")
		}
		if !s.hostAllowed(c.Request().Host) { // a rebinding page must not claim the setup
			return openHostError
		}
		return next(c)
	}
}

// crossSite reports whether a request that changes something comes from another web site.
// Browsers send Sec-Fetch-Site (and Origin on cross-origin posts); scripts send neither and
// pass. It guards the API in open mode, where no token is needed.
func crossSite(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return false
	case "cross-site", "same-site":
		return true
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err != nil || !strings.EqualFold(u.Host, r.Host)
}
