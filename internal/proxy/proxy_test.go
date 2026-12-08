package proxy

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/trace"
)

type staticDecider struct {
	mu     sync.Mutex
	seq    uint64
	occ    map[string]uint64
	faults []trace.AppliedFault
}

func newStaticDecider(faults ...trace.AppliedFault) *staticDecider {
	return &staticDecider{occ: map[string]uint64{}, faults: faults}
}

func (d *staticDecider) Decide(req chaos.Request) chaos.Decision {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	fp := req.Fingerprint()
	d.occ[fp]++
	applied := make([]trace.AppliedFault, 0, len(d.faults))
	for i, f := range d.faults {
		f.ID = trace.FaultID(fp, d.occ[fp], i, f)
		applied = append(applied, f)
	}
	return chaos.Decision{Seq: d.seq, Fingerprint: fp, Occurrence: d.occ[fp], Faults: applied}
}

func startTestProxy(t *testing.T, faults ...trace.AppliedFault) (*Server, *http.Client) {
	t.Helper()
	s, err := Start(newStaticDecider(faults...), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u, err := url.Parse(s.ProxyURL())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}, Timeout: 10 * time.Second}
	t.Cleanup(func() { client.CloseIdleConnections() })
	return s, client
}

func TestHTTPPassThrough(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "hello")
	}))
	defer up.Close()
	s, client := startTestProxy(t)
	resp, err := client.Get(up.URL + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "hello" {
		t.Fatalf("response = %d %q", resp.StatusCode, body)
	}
	events := s.Events()
	if len(events) != 1 || len(events[0].Faults) != 0 {
		t.Fatalf("events = %+v", events)
	}
	if events[0].Fingerprint != "GET 127.0.0.1/ping" && !strings.HasPrefix(events[0].Fingerprint, "GET ") {
		t.Fatalf("fingerprint = %q", events[0].Fingerprint)
	}
}

func TestHTTPErrorInjection(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	}))
	defer up.Close()
	s, client := startTestProxy(t, trace.AppliedFault{Type: "http_error", Status: 503})
	resp, err := client.Get(up.URL + "/v1/users")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "injected by darkguardian") {
		t.Fatalf("body = %q", body)
	}
	if got := s.Events()[0].Faults[0].Status; got != 503 {
		t.Fatalf("recorded status = %d", got)
	}
}

func TestLatencyInjection(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer up.Close()
	_, client := startTestProxy(t, trace.AppliedFault{Type: "latency", DelayMS: 180})
	start := time.Now()
	resp, err := client.Get(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("elapsed = %v, expected at least 150ms", elapsed)
	}
}

func TestConnectionResetInjection(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	}))
	defer up.Close()
	_, client := startTestProxy(t, trace.AppliedFault{Type: "connection_reset"})
	resp, err := client.Get(up.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected a transport error after connection reset")
	}
}

func TestCorruptBodyInjection(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat("A", 256))
	}))
	defer up.Close()
	_, client := startTestProxy(t, trace.AppliedFault{Type: "corrupt_body", CorruptRatio: 0.5, CorruptSeed: 42})
	resp, err := client.Get(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if len(body) != 256 {
		t.Fatalf("body length = %d, want 256", len(body))
	}
	changed := 0
	for _, b := range body {
		if b != 'A' {
			changed++
		}
	}
	if changed == 0 || changed > 128 {
		t.Fatalf("changed bytes = %d, want between 1 and 128", changed)
	}
}

