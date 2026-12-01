package chaos

import (
	"reflect"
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

func TestFaultParameters(t *testing.T) {
	d, err := NewRandom(allFaultsConfig(), 7)
	if err != nil {
		t.Fatal(err)
	}
	dec := d.Decide(Request{Method: "GET", Host: "example.com", Path: "/", URL: "http://example.com/"})
	if len(dec.Faults) != 4 {
		t.Fatalf("faults = %d, want 4", len(dec.Faults))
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
	}
	if dec.Seq != 1 {
		t.Fatalf("seq = %d, want 1", dec.Seq)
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
		{Seq: 1, Fingerprint: "GET example.com/", Faults: []trace.AppliedFault{{Type: "latency", DelayMS: 300}}},
		{Seq: 2, Fingerprint: "GET example.com/a", Faults: []trace.AppliedFault{{Type: "http_error", Status: 503}}},
		{Seq: 3, Fingerprint: "GET example.com/b"},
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

func TestReplayDeciderSubsetAndMismatch(t *testing.T) {
	tr := trace.New(1, []string{"cmd"}, "", time.Now())
	tr.Events = []trace.Event{{Seq: 1, Fingerprint: "GET example.com/", Faults: []trace.AppliedFault{{Type: "latency"}, {Type: "http_error"}}}}
	d := NewReplay(tr, map[string]bool{trace.FaultID(1, 1): true})
	dec := d.Decide(Request{Method: "GET", Host: "other.com", Path: "/"})
	if len(dec.Faults) != 1 || dec.Faults[0].Type != "http_error" {
		t.Fatalf("decision = %+v", dec)
	}
	if len(d.Warnings()) != 1 {
		t.Fatalf("warnings = %v, want one fingerprint mismatch", d.Warnings())
	}
}

func TestFingerprint(t *testing.T) {
	r := Request{Method: "get", Host: "API.Example.com:443", Path: "/v1/users"}
	if got, want := r.Fingerprint(), "GET api.example.com/v1/users"; got != want {
		t.Fatalf("fingerprint = %q, want %q", got, want)
	}
}
