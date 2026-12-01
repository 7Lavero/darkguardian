package chaos

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/7Lavero/darkguardian/internal/config"
	"github.com/7Lavero/darkguardian/internal/trace"
)

func allFaultsConfig() *config.Config {
	return &config.Config{Version: 1, Rules: []config.Rule{{
		Name: "all", MatchHost: "*", MatchPath: "*",
		Faults: []config.Fault{
			{Type: "latency", Probability: 1, MinMS: 100, MaxMS: 200},
			{Type: "http_error", Probability: 1, StatusCodes: []int{503, 429}},
			{Type: "connection_reset", Probability: 1},
			{Type: "corrupt_body", Probability: 1, CorruptRatio: 0.1},
		},
	}}}
}

func withID(fp string, occurrence uint64, index int, f trace.AppliedFault) trace.AppliedFault {
	f.ID = trace.FaultID(fp, occurrence, index, f)
	return f
}

func makeEvent(seq uint64, fp string, occurrence uint64, faults ...trace.AppliedFault) trace.Event {
	built := make([]trace.AppliedFault, 0, len(faults))
	for i, f := range faults {
		built = append(built, withID(fp, occurrence, i, f))
	}
	return trace.Event{
		Seq:         seq,
		Method:      "GET",
		URL:         "http://" + strings.TrimPrefix(fp, "GET "),
		Fingerprint: fp,
		Occurrence:  occurrence,
		Faults:      built,
	}
}

func TestRandomDeciderDeterministic(t *testing.T) {
	cfg := allFaultsConfig()
	req := Request{Method: "GET", Host: "api.example.com:443", Path: "/v1/users", URL: "https://api.example.com/v1/users"}
	run := func(seed int64) []trace.AppliedFault {
		d, err := NewRandom(cfg, seed)
		if err != nil {
			t.Fatal(err)
		}
		var all []trace.AppliedFault
		for i := 0; i < 50; i++ {
			all = append(all, d.Decide(req).Faults...)
		}
		return all
	}
	a, b := run(42), run(42)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed produced different decisions")
	}
	if reflect.DeepEqual(a, run(43)) {
		t.Fatal("different seeds produced identical decisions")
	}
}

func TestRandomDeciderStableUnderConcurrency(t *testing.T) {
	cfg := allFaultsConfig()
	requests := []Request{
		{Method: "GET", Host: "api.example.com:443", Path: "/v1/users"},
		{Method: "POST", Host: "api.example.com:443", Path: "/v1/orders"},
	}
	run := func() []string {
		d, err := NewRandom(cfg, 99)
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var wg sync.WaitGroup
		ids := []string{}
		for i := 0; i < 40; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				decision := d.Decide(requests[i%len(requests)])
				mu.Lock()
				defer mu.Unlock()
				for _, f := range decision.Faults {
					ids = append(ids, f.ID)
				}
			}(i)
		}
		wg.Wait()
		sort.Strings(ids)
		return ids
	}
	first, second := run(), run()
	if !reflect.DeepEqual(first, second) {
		t.Fatal("concurrent decisions are not stable across runs")
	}
	if len(first) == 0 {
		t.Fatal("expected injected faults")
	}
	seen := map[string]bool{}
	for _, id := range first {
		if seen[id] {
			t.Fatalf("duplicate fault id %s", id)
		}
		seen[id] = true
	}
}

func TestFaultParameters(t *testing.T) {
	d, err := NewRandom(allFaultsConfig(), 7)
	if err != nil {
		t.Fatal(err)
	}
	dec := d.Decide(Request{Method: "GET", Host: "example.com", Path: "/", URL: "http://example.com/"})
	if len(dec.Faults) != 4 {
		t.Fatalf("faults = %d, want 4", len(dec.Faults))
	}
	if dec.Fingerprint != "GET example.com/" || dec.Occurrence != 1 || dec.Seq != 1 {
		t.Fatalf("identity = %q#%d seq=%d", dec.Fingerprint, dec.Occurrence, dec.Seq)
	}
	for _, f := range dec.Faults {
		switch f.Type {
		case "latency":
			if f.DelayMS < 100 || f.DelayMS > 200 {
				t.Errorf("delay = %d, out of range", f.DelayMS)
			}
		case "http_error":
			if f.Status != 503 && f.Status != 429 {
				t.Errorf("status = %d, unexpected", f.Status)
			}
		case "corrupt_body":
			if f.CorruptSeed == 0 || f.CorruptRatio != 0.1 {
				t.Errorf("corrupt params = %+v", f)
			}
		}
		if f.ID == "" {
			t.Errorf("fault %s has no stable id", f.Type)
		}
	}
}

