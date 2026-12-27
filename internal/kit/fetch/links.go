package fetch

import (
	"net"
	"net/url"
	"strings"
)

// LinkOK reports whether arrgo may follow a download link found in what a source returned
// (a feed's enclosure, a site's download button). A source on the internet must not make
// arrgo fetch addresses of the local network (a router's admin page, another service): its
// links to local addresses are refused, unless they point at the source's own host. A source
// that is itself on the local network (your Jackett or Prowlarr) is trusted. Only http(s)
// and magnet links are followed. Names resolved to local addresses later are not caught here.
func LinkOK(link, source string) bool {
	for _, p := range []string{"torrent+", "nzb+", "ytdl+"} {
		link = strings.TrimPrefix(link, p)
	}
	if strings.HasPrefix(link, "magnet:") {
		return true
	}
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	src := ""
	if s, err := url.Parse(source); err == nil {
		src = strings.ToLower(s.Hostname())
	}
	if host == src || (src != "" && LocalHost(src)) {
		return true
	}
	return !LocalHost(host)
}

// LocalHost reports whether a host name or address belongs to the local network: loopback,
// private, link-local or unspecified addresses, carrier-grade NAT, localhost and names
// without a dot or under a local suffix.
func LocalHost(h string) bool {
	h = strings.ToLower(strings.Trim(h, "[]."))
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.IsUnspecified() || cgnat.Contains(ip)
	}
	if h == "" || h == "localhost" || !strings.Contains(h, ".") {
		return true
	}
	for _, s := range []string{".local", ".lan", ".home.arpa", ".internal", ".localhost", ".localdomain"} {
		if strings.HasSuffix(h, s) {
			return true
		}
	}
	return false
}

var cgnat = func() *net.IPNet { _, n, _ := net.ParseCIDR("100.64.0.0/10"); return n }()
