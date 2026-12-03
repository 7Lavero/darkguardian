package trace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	FileVersion = 2
	DefaultOut  = ".dg-trace.json"
)

type AppliedFault struct {
	ID           string  `json:"id"`
	Type         string  `json:"type"`
	Rule         string  `json:"rule,omitempty"`
	DelayMS      int     `json:"ms,omitempty"`
	Status       int     `json:"status,omitempty"`
	CorruptRatio float64 `json:"corrupt_ratio,omitempty"`
	CorruptSeed  int64   `json:"corrupt_seed,omitempty"`
	Truncate     bool    `json:"truncate,omitempty"`
}

type Event struct {
	Seq         uint64         `json:"seq"`
	Method      string         `json:"method"`
	URL         string         `json:"url"`
	Fingerprint string         `json:"fingerprint"`
	Occurrence  uint64         `json:"occurrence"`
	Faults      []AppliedFault `json:"faults"`
}

type Trace struct {
	Version      int       `json:"version"`
	Seed         int64     `json:"seed"`
	Command      []string  `json:"command"`
	ConfigPath   string    `json:"config_path,omitempty"`
	IncludeLocal bool      `json:"include_local,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	ExitCode     int       `json:"exit_code"`
	Events       []Event   `json:"events"`
}

func New(seed int64, command []string, configPath string, startedAt time.Time) *Trace {
	return &Trace{
		Version:    FileVersion,
		Seed:       seed,
		Command:    append([]string(nil), command...),
		ConfigPath: configPath,
		StartedAt:  startedAt.UTC(),
		Events:     []Event{},
	}
}

func Save(path string, t *Trace) error {
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return fmt.Errorf("encode trace: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".dg-trace-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp trace: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write trace: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close trace: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("save trace %q: %w", path, err)
	}
	return nil
}

func Load(path string) (*Trace, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read trace %q: %w", path, err)
	}
	var t Trace
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("parse trace %q: %w", path, err)
	}
	if t.Version != FileVersion {
		return nil, fmt.Errorf("unsupported trace version %d (expected %d; regenerate the trace with dg run)", t.Version, FileVersion)
	}
	if len(t.Command) == 0 {
		return nil, fmt.Errorf("trace %q contains no command", path)
	}
	for i, ev := range t.Events {
		if ev.Fingerprint == "" {
			return nil, fmt.Errorf("trace %q event %d has no fingerprint", path, i+1)
		}
		if ev.Occurrence == 0 {
			return nil, fmt.Errorf("trace %q event %d has no occurrence", path, i+1)
		}
		for j, f := range ev.Faults {
			if f.ID == "" {
				return nil, fmt.Errorf("trace %q event %d fault %d has no stable id", path, i+1, j+1)
			}
		}
	}
	return &t, nil
}

func (t *Trace) Event(seq uint64) (Event, bool) {
	if seq == 0 || int(seq) > len(t.Events) {
		return Event{}, false
	}
	return t.Events[int(seq)-1], true
}

func (t *Trace) FaultIDs() []string {
	events := append([]Event(nil), t.Events...)
	SortEvents(events)
	ids := []string{}
	for _, ev := range events {
		for i, f := range ev.Faults {
			id := f.ID
			if id == "" {
				id = FaultID(ev.Fingerprint, ev.Occurrence, i, f)
			}
			ids = append(ids, id)
		}
	}
	return ids
}

func (t *Trace) WithSubset(keep map[string]bool) *Trace {
	clone := *t
	clone.Command = append([]string(nil), t.Command...)
	clone.Events = make([]Event, len(t.Events))
	for i, ev := range t.Events {
		clone.Events[i] = ev
		clone.Events[i].Faults = []AppliedFault{}
		for j, f := range ev.Faults {
			id := f.ID
			if id == "" {
				id = FaultID(ev.Fingerprint, ev.Occurrence, j, f)
			}
			if keep[id] {
				clone.Events[i].Faults = append(clone.Events[i].Faults, f)
			}
		}
	}
	return &clone
}

func AllFaults(t *Trace) map[string]bool {
	keep := map[string]bool{}
	for _, id := range t.FaultIDs() {
		keep[id] = true
	}
	return keep
}