func TestProbabilityZeroNeverInjects(t *testing.T) {
	cfg := allFaultsConfig()
	for i := range cfg.Rules[0].Faults {
		cfg.Rules[0].Faults[i].Probability = 0
	}
	d, err := NewRandom(cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if got := d.Decide(Request{Method: "GET", Host: "x", Path: "/"}).Faults; len(got) != 0 {
			t.Fatalf("got faults with probability 0: %+v", got)
		}
	}
}

func TestReplayDeciderExact(t *testing.T) {
	tr := trace.New(42, []string{"cmd"}, "", time.Now())
	tr.Events = []trace.Event{
		makeEvent(9, "GET example.com/", 1, trace.AppliedFault{Type: "latency", DelayMS: 300}),
		makeEvent(7, "GET example.com/a", 1, trace.AppliedFault{Type: "http_error", Status: 503}),
		makeEvent(1, "GET example.com/b", 1),
	}
	d := NewReplay(tr, trace.AllFaults(tr))
	first := d.Decide(Request{Method: "GET", Host: "example.com", Path: "/"})
	if len(first.Faults) != 1 || first.Faults[0].DelayMS != 300 {
		t.Fatalf("first = %+v", first)
	}
	second := d.Decide(Request{Method: "GET", Host: "example.com", Path: "/a"})
	if len(second.Faults) != 1 || second.Faults[0].Status != 503 {
		t.Fatalf("second = %+v", second)
	}
	third := d.Decide(Request{Method: "GET", Host: "example.com", Path: "/b"})
	if len(third.Faults) != 0 {
		t.Fatalf("third = %+v", third)
	}
	if w := d.Warnings(); len(w) != 0 {
		t.Fatalf("unexpected warnings: %v", w)
	}
}

func TestReplayDeciderSubset(t *testing.T) {
	fp := "GET other.com/"
	tr := trace.New(1, []string{"cmd"}, "", time.Now())
	tr.Events = []trace.Event{makeEvent(1, fp, 1,
		trace.AppliedFault{Type: "latency", DelayMS: 10},
		trace.AppliedFault{Type: "http_error", Status: 503},
	)}
	keep := map[string]bool{tr.Events[0].Faults[1].ID: true}
	d := NewReplay(tr, keep)
	dec := d.Decide(Request{Method: "GET", Host: "other.com", Path: "/"})
	if len(dec.Faults) != 1 || dec.Faults[0].Type != "http_error" {
		t.Fatalf("decision = %+v", dec)
	}
	if w := d.Warnings(); len(w) != 0 {
		t.Fatalf("unexpected warnings: %v", w)
	}
}

func TestReplayUnknownFingerprintWarns(t *testing.T) {
	tr := trace.New(1, []string{"cmd"}, "", time.Now())
	tr.Events = []trace.Event{makeEvent(1, "GET example.com/", 1, trace.AppliedFault{Type: "latency"})}
	d := NewReplay(tr, trace.AllFaults(tr))
	dec := d.Decide(Request{Method: "GET", Host: "other.com", Path: "/"})
	if len(dec.Faults) != 0 {
		t.Fatalf("decision = %+v", dec)
	}
	if w := d.Warnings(); len(w) != 2 {
		t.Fatalf("warnings = %v, want unknown fingerprint and untriggered fault", w)
	}
}

func TestReplayWarnsForUntriggeredFaults(t *testing.T) {
	first := "GET example.com/a"
	second := "GET example.com/b"
	tr := trace.New(1, []string{"cmd"}, "", time.Now())
	tr.Events = []trace.Event{
		makeEvent(1, first, 1, trace.AppliedFault{Type: "latency"}),
		makeEvent(2, second, 1, trace.AppliedFault{Type: "http_error", Status: 503}),
	}
	d := NewReplay(tr, trace.AllFaults(tr))
	d.Decide(Request{Method: "GET", Host: "example.com", Path: "/a"})
	warnings := d.Warnings()
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want one", warnings)
	}
	want := fmt.Sprintf("recorded fault %s on %s was never triggered", tr.Events[1].Faults[0].ID, second+"#1")
	if warnings[0] != want {
		t.Fatalf("warning = %q, want %q", warnings[0], want)
	}
	if again := d.Warnings(); !reflect.DeepEqual(warnings, again) {
		t.Fatalf("Warnings() is not idempotent: %v vs %v", warnings, again)
	}
}

func TestFingerprint(t *testing.T) {
	r := Request{Method: "get", Host: "API.Example.com:443", Path: "/v1/users"}
	if got, want := r.Fingerprint(), "GET api.example.com/v1/users"; got != want {
		t.Fatalf("fingerprint = %q, want %q", got, want)
	}
}
