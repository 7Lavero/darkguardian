package proxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/trace"
)

type LogFunc func(format string, args ...any)

type Server struct {
	decider   chaos.Decider
	log       LogFunc
	ca        *localCA
	transport *http.Transport
	srv       *http.Server
	ln        net.Listener
	mu        sync.Mutex
	events    []trace.Event
	conns     map[net.Conn]struct{}
}

func Start(decider chaos.Decider, log LogFunc) (*Server, error) {
	ca, err := newLocalCA()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for proxy: %w", err)
	}
	s := &Server{
		decider: decider,
		log:     log,
		ca:      ca,
		ln:      ln,
		conns:   map[net.Conn]struct{}{},
		transport: &http.Transport{
			Proxy:                 nil,
			ForceAttemptHTTP2:     true,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			MaxIdleConns:          64,
			IdleConnTimeout:       30 * time.Second,
		},
	}
	s.srv = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		if err := s.srv.Serve(ln); err != nil && err != http.ErrServerClosed && s.log != nil {
			s.log("[DG] proxy error: %v", err)
		}
	}()
	return s, nil
}

func (s *Server) Addr() string     { return s.ln.Addr().String() }
func (s *Server) ProxyURL() string { return "http://" + s.Addr() }

func (s *Server) CAPEM() []byte { return s.ca.PEM() }

func (s *Server) Events() []trace.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]trace.Event(nil), s.events...)
	trace.SortEvents(out)
	return out
}

func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := s.srv.Shutdown(ctx)
	s.mu.Lock()
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
	return err
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		s.handleConnect(w, r)
		return
	}
	scheme := r.URL.Scheme
	if scheme == "" {
		scheme = "http"
	}
	s.handleRequest(w, r, scheme)
}

func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request, scheme string) {
	host := r.URL.Host
	if host == "" {
		host = r.Host
	}
	if host == "" {
		http.Error(w, "missing host", http.StatusBadRequest)
		return
	}
	path := r.URL.Path
	if path == "" {
		path = "/"
	}
	target := &url.URL{
		Scheme:   scheme,
		Host:     host,
		Path:     r.URL.Path,
		RawPath:  r.URL.RawPath,
		RawQuery: r.URL.RawQuery,
		Fragment: r.URL.Fragment,
		User:     r.URL.User,
	}
	info := chaos.Request{Method: r.Method, Host: host, Path: path, URL: target.String()}
	decision := s.decider.Decide(info)
	plan := planFaults(decision.Faults)
	s.record(decision, info)

	if plan.delay > 0 {
		select {
		case <-time.After(plan.delay):
		case <-r.Context().Done():
			return
		}
	}
	if plan.reset {
		if !resetConnection(w) {
			w.WriteHeader(http.StatusBadGateway)
		}
		return
	}
	if plan.status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(plan.status)
		_, _ = io.WriteString(w, `{"error":"injected by darkguardian"}`)
		return
	}
	s.forward(w, r, target, host, plan.corrupt)
}

func (s *Server) record(decision chaos.Decision, req chaos.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fp := decision.Fingerprint
	if fp == "" {
		fp = req.Fingerprint()
	}
	occurrence := decision.Occurrence
	if occurrence == 0 {
		occurrence = 1
	}
	s.events = append(s.events, trace.Event{
		Seq:         decision.Seq,
		Method:      req.Method,
		URL:         req.URL,
		Fingerprint: fp,
		Occurrence:  occurrence,
		Faults:      append([]trace.AppliedFault(nil), decision.Faults...),
	})
	if s.log != nil {
		s.log("%s", formatLogLine(decision.Seq, fp, occurrence, decision.Faults))
	}
}

func formatLogLine(seq uint64, fingerprint string, occurrence uint64, faults []trace.AppliedFault) string {
	if occurrence == 0 {
		occurrence = 1
	}
	return fmt.Sprintf("[DG] #%04d %s (occ %d) -> %s", seq, fingerprint, occurrence, describeFaults(faults))
}

func (s *Server) forward(w http.ResponseWriter, r *http.Request, target *url.URL, host string, corrupt *trace.AppliedFault) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), r.Body)
	if err != nil {
		http.Error(w, "build upstream request: "+err.Error(), http.StatusBadGateway)
		return
	}
	copyHeaders(req.Header, r.Header)
	req.Host = host
	resp, err := s.transport.RoundTrip(req)
	if err != nil {
		http.Error(w, "upstream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	copyHeaders(w.Header(), resp.Header)
	if corrupt != nil {
		if err := corruptBody(w, resp, corrupt); err != nil && s.log != nil {
			s.log("[DG] corrupt body error: %v", err)
		}
		return
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(host, "443")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "CONNECT requires hijacking", http.StatusInternalServerError)
		return
	}
	conn, bufrw, err := hj.Hijack()
	if err != nil {
		return
	}
	s.mu.Lock()
	s.conns[conn] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
		_ = conn.Close()
	}()

	if _, err := bufrw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	if err := bufrw.Flush(); err != nil {
		return
	}

	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	first, err := bufrw.Reader.Peek(1)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		return
	}
	buffered := &bufferedConn{Conn: conn, reader: bufrw.Reader}
	if first[0] != 0x16 {
		s.serveTunnel(buffered, "http")
		return
	}
	tlsConn := tls.Server(buffered, &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			name := hi.ServerName
			if name == "" {
				name = host
			}
			return s.ca.Certificate(name)
		},
	})
	if err := tlsConn.Handshake(); err != nil {
		return
	}
	s.serveTunnel(tlsConn, "https")
}

func (s *Server) serveTunnel(conn net.Conn, scheme string) {
	ln := newSingleConnListener(conn)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.handleRequest(w, r, scheme)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateClosed || state == http.StateHijacked {
				ln.Close()
			}
		},
	}
	_ = srv.Serve(ln)
	_ = srv.Close()
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

type singleConnListener struct {
	ch   chan net.Conn
	addr net.Addr
	once sync.Once
}

func newSingleConnListener(c net.Conn) *singleConnListener {
	l := &singleConnListener{ch: make(chan net.Conn, 1), addr: c.LocalAddr()}
	l.ch <- c
	return l
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	c, ok := <-l.ch
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

func (l *singleConnListener) Close() error {
	l.once.Do(func() { close(l.ch) })
	return nil
}

func (l *singleConnListener) Addr() net.Addr { return l.addr }
