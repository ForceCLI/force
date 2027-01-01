package lib

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
)

var (
	httpTraceMu     sync.Mutex
	httpTraceWriter io.Writer
)

// SetHTTPTrace makes every HTTP request force sends write its request line,
// its request headers, its response status line and its response headers to
// w. The values of headers that carry credentials are replaced with
// "[redacted]". A nil w turns the trace off.
func SetHTTPTrace(w io.Writer) {
	httpTraceMu.Lock()
	defer httpTraceMu.Unlock()
	httpTraceWriter = w
}

func currentHTTPTrace() io.Writer {
	httpTraceMu.Lock()
	defer httpTraceMu.Unlock()
	return httpTraceWriter
}

// redactedHeaders are the headers whose values carry a session, an access
// token or a DPoP proof.
var redactedHeaders = map[string]bool{
	"Authorization":  true,
	"Cookie":         true,
	"Dpop":           true,
	"Set-Cookie":     true,
	"X-Sfdc-Session": true,
}

type traceTransport struct {
	next http.RoundTripper
	w    io.Writer
}

// traceClient wraps the client's transport in a traceTransport when a trace
// writer is set. Each redirect and each retry is a separate round trip, so
// each one is written.
func traceClient(c *http.Client) {
	w := currentHTTPTrace()
	if w == nil {
		return
	}
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	c.Transport = &traceTransport{next: next, w: w}
}

func (t *traceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	httpTraceMu.Lock()
	fmt.Fprintf(t.w, "> %s %s\n", req.Method, req.URL.String())
	writeTraceHeaders(t.w, ">", req.Header)
	httpTraceMu.Unlock()
	res, err := t.next.RoundTrip(req)
	httpTraceMu.Lock()
	defer httpTraceMu.Unlock()
	if err != nil {
		fmt.Fprintf(t.w, "< error: %s\n", err)
		return res, err
	}
	fmt.Fprintf(t.w, "< %s %s\n", res.Proto, res.Status)
	writeTraceHeaders(t.w, "<", res.Header)
	return res, nil
}

func writeTraceHeaders(w io.Writer, prefix string, header http.Header) {
	names := make([]string, 0, len(header))
	for name := range header {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, value := range header[name] {
			if redactedHeaders[http.CanonicalHeaderKey(name)] {
				value = "[redacted]"
			}
			fmt.Fprintf(w, "%s %s: %s\n", prefix, name, value)
		}
	}
}
