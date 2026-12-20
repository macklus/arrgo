package fetch

import (
	"fmt"
	"net/http"

	fhttp "github.com/bogdanfinn/fhttp"
	tlsclient "github.com/bogdanfinn/tls-client"
	"github.com/bogdanfinn/tls-client/profiles"
)

// Browser is the tier 1 client: TLS and HTTP/2 fingerprints of Chrome, so sites that block
// Go's default fingerprint answer as they would to a browser.
type Browser struct {
	c tlsclient.HttpClient
}

// NewBrowser builds the browser-fingerprint client.
func NewBrowser(timeoutSeconds int) (*Browser, error) {
	c, err := tlsclient.NewHttpClient(tlsclient.NewNoopLogger(),
		tlsclient.WithClientProfile(profiles.DefaultClientProfile),
		tlsclient.WithTimeoutSeconds(timeoutSeconds),
		tlsclient.WithCookieJar(nil),
		tlsclient.WithCustomRedirectFunc(func(req *fhttp.Request, via []*fhttp.Request) error {
			if req.URL.Scheme == "magnet" || len(via) >= 10 {
				return fhttp.ErrUseLastResponse
			}
			return nil
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("browser client: %w", err)
	}
	return &Browser{c: c}, nil
}

// Do converts the request to fhttp, sends it and converts the response back.
func (b *Browser) Do(req *http.Request) (*http.Response, error) {
	fr, err := fhttp.NewRequestWithContext(req.Context(), req.Method, req.URL.String(), req.Body)
	if err != nil {
		return nil, err
	}
	fr.Header = fhttp.Header{}
	for k, v := range req.Header {
		fr.Header[k] = append([]string(nil), v...)
	}
	resp, err := b.c.Do(fr)
	if err != nil {
		return nil, err
	}
	out := &http.Response{Status: resp.Status, StatusCode: resp.StatusCode, Proto: resp.Proto, Header: http.Header{},
		Body: resp.Body, ContentLength: resp.ContentLength, Request: req}
	for k, v := range resp.Header {
		out.Header[k] = v
	}
	return out, nil
}
