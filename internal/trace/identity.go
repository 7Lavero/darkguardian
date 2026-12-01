package trace

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strconv"
)

type EventKey struct {
	Fingerprint string
	Occurrence  uint64
}

func (k EventKey) String() string {
	return fmt.Sprintf("%s#%d", k.Fingerprint, k.Occurrence)
}

func EventKeyOf(ev Event) EventKey {
	return EventKey{Fingerprint: ev.Fingerprint, Occurrence: ev.Occurrence}
}

func FaultID(fingerprint string, occurrence uint64, index int, fault AppliedFault) string {
	h := fnv.New64a()
	write := func(s string) {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	write(fingerprint)
	write(strconv.FormatUint(occurrence, 10))
	write(strconv.Itoa(index))
	write(fault.Type)
	write(fault.Rule)
	write(strconv.Itoa(fault.DelayMS))
	write(strconv.Itoa(fault.Status))
	write(strconv.FormatFloat(fault.CorruptRatio, 'g', -1, 64))
	write(strconv.FormatInt(fault.CorruptSeed, 10))
	write(strconv.FormatBool(fault.Truncate))
	return fmt.Sprintf("%s#%d/%d:%016x", fingerprint, occurrence, index, h.Sum64())
}

func SortEvents(events []Event) {
	sort.SliceStable(events, func(i, j int) bool {
		a, b := EventKeyOf(events[i]), EventKeyOf(events[j])
		if a.Fingerprint != b.Fingerprint {
			return a.Fingerprint < b.Fingerprint
		}
		return a.Occurrence < b.Occurrence
	})
}
