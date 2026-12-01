package proxy

import (
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/7Lavero/darkguardian/internal/trace"
)

const maxCorruptBytes = 8 << 20

type faultPlan struct {
	delay   time.Duration
	status  int
	reset   bool
	corrupt *trace.AppliedFault
}

func planFaults(faults []trace.AppliedFault) faultPlan {
	p := faultPlan{}
	for _, f := range faults {
		switch f.Type {
		case "latency":
			p.delay += time.Duration(f.DelayMS) * time.Millisecond
		case "http_error":
			if p.status == 0 {
				p.status = f.Status
			}
		case "connection_reset":
			p.reset = true
		case "corrupt_body":
			if p.corrupt == nil {
				copied := f
				p.corrupt = &copied
			}
		}
	}
	return p
}

func describeFaults(faults []trace.AppliedFault) string {
	if len(faults) == 0 {
		return "PASS"
	}
	parts := make([]string, 0, len(faults))
	for _, f := range faults {
		switch f.Type {
		case "latency":
			parts = append(parts, fmt.Sprintf("latency=%dms", f.DelayMS))
		case "http_error":
			parts = append(parts, fmt.Sprintf("status=%d", f.Status))
		case "connection_reset":
			parts = append(parts, "reset")
		case "corrupt_body":
			parts = append(parts, fmt.Sprintf("corrupt=%g", f.CorruptRatio))
		default:
			parts = append(parts, f.Type)
		}
	}
	return "INJECT " + strings.Join(parts, " + ")
}

var hopByHop = map[string]bool{
	"connection":          true,
	"proxy-connection":    true,
	"keep-alive":          true,
	"proxy-authenticate":  true,
	"proxy-authorization": true,
	"te":                  true,
	"trailer":             true,
	"transfer-encoding":   true,
	"upgrade":             true,
}

func copyHeaders(dst, src http.Header) {
	drop := map[string]bool{}
	for _, name := range strings.Split(src.Get("Connection"), ",") {
		drop[strings.ToLower(strings.TrimSpace(name))] = true
	}
	for name, values := range src {
		lower := strings.ToLower(name)
		if hopByHop[lower] || drop[lower] {
			continue
		}
		for _, value := range values {
			dst.Add(name, value)
		}
	}
}

func corruptBody(w http.ResponseWriter, resp *http.Response, f *trace.AppliedFault) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCorruptBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxCorruptBytes {
		w.Header().Del("Content-Encoding")
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(data[:maxCorruptBytes])
		_, _ = io.Copy(w, resp.Body)
		return nil
	}
	if f.Truncate {
		keep := int(float64(len(data)) * (1 - f.CorruptRatio))
		if keep < 0 {
			keep = 0
		}
		data = data[:keep]
	} else if len(data) > 0 {
		rng := rand.New(rand.NewSource(f.CorruptSeed))
		count := int(float64(len(data)) * f.CorruptRatio)
		for i := 0; i < count; i++ {
			idx := rng.Intn(len(data))
			data[idx] ^= byte(1 + rng.Intn(255))
		}
	}
	w.Header().Del("Content-Encoding")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(resp.StatusCode)
	_, err = w.Write(data)
	return err
}

func resetConnection(w http.ResponseWriter) bool {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return false
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
