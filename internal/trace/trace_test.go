package trace

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	t1 := New(42, []string{"curl", "http://example.com"}, "darkguardian.yaml", time.Now())
	t1.ExitCode = 7
	t1.Events = append(t1.Events, Event{
		Seq: 1, Method: "GET", URL: "http://example.com/v1", Fingerprint: "GET example.com/v1",
		Faults: []AppliedFault{{Type: "latency", DelayMS: 840}, {Type: "http_error", Status: 503}},
	})
	path := filepath.Join(t.TempDir(), "trace.json")
	if err := Save(path, t1); err != nil {
		t.Fatal(err)
	}
	t2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(t1, t2) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", t2, t1)
	}
}

func TestWithSubsetKeepsEventOrder(t *testing.T) {
	tr := New(1, []string{"x"}, "", time.Now())
	tr.Events = []Event{
		{Seq: 1, Faults: []AppliedFault{{Type: "latency"}, {Type: "http_error"}}},
		{Seq: 2, Faults: []AppliedFault{{Type: "reset"}}},
		{Seq: 3},
	}
	got := tr.WithSubset(map[string]bool{FaultID(1, 1): true})
	if len(got.Events) != 3 {
		t.Fatalf("events = %d, want 3", len(got.Events))
	}
	if len(got.Events[0].Faults) != 1 || got.Events[0].Faults[0].Type != "http_error" {
		t.Fatalf("event 1 faults = %+v", got.Events[0].Faults)
	}
	if len(got.Events[1].Faults) != 0 || len(got.Events[2].Faults) != 0 {
		t.Fatalf("unexpected retained faults: %+v", got.Events)
	}
}

func TestShrinkSingleCriticalFault(t *testing.T) {
	all := []string{"0:0", "1:0", "2:0", "3:0", "4:0"}
	minimal, calls, err := Shrink(all, func(ids []string) bool {
		for _, id := range ids {
			if id == "2:0" {
				return true
			}
		}
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(minimal, []string{"2:0"}) {
		t.Fatalf("minimal = %v, want [2:0]", minimal)
	}
	if calls < 2 {
		t.Fatalf("calls = %d, too few", calls)
	}
}

func TestShrinkNoFaultNeeded(t *testing.T) {
	minimal, _, err := Shrink([]string{"0:0", "1:0"}, func([]string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(minimal) != 0 {
		t.Fatalf("minimal = %v, want empty", minimal)
	}
}

func TestShrinkAllFaultsNeeded(t *testing.T) {
	all := []string{"0:0", "1:0", "2:0"}
	minimal, _, err := Shrink(all, func(ids []string) bool { return len(ids) == len(all) })
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(minimal, all) {
		t.Fatalf("minimal = %v, want %v", minimal, all)
	}
}

func TestShrinkRejectsNonReproducingTrace(t *testing.T) {
	if _, _, err := Shrink([]string{"0:0"}, func([]string) bool { return false }); err == nil {
		t.Fatal("expected error when full trace does not fail")
	}
}
