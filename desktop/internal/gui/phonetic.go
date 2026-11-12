package gui

import (
	"regexp"
	"strings"
	"unicode/utf16"
)

// A phoneticSegment is a piece of a line of a translation, as the Tauri
// app's PhoneticText splits it: text, a phonetic transcription or an
// example sentence, the last two with what their speaker reads.
type phoneticSegment struct {
	kind   string // "text", "phonetic" or "example"
	text   string
	speech string
}

var (
	phoneticRe       = regexp.MustCompile(`·\s*(/\s*([^/\n]{1,120}?)\s*/)`)
	exampleHeaderRe  = regexp.MustCompile(`(?i)(?:例句|示例|examples?|example sentences?)\s*[：:]\s*`)
	numberedRe       = regexp.MustCompile(`^\s*(?:[-*+]\s*)?\d+(?:[.)、]\s*|\s+)`)
	trailingRe       = regexp.MustCompile(`\s*([（(][^()（）\n]{1,500}[)）])\s*$`)
	speechHeadingRe  = regexp.MustCompile(`^\s{0,3}#{1,6}\s+`)
	speechBulletRe   = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)、])\s*`)
	speechMarkRe     = regexp.MustCompile("(?:\\*\\*|__|~~|[*_`])")
	speechTrailingRe = regexp.MustCompile(`\s+\([^)]*\)\s*$`)
	speechLabelRe    = regexp.MustCompile(`^\[[^\]]+\]$`)
	// englishWordRe is the Tauri app's ENGLISH_WORD_PATTERN, the words
	// a hover card explains.
	englishWordRe = regexp.MustCompile(`[A-Za-z]+(?:['’][A-Za-z]+)*(?:-[A-Za-z]+)*`)
)

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// cleanSpeechCandidate is the text of a line a speaker could read: no
// heading, bullet, emphasis or trailing gloss, nor a lone [label].
func cleanSpeechCandidate(v string) string {
	s := strings.TrimSpace(v)
	s = speechHeadingRe.ReplaceAllString(s, "")
	s = speechBulletRe.ReplaceAllString(s, "")
	s = speechMarkRe.ReplaceAllString(s, "")
	s = speechTrailingRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" || speechLabelRe.MatchString(s) || utf16Len(s) > 120 {
		return ""
	}
	return s
}

// findSpeechText is the word a transcription at i of text is of: the line
// before it, or the lines above, or the text translated.
func findSpeechText(text string, i int, fallback string) string {
	lines := strings.Split(text[:i], "\n")
	for j := len(lines) - 1; j >= 0; j-- {
		if s := cleanSpeechCandidate(lines[j]); s != "" {
			return s
		}
	}
	return cleanSpeechCandidate(fallback)
}

func parsePhonetics(text, fallback string) []phoneticSegment {
	var segs []phoneticSegment
	cursor := 0
	for _, m := range phoneticRe.FindAllStringSubmatchIndex(text, -1) {
		start := m[0] + strings.Index(text[m[0]:m[1]], "/")
		if start > cursor {
			segs = append(segs, phoneticSegment{kind: "text", text: text[cursor:start]})
		}
		phonetic := text[m[2]:m[3]]
		if speech := findSpeechText(text, m[0], fallback); speech == "" {
			segs = append(segs, phoneticSegment{kind: "text", text: phonetic})
		} else {
			segs = append(segs, phoneticSegment{kind: "phonetic", text: phonetic, speech: speech})
		}
		cursor = m[1]
	}
	if cursor < len(text) {
		segs = append(segs, phoneticSegment{kind: "text", text: text[cursor:]})
	}
	if len(segs) == 0 {
		return []phoneticSegment{{kind: "text", text: text}}
	}
	return segs
}

// parseExampleLine splits a line holding an example sentence followed by
// its translation in parentheses, after an "Example:" or a number.
func parseExampleLine(line string) []phoneticSegment {
	tr := trailingRe.FindStringIndex(line)
	if tr == nil {
		return nil
	}
	before := strings.TrimRight(line[:tr[0]], " \t\r\n\f\v 　")
	start := -1
	if h := exampleHeaderRe.FindStringIndex(before); h != nil {
		start = h[1]
	} else if n := numberedRe.FindStringIndex(before); n != nil {
		start = n[1]
	}
	if start < 0 {
		return nil
	}
	speech := strings.TrimSpace(before[start:])
	if speech == "" || utf16Len(speech) > 500 {
		return nil
	}
	at := start + strings.Index(before[start:], speech)
	return []phoneticSegment{
		{kind: "text", text: line[:at]},
		{kind: "example", text: speech, speech: speech},
		{kind: "text", text: line[at+len(speech):]},
	}
}

// parsePhoneticSegments is the Tauri app's parsePhoneticSegments.
func parsePhoneticSegments(text, fallback string) []phoneticSegment {
	var segs []phoneticSegment
	add := func(s phoneticSegment) {
		if s.kind == "text" && len(segs) > 0 && segs[len(segs)-1].kind == "text" {
			segs[len(segs)-1].text += s.text
			return
		}
		segs = append(segs, s)
	}
	for _, ps := range parsePhonetics(text, fallback) {
		if ps.kind != "text" {
			add(ps)
			continue
		}
		for _, line := range splitKeepNewlines(ps.text) {
			var ex []phoneticSegment
			if line != "\n" {
				ex = parseExampleLine(line)
			}
			if ex == nil {
				ex = []phoneticSegment{{kind: "text", text: line}}
			}
			for _, s := range ex {
				add(s)
			}
		}
	}
	// JavaScript's split keeps empty strings, which add to nothing; drop
	// the empty texts they leave.
	out := segs[:0]
	for _, s := range segs {
		if s.kind != "text" || s.text != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []phoneticSegment{{kind: "text", text: text}}
	}
	return out
}

// splitKeepNewlines is JavaScript's s.split(/(\n)/).
func splitKeepNewlines(s string) []string {
	var out []string
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			return append(out, s)
		}
		out = append(out, s[:i], "\n")
		s = s[i+1:]
	}
}

// A wordPart is a piece of text, a word a hover card explains or not.
type wordPart struct {
	text string
	word bool
}

// splitWords splits text into its English words and what is between them.
func splitWords(text string) []wordPart {
	var parts []wordPart
	last := 0
	for _, m := range englishWordRe.FindAllStringIndex(text, -1) {
		if m[0] > last {
			parts = append(parts, wordPart{text: text[last:m[0]]})
		}
		parts = append(parts, wordPart{text: text[m[0]:m[1]], word: true})
		last = m[1]
	}
	if last < len(text) {
		parts = append(parts, wordPart{text: text[last:]})
	}
	return parts
}
