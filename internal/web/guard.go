package web

import (
	"crypto/rand"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/web/views"
)

// sessSetupCode marks a browser that entered the setup code.
const sessSetupCode = "setup_code"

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

// proxyHeaders are set by reverse proxies. Behind one that is not in trusted_proxies, every
// client seems to come from the proxy's (private) address, so its address proves nothing.
var proxyHeaders = []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Host", "Cf-Connecting-Ip", "True-Client-Ip"}

// directLocal reports whether the client is on the local network and reached arrgo directly
// (or through a trusted proxy, which then gave its real address).
func (s *Server) directLocal(c *echo.Context) bool {
	if !localIP(c.RealIP()) {
		return false
	}
	if !s.trustsProxies {
		for _, h := range proxyHeaders {
			if c.Request().Header.Get(h) != "" {
				return false
			}
		}
	}
	return true
}

// localOnly guards the first-run setup, which chooses the access mode and creates the
// administrator: an instance exposed to the internet must not be claimable by whoever finds it
// first. A client on the local network reaching arrgo directly goes on; any other (outside, or
// behind an untrusted reverse proxy) must enter the setup code written in arrgo's log.
func (s *Server) localOnly(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if !s.hostAllowed(c.Request().Host) { // a rebinding page must not claim the setup
			return openHostError
		}
		if s.directLocal(c) || s.Sessions.GetBool(c.Request().Context(), sessSetupCode) {
			return next(c)
		}
		if c.Request().Method != http.MethodGet {
			return echo.NewHTTPError(http.StatusForbidden, "enter the setup code first")
		}
		return render(c, http.StatusForbidden, views.SetupCode(s.page(c, "Setup code"), ""))
	}
}

// setupCodeSubmit checks the setup code; a right one opens the setup for this browser.
func (s *Server) setupCodeSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if !s.hostAllowed(c.Request().Host) {
		return openHostError
	}
	if s.setupStep(ctx) == stepDone {
		return c.Redirect(http.StatusSeeOther, "/")
	}
	ip := c.RealIP()
	if blocked, wait := s.Limiter.Attempt(ip); blocked {
		return render(c, http.StatusTooManyRequests, views.SetupCode(s.page(c, "Setup code"),
			"Too many wrong codes: try again in "+wait.Round(time.Second).String()+"."))
	}
	norm := func(v string) string {
		return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(v)))
	}
	if subtle.ConstantTimeCompare([]byte(norm(c.FormValue("code"))), []byte(norm(s.setupCode))) != 1 {
		return render(c, http.StatusForbidden, views.SetupCode(s.page(c, "Setup code"), "That is not the code in the log."))
	}
	s.Limiter.Reset(ip)
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	s.Sessions.Put(ctx, sessSetupCode, true)
	return c.Redirect(http.StatusSeeOther, "/setup")
}

// newSetupCode is a random code of 12 letters and digits without look-alikes, in groups of 4.
func newSetupCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b[:4]) + "-" + string(b[4:8]) + "-" + string(b[8:])
}

// openOK reports whether a client may use arrgo without login: only from the local network,
// reached directly. Whoever reaches an open instance is its administrator.
func (s *Server) openOK(c *echo.Context) error {
	if !s.hostAllowed(c.Request().Host) {
		return openHostError
	}
	if !s.directLocal(c) {
		return openRemoteError
	}
	return nil
}

// openRemoteError answers clients outside the local network when there is no login.
var openRemoteError = echo.NewHTTPError(http.StatusForbidden,
	"arrgo has no login, so it only answers your local network: turn on the login in Settings › General › Users › Access (from your local network) to use it from elsewhere")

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
