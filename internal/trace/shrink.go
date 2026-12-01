package trace

import (
	"fmt"
	"sort"
	"strings"
)

type TestFunc func(ids []string) bool

func Shrink(all []string, test TestFunc) ([]string, int, error) {
	if len(all) == 0 {
		return nil, 0, nil
	}
	calls := 0
	cache := map[string]bool{}
	call := func(ids []string) bool {
		calls++
		key := strings.Join(sorted(ids), ",")
		if v, ok := cache[key]; ok {
			return v
		}
		v := test(append([]string(nil), ids...))
		cache[key] = v
		return v
	}

	if !call(all) {
		return nil, calls, fmt.Errorf("the full trace does not reproduce the failure")
	}
	if call(nil) {
		return []string{}, calls, nil
	}

	candidate := append([]string(nil), all...)
	n := 2
	for len(candidate) > 1 {
		chunks := split(candidate, n)
		reduced := false
		for _, chunk := range chunks {
			if len(chunk) == 0 {
				continue
			}
			rest := without(candidate, chunk)
			if call(rest) {
				candidate = rest
				if n > 2 {
					n--
				}
				reduced = true
				break
			}
		}
		if reduced {
			continue
		}
		if n >= len(candidate) {
			break
		}
		next := n * 2
		if next > len(candidate) {
			next = len(candidate)
		}
		if next == n {
			break
		}
		n = next
	}
	return candidate, calls, nil
}

func split(ids []string, n int) [][]string {
	size := len(ids) / n
	if size < 1 {
		size = 1
	}
	chunks := make([][]string, 0, n)
	for start := 0; start < len(ids); start += size {
		end := start + size
		if end > len(ids) {
			end = len(ids)
		}
		chunks = append(chunks, append([]string(nil), ids[start:end]...))
	}
	return chunks
}

func without(ids []string, remove []string) []string {
	drop := map[string]bool{}
	for _, id := range remove {
		drop[id] = true
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !drop[id] {
			out = append(out, id)
		}
	}
	return out
}

func sorted(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}
