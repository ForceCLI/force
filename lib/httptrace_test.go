package lib

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPTraceWritesStatusAndRedactsCredentials(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "sid=secret-cookie")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`[{"errorCode":"MISSING_RECORD","message":"m"}]`))
	}))
	defer server.Close()

	var trace bytes.Buffer
	SetHTTPTrace(&trace)
	defer SetHTTPTrace(nil)

	req, err := httpRequestWithHeaders(http.MethodPost, server.URL+"/services/data/v68.0/quickActions/NewContact", map[string]string{
		"Authorization":  "Bearer secret-token",
		"X-SFDC-Session": "secret-session",
		"DPoP":           "secret-proof",
		"Content-Type":   "application/json",
	}, strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := doRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	out := trace.String()
	for _, want := range []string{
		"> POST " + server.URL + "/services/data/v68.0/quickActions/NewContact\n",
		"> Authorization: [redacted]\n",
		"> Content-Type: application/json\n",
		"> Dpop: [redacted]\n",
		"> X-Sfdc-Session: [redacted]\n",
		"< HTTP/1.1 400 Bad Request\n",
		"< Content-Type: application/json\n",
		"< Set-Cookie: [redacted]\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("trace lacks %q:\n%s", want, out)
		}
	}
	for _, secret := range []string{"secret-token", "secret-session", "secret-proof", "secret-cookie"} {
		if strings.Contains(out, secret) {
			t.Errorf("trace contains %q:\n%s", secret, out)
		}
	}
}

func TestHTTPTraceIsOffByDefault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	client := &http.Client{}
	traceClient(client)
	if client.Transport != nil {
		t.Fatalf("transport = %T, want nil", client.Transport)
	}
}
