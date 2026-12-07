// arrgo-wait answers on arrgo's port while the dev container compiles arrgo, so the browser
// shows progress instead of a refused connection. Standard library only: it is built into
// the dev image. Usage: arrgo-wait <log file> <listen address>.
package main

import (
	"bytes"
	"fmt"
	"html"
	"net/http"
	"os"
	"strings"
)

func main() {
	logPath, addr := os.Args[1], os.Args[2]
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := os.ReadFile(logPath)
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(lines) > 25 {
			lines = lines[len(lines)-25:]
		}
		var page bytes.Buffer
		fmt.Fprint(&page, `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta http-equiv="refresh" content="3">`+
			`<meta name="viewport" content="width=device-width, initial-scale=1"><title>arrgo is starting</title>`+
			`<style>body{font:15px system-ui,sans-serif;margin:40px auto;max-width:900px;padding:0 16px;color:#16191d;background:#f4f5f7}`+
			`pre{background:#1a1e24;color:#e7e9ec;padding:12px;border-radius:8px;overflow:auto;font-size:12px}`+
			`@media (prefers-color-scheme:dark){body{background:#121519;color:#e7e9ec}}</style></head><body>`+
			`<h1>arrgo is starting</h1><p>The dev container is compiling arrgo. The first start after <code>make clean</code> takes a few minutes; this page reloads by itself.</p><pre>`)
		page.WriteString(html.EscapeString(strings.Join(lines, "\n")))
		page.WriteString(`</pre></body></html>`)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write(page.Bytes())
	})
	if err := http.ListenAndServe(addr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "arrgo-wait:", err)
		os.Exit(1)
	}
}
