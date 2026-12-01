package chaos

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"strconv"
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
	Seq         uint64
	Fingerprint string
	Occurrence  uint64
	Faults      []trace.AppliedFault
}

type Decider interface {
	Decide(req Request) Decision
}

type RandomDecider struct {
	rules []config.CompiledRule
	seed  int64
	mu    sync.Mutex
	seq   uint64
	occ   map[string]uint64
}

func faultSeed(seed int64, fingerprint string, occurrence uint64, ruleIndex, faultIndex int) int64 {
	h := fnv.New64a()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	write(strconv.FormatInt(seed, 10))
	write(fingerprint)
	write(strconv.FormatUint(occurrence, 10))
	write(strconv.Itoa(ruleIndex))
	write(strconv.Itoa(faultIndex))
	return int64(h.Sum64())
}

func NewRandom(cfg *config.Config, seed int64) (*RandomDecider, error) {
	rules, err := config.Compile(cfg)
	if err != nil {
		return nil, err
	}
	return &RandomDecider{
		rules: rules,
		seed:  seed,
		occ:   map[string]uint64{},
	}, nil
}

func (d *RandomDecider) Decide(req Request) Decision {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	fp := req.Fingerprint()
	d.occ[fp]++
	decision := Decision{
		Seq:         d.seq,
		Fingerprint: fp,
		Occurrence:  d.occ[fp],
		Faults:      []trace.AppliedFault{},
	}
	for ruleIndex, rule := range d.rules {
		if !rule.Matcher.Match(req.Host, req.Path) {
			continue
		}
		for faultIndex, f := range rule.Rule.Faults {
			rng := rand.New(rand.NewSource(faultSeed(d.seed, fp, decision.Occurrence, ruleIndex, faultIndex)))
			if rng.Float64() >= f.Probability {
				continue
			}
			applied := trace.AppliedFault{Type: f.Type, Rule: rule.Rule.Name}
			switch f.Type {
			case "latency":
				applied.DelayMS = f.MinMS + rng.Intn(f.MaxMS-f.MinMS+1)
			case "http_error":
				applied.Status = f.StatusCodes[rng.Intn(len(f.StatusCodes))]
			case "corrupt_body":
				applied.CorruptRatio = f.CorruptRatio
				if applied.CorruptRatio == 0 {
					applied.CorruptRatio = 0.02
				}
				applied.Truncate = f.Truncate
				applied.CorruptSeed = rng.Int63()
			}
			applied.ID = trace.FaultID(fp, decision.Occurrence, len(decision.Faults), applied)
			decision.Faults = append(decision.Faults, applied)
		}
	}
	return decision
}

type eventKey struct {
	fingerprint string
	occurrence  uint64
}

func (k eventKey) String() string {
	return fmt.Sprintf("%s#%d", k.fingerprint, k.occurrence)
}

type ReplayDecider struct {
	events     map[eventKey]trace.Event
	filtered   []trace.Event
	occ        map[string]uint64
	maxOcc     map[string]uint64
	seenFaults map[string]bool
	warnings   []string
	finalized  bool
	seq        uint64
	mu         sync.Mutex
}

func NewReplay(t *trace.Trace, keep map[string]bool) *ReplayDecider {
	filtered := t.WithSubset(keep)
	d := &ReplayDecider{
		events:     make(map[eventKey]trace.Event, len(filtered.Events)),
		filtered:   filtered.Events,
		occ:        map[string]uint64{},
		maxOcc:     map[string]uint64{},
		seenFaults: map[string]bool{},
	}
	for _, ev := range filtered.Events {
		key := eventKey{fingerprint: ev.Fingerprint, occurrence: ev.Occurrence}
		d.events[key] = ev
		if ev.Occurrence > d.maxOcc[ev.Fingerprint] {
			d.maxOcc[ev.Fingerprint] = ev.Occurrence
		}
	}
	return d
}

func (d *ReplayDecider) Decide(req Request) Decision {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seq++
	fp := req.Fingerprint()
	d.occ[fp]++
	decision := Decision{
		Seq:         d.seq,
		Fingerprint: fp,
		Occurrence:  d.occ[fp],
		Faults:      []trace.AppliedFault{},
	}
	key := eventKey{fingerprint: fp, occurrence: decision.Occurrence}
	ev, ok := d.events[key]
	if !ok {
		max, known := d.maxOcc[fp]
		switch {
		case !known:
			d.warnLocked(fmt.Sprintf("no recorded request for %s (occurrence %d); no fault applied", key.String(), decision.Occurrence))
		case decision.Occurrence > max:
			d.warnLocked(fmt.Sprintf("request %s was issued more times than recorded; no fault applied", key.String()))
		}
		return decision
	}
	for i, f := range ev.Faults {
		decision.Faults = append(decision.Faults, f)
		d.seenFaults[faultID(ev, i, f)] = true
	}
	return decision
}

func (d *ReplayDecider) Warnings() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.finalized {
		d.finalized = true
		events := append([]trace.Event(nil), d.filtered...)
		trace.SortEvents(events)
		for _, ev := range events {
			for i, f := range ev.Faults {
				id := faultID(ev, i, f)
				if !d.seenFaults[id] {
					d.warnLocked(fmt.Sprintf("recorded fault %s on %s was never triggered", id, trace.EventKeyOf(ev)))
				}
			}
		}
	}
	return append([]string(nil), d.warnings...)
}

func (d *ReplayDecider) warnLocked(msg string) {
	if len(d.warnings) < 64 {
		d.warnings = append(d.warnings, msg)
	}
}

func faultID(ev trace.Event, index int, f trace.AppliedFault) string {
	if f.ID != "" {
		return f.ID
	}
	return trace.FaultID(ev.Fingerprint, ev.Occurrence, index, f)
}
