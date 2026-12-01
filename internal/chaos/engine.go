package chaos

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"

	"github.com/7Lavero/darkguardian/internal/config"
	"github.com/7Lavero/darkguardian/internal/trace"
)

type Request struct {
	Method string
	Host   string
	Path   string
	URL    string
}

func (r Request) Fingerprint() string {
	path := r.Path
	if path == "" {
		path = "/"
	}
	return strings.ToUpper(r.Method) + " " + config.NormalizeHost(r.Host) + path
}

type Decision struct {
	Seq    uint64
	Faults []trace.AppliedFault
}

type Decider interface {
	Decide(req Request) Decision
}

type RandomDecider struct {
	rules []config.CompiledRule
	rng   *rand.Rand
	mu    sync.Mutex
	seq   uint64
}

func NewRandom(cfg *config.Config, seed int64) (*RandomDecider, error) {
	rules, err := config.Compile(cfg)
	if err != nil {
		return nil, err
	}
	return &RandomDecider{
		rules: rules,
		rng:   rand.New(rand.NewSource(seed)),
	}, nil
}

func (d *RandomDecider) Decide(req Request) Decision {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	decision := Decision{Seq: d.seq, Faults: []trace.AppliedFault{}}
	for _, rule := range d.rules {
		if !rule.Matcher.Match(req.Host, req.Path) {
			continue
		}
		for _, f := range rule.Rule.Faults {
			if d.rng.Float64() >= f.Probability {
				continue
			}
			applied := trace.AppliedFault{Type: f.Type, Rule: rule.Rule.Name}
			switch f.Type {
			case "latency":
				applied.DelayMS = f.MinMS + d.rng.Intn(f.MaxMS-f.MinMS+1)
			case "http_error":
				applied.Status = f.StatusCodes[d.rng.Intn(len(f.StatusCodes))]
			case "corrupt_body":
				applied.CorruptRatio = f.CorruptRatio
				if applied.CorruptRatio == 0 {
					applied.CorruptRatio = 0.02
				}
				applied.Truncate = f.Truncate
				applied.CorruptSeed = d.rng.Int63()
			}
			decision.Faults = append(decision.Faults, applied)
		}
	}
	return decision
}

type ReplayDecider struct {
	events   map[uint64]trace.Event
	mu       sync.Mutex
	seq      uint64
	warnings []string
}

func NewReplay(t *trace.Trace, keep map[string]bool) *ReplayDecider {
	filtered := t.WithSubset(keep)
	events := make(map[uint64]trace.Event, len(filtered.Events))
	for _, ev := range filtered.Events {
		events[ev.Seq] = ev
	}
	return &ReplayDecider{events: events}
}

func (d *ReplayDecider) Decide(req Request) Decision {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	decision := Decision{Seq: d.seq, Faults: []trace.AppliedFault{}}
	ev, ok := d.events[d.seq]
	if !ok {
		if d.seq <= uint64(len(d.events)) {
			decision.Faults = []trace.AppliedFault{}
			return decision
		}
		d.warn(fmt.Sprintf("request #%d (%s) is beyond the recorded trace; no fault applied", d.seq, req.Fingerprint()))
		return decision
	}
	if ev.Fingerprint != "" && req.Fingerprint() != ev.Fingerprint {
		d.warn(fmt.Sprintf("request #%d mismatch: recorded %q, got %q (applying recorded faults by sequence)", d.seq, ev.Fingerprint, req.Fingerprint()))
	}
	decision.Faults = append(decision.Faults, ev.Faults...)
	return decision
}

func (d *ReplayDecider) Warnings() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.warnings...)
}

func (d *ReplayDecider) warn(msg string) {
	if len(d.warnings) < 64 {
		d.warnings = append(d.warnings, msg)
	}
}
