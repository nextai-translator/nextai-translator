package gui

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A port of src/common/components/model-option-filter.ts. The patterns there
// use lookaheads, which Go's regexp lacks, so each one is matched by hand in
// the same order a backtracking engine tries it.

type modelOption struct {
	id   string
	name string
}

// filterModelOptions keeps the options whose id or name holds the query.
func filterModelOptions(options []modelOption, query string) []modelOption {
	q := strings.ToLower(strings.TrimSpace(query))
	out := []modelOption{}
	for _, o := range options {
		if strings.Contains(strings.ToLower(o.id), q) || strings.Contains(strings.ToLower(o.name), q) {
			out = append(out, o)
		}
	}
	return out
}

// The three dates of snapshotDate, each followed by (?=$|[-_. :]).
var snapshotAlts = []*regexp.Regexp{
	regexp.MustCompile(`^(?:19|20)\d{2}[-_.]\d{2}[-_.]\d{2}`),
	regexp.MustCompile(`^(?:19|20)\d{2}\d{4}`),
	regexp.MustCompile(`^\d{2}[-_.](?:19|20)\d{2}`),
}

var previewDate = regexp.MustCompile(`(?i)^[-_.](?:preview|exp)[-_.]\d{2}[-_.]\d{2}`)
var monthDay = regexp.MustCompile(`^[-_.](?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])`)

func modelSep(b byte) bool { return b == '-' || b == '_' || b == '.' || b == ' ' }

// dateEnd reports where a snapshot date at p ends, the lookahead included.
func dateEnd(s string, p int, alts ...*regexp.Regexp) (int, bool) {
	for _, re := range alts {
		if loc := re.FindStringIndex(s[p:]); loc != nil {
			e := p + loc[1]
			if e == len(s) || modelSep(s[e]) || s[e] == ':' {
				return e, true
			}
		}
	}
	return 0, false
}

// snapshotSpans finds the matches of the global snapshotDate pattern.
func snapshotSpans(s string) [][2]int {
	var spans [][2]int
	for i := 0; i <= len(s); {
		end, ok := 0, false
		if i == 0 {
			end, ok = dateEnd(s, 0, snapshotAlts...)
		}
		if !ok && i < len(s) && modelSep(s[i]) {
			end, ok = dateEnd(s, i+1, snapshotAlts...)
		}
		if ok {
			start := i
			spans = append(spans, [2]int{start, end})
			i = end
			continue
		}
		i++
	}
	return spans
}

func withoutSnapshots(s string) string {
	spans := snapshotSpans(s)
	if len(spans) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, sp := range spans {
		b.WriteString(s[last:sp[0]])
		last = sp[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func shortSnapshotDate(s string) bool {
	for p := range s {
		if _, ok := dateEnd(s, p, previewDate); ok {
			return true
		}
	}
	if len(s) >= 4 && strings.EqualFold(s[:4], "gpt-") {
		for k := len(s) - 1; k >= 4; k-- { // .* is greedy
			if _, ok := dateEnd(s, k, monthDay); ok {
				return true
			}
		}
	}
	return false
}

func modelWithoutNamespace(id string) string { return id[strings.LastIndex(id, "/")+1:] }

func isDatedModel(o modelOption) bool {
	m := modelWithoutNamespace(o.id)
	return len(snapshotSpans(m)) > 0 || shortSnapshotDate(m)
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// versionEnd walks \d{1,2}(?:[.-]\d{1,2})* from p and returns the first end
// that passes (?=o?(?:$|[-_. ])), trying the same paths as a backtracking
// engine.
func versionEnd(s string, p int) (int, bool) {
	ahead := func(e int) bool {
		if e == len(s) || modelSep(s[e]) {
			return true
		}
		return (s[e] == 'o' || s[e] == 'O') && (e+1 == len(s) || modelSep(s[e+1]))
	}
	var digits func(p int, then func(int) (int, bool)) (int, bool)
	digits = func(p int, then func(int) (int, bool)) (int, bool) {
		if p+1 < len(s) && isDigit(s[p]) && isDigit(s[p+1]) {
			if e, ok := then(p + 2); ok {
				return e, true
			}
		}
		if p < len(s) && isDigit(s[p]) {
			return then(p + 1)
		}
		return 0, false
	}
	var more func(q int) (int, bool)
	more = func(q int) (int, bool) {
		if q < len(s) && (s[q] == '.' || s[q] == '-') {
			if e, ok := digits(q+1, more); ok {
				return e, true
			}
		}
		if ahead(q) {
			return q, true
		}
		return 0, false
	}
	return digits(p, more)
}

func modelGeneration(id string) []int {
	m := withoutSnapshots(modelWithoutNamespace(id))
	for i := 0; i <= len(m); i++ {
		var starts []int
		if i == 0 {
			starts = append(starts, 0)
		}
		if i < len(m) && modelSep(m[i]) {
			starts = append(starts, i+1)
		}
		for _, p := range starts {
			if p < len(m) && (m[p] == 'v' || m[p] == 'V') {
				if e, ok := versionEnd(m, p+1); ok {
					return splitVersion(m[p+1 : e])
				}
			}
			if e, ok := versionEnd(m, p); ok {
				return splitVersion(m[p:e])
			}
		}
	}
	return nil
}

func splitVersion(v string) []int {
	parts := strings.FieldsFunc(v, func(r rune) bool { return r == '.' || r == '-' })
	out := make([]int, len(parts))
	for i, p := range parts {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

// sortModelOptions orders newer generations first; it keeps the input as is.
func sortModelOptions(options []modelOption) []modelOption {
	type entry struct {
		o modelOption
		v []int
	}
	es := make([]entry, len(options))
	for i, o := range options {
		es[i] = entry{o, modelGeneration(o.id)}
	}
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i].v, es[j].v
		for k := 0; k < max(len(a), len(b)); k++ {
			var x, y int
			if k < len(a) {
				x = a[k]
			}
			if k < len(b) {
				y = b[k]
			}
			if x != y {
				return x > y
			}
		}
		return false
	})
	out := make([]modelOption, len(es))
	for i, e := range es {
		out[i] = e.o
	}
	return out
}