func TestConnectPlainHTTPTunnel(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream should not be called")
	}))
	defer up.Close()
	u, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}

	s, err := Start(newStaticDecider(trace.AppliedFault{Type: "http_error", Status: 503}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	conn, err := net.DialTimeout("tcp", s.Addr(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", u.Host, u.Host); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "200") {
		t.Fatalf("CONNECT status = %q", status)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == "\r\n" {
			break
		}
	}

	if _, err := fmt.Fprintf(conn, "GET /tunneled HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", u.Host); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("GET", up.URL+"/tunneled", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "injected by darkguardian") {
		t.Fatalf("body = %q", body)
	}
}

func TestHTTPSMITMInjection(t *testing.T) {
	s, err := Start(newStaticDecider(trace.AppliedFault{Type: "http_error", Status: 503}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(s.CAPEM()) {
		t.Fatal("could not parse generated CA")
	}
	u, err := url.Parse(s.ProxyURL())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{
		Proxy:           http.ProxyURL(u),
		TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
	}, Timeout: 10 * time.Second}
	defer client.CloseIdleConnections()

	resp, err := client.Get("https://example.invalid/v1/users")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	events := s.Events()
	if len(events) != 1 || !strings.HasPrefix(events[0].URL, "https://example.invalid/v1/users") {
		t.Fatalf("events = %+v", events)
	}
}

func TestEventsSortedByStableKey(t *testing.T) {
	s := &Server{}
	req := func(fp string) chaos.Request { return chaos.Request{Method: "GET", Host: "example.com", Path: fp} }
	s.record(chaos.Decision{Seq: 9, Fingerprint: "GET z.example.com/"}, req("GET z.example.com/"))
	s.record(chaos.Decision{Seq: 5, Fingerprint: "GET a.example.com/", Occurrence: 2}, req("GET a.example.com/"))
	s.record(chaos.Decision{Seq: 1, Fingerprint: "GET a.example.com/", Occurrence: 1}, req("GET a.example.com/"))
	events := s.Events()
	want := []string{"GET a.example.com/#1", "GET a.example.com/#2", "GET z.example.com/#1"}
	for i, ev := range events {
		key := trace.EventKeyOf(ev).String()
		if key != want[i] {
			t.Fatalf("event %d key = %q, want %q", i, key, want[i])
		}
	}
}

func TestCALeafCaching(t *testing.T) {
	ca, err := newLocalCA()
	if err != nil {
		t.Fatal(err)
	}
	a, err := ca.Certificate("api.example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ca.Certificate("API.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("leaf certificate should be cached per normalized host")
	}
	if !strings.Contains(string(ca.PEM()), "BEGIN CERTIFICATE") {
		t.Fatal("CA PEM is missing")
	}
}
func TestFormatLogLine(t *testing.T) {
	got := formatLogLine(1, "GET 127.0.0.1/api/users", 1, []trace.AppliedFault{{Type: "http_error", Status: 503}})
	want := "[DG] #0001 GET 127.0.0.1/api/users (occ 1) -> INJECT status=503"
	if got != want {
		t.Fatalf("formatLogLine = %q, want %q", got, want)
	}
	if !strings.Contains(got, "(occ 1)") || strings.Count(got, "GET 127.0.0.1/api/users") != 1 {
		t.Fatalf("log should contain one fingerprint and occ: %q", got)
	}
}
func TestRecordLogUsesTraceOccurrence(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	}))
	defer up.Close()
	var logs []string
	s, err := Start(newStaticDecider(), func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	u, err := url.Parse(s.ProxyURL())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}, Timeout: 10 * time.Second}
	defer client.CloseIdleConnections()
	for i := 0; i < 2; i++ {
		resp, err := client.Get(up.URL + "/api/users")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	events := s.Events()
	if len(events) != 2 {
		t.Fatalf("events=%d", len(events))
	}
	if events[0].Occurrence != 1 || events[1].Occurrence != 2 {
		t.Fatalf("occurrences=%d,%d", events[0].Occurrence, events[1].Occurrence)
	}
	if len(logs) != 2 {
		t.Fatalf("logs=%v", logs)
	}
	if !strings.Contains(logs[0], "(occ 1)") || !strings.Contains(logs[1], "(occ 2)") {
		t.Fatalf("logs=%v", logs)
	}
}
