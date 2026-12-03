package trace

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

func makeEvent(fp string, occurrence uint64, faults ...AppliedFault) Event {
	built := make([]AppliedFault, 0, len(faults))
	for i, f := range faults {
		f.ID = FaultID(fp, occurrence, i, f)
		built = append(built, f)
	}
	return Event{Fingerprint: fp, Occurrence: occurrence, Faults: built}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	t1 := New(42, []string{"curl", "http://example.com"}, "darkguardian.yaml", time.Now())
	t1.ExitCode = 7
	t1.IncludeLocal = true
	t1.Events = []Event{makeEvent("GET example.com/v1", 1,
		AppliedFault{Type: "latency", DelayMS: 840},
		AppliedFault{Type: "http_error", Status: 503},
	)}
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

func TestLoadRejectsUnstableTraces(t *testing.T) {
	dir := t.TempDir()
	v1 := New(1, []string{"x"}, "", time.Now())
	v1.Version = 1
	v1Path := filepath.Join(dir, "v1.json")
	if err := Save(v1Path, v1); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(v1Path); err == nil {
		t.Fatal("expected v1 trace to be rejected")
	}

	noID := New(1, []string{"x"}, "", time.Now())
	noID.Events = []Event{{Fingerprint: "GET x/", Occurrence: 1, Faults: []AppliedFault{{Type: "latency"}}}}
	noIDPath := filepath.Join(dir, "no-id.json")
	if err := Save(noIDPath, noID); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(noIDPath); err == nil {
		t.Fatal("expected fault without stable id to be rejected")
	}
}

func TestFaultIDsStableUnderEventShuffle(t *testing.T) {
	tr := New(1, []string{"x"}, "", time.Now())
	tr.Events = []Event{
		makeEvent("GET z.example.com/a", 2, AppliedFault{Type: "latency"}),
		makeEvent("GET a.example.com/b", 1, AppliedFault{Type: "http_error", Status: 503}),
		makeEvent("GET z.example.com/a", 1, AppliedFault{Type: "connection_reset"}),
	}
	want := tr.FaultIDs()
	shuffled := New(1, []string{"x"}, "", time.Now())
	shuffled.Events = []Event{tr.Events[2], tr.Events[0], tr.Events[1]}
	if got := shuffled.FaultIDs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("shuffled ids = %v, want %v", got, want)
	}
	if len(want) != 3 {
		t.Fatalf("ids = %v, want 3", want)
	}
	seen := map[string]bool{}
	for _, id := range want {
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = true
	}
}

func TestWithSubsetUsesStableIDs(t *testing.T) {
	tr := New(1, []string{"x"}, "", time.Now())
	tr.Events = []Event{makeEvent("GET example.com/a", 1,
		AppliedFault{Type: "latency"},
		AppliedFault{Type: "http_error", Status: 503},
	)}
	keep := map[string]bool{tr.Events[0].Faults[1].ID: true}
	got := tr.WithSubset(keep)
	if len(got.Events[0].Faults) != 1 || got.Events[0].Faults[0].Type != "http_error" {
		t.Fatalf("subset = %+v", got.Events[0].Faults)
	}
	if !reflect.DeepEqual(AllFaults(got), keep) {
		t.Fatalf("AllFaults = %v, want %v", AllFaults(got), keep)
	}
}

func TestShrinkSingleCriticalFault(t *testing.T) {
	all := []string{"GET a/#1/0:aaa", "GET b/#1/0:bbb", "GET c/#1/0:ccc", "GET d/#1/0:ddd", "GET e/#1/0:eee"}
	critical := all[2]
	minimal, calls, err := Shrink(all, func(ids []string) bool {
		for _, id := range ids {
			if id == critical {
				return true
			}
		}
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(minimal, []string{critical}) {
		t.Fatalf("minimal = %v, want [%s]", minimal, critical)
	}
	if calls < 2 {
		t.Fatalf("calls = %d, too few", calls)
	}
}

func TestShrinkStableAcrossShuffledIDs(t *testing.T) {
	all := []string{"GET a/#1/0:aaa", "GET b/#1/0:bbb", "GET c/#1/0:ccc", "GET d/#1/0:ddd"}
	critical := "GET c/#1/0:ccc"
	test := func(ids []string) bool {
		for _, id := range ids {
			if id == critical {
				return true
			}
		}
		return false
	}
	first, _, err := Shrink(all, test)
	if err != nil {
		t.Fatal(err)
	}
	shuffled := []string{all[3], all[1], all[0], all[2]}
	second, _, err := Shrink(shuffled, test)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(first)
	sort.Strings(second)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("minimal sets differ: %v vs %v", first, second)
	}
}

func TestShrinkNoFaultNeeded(t *testing.T) {
	minimal, _, err := Shrink([]string{"GET a/#1/0:aaa", "GET b/#1/0:bbb"}, func([]string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(minimal) != 0 {
		t.Fatalf("minimal = %v, want empty", minimal)
	}
}

func TestShrinkAllFaultsNeeded(t *testing.T) {
	all := []string{"GET a/#1/0:aaa", "GET b/#1/0:bbb", "GET c/#1/0:ccc"}
	minimal, _, err := Shrink(all, func(ids []string) bool { return len(ids) == len(all) })
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(minimal, all) {
		t.Fatalf("minimal = %v, want %v", minimal, all)
	}
}

func TestShrinkRejectsNonReproducingTrace(t *testing.T) {
	if _, _, err := Shrink([]string{"GET a/#1/0:aaa"}, func([]string) bool { return false }); err == nil {
		t.Fatal("expected error when full trace does not fail")
	}
}
