// Package tts is the Tauri app's local text-to-speech (src-tauri/src/tts.rs
// and src/common/tts/local-tts.ts): MeloTTS for Chinese (and the English
// in it) and Kokoro for English, run offline by sherpa-onnx, their models
// downloaded on first use into the app's data directory, where the Tauri
// app keeps them too.
package tts

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// languages are LOCAL_TTS_LANGUAGES: the app's language codes the local
// models speak.
var languages = map[string]bool{"en": true, "zh-Hans": true, "zh-Hant": true, "yue": true, "lzh": true}

// IsLanguage reports whether the local models speak the app's language
// code lang (isLocalTTSLanguage).
func IsLanguage(lang string) bool { return languages[lang] }

// Voice is a voice of the local models, as fetchLocalVoices lists them.
type Voice struct {
	ID, Name, Lang string
}

// Voices lists the local voices: one per locale they speak.
func Voices() []Voice {
	return []Voice{
		{ID: "melo-tts-zh-en", Name: "MeloTTS Chinese + English", Lang: "zh-CN"},
		{ID: "melo-tts-zh-en", Name: "MeloTTS Chinese + English", Lang: "zh-TW"},
		{ID: "melo-tts-zh-en", Name: "MeloTTS Chinese + English", Lang: "zh-HK"},
		{ID: "kokoro-en", Name: "Kokoro English", Lang: "en-US"},
	}
}

// stripRules are stripMarkdownForSpeech's replacements, in order.
var stripRules = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile("(?s)```.*?```"), " "},
	{regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`), " "},
	{regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`), "$1"},
	{regexp.MustCompile("`([^`]*)`"), "$1"},
	{regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s+`), ""},
	{regexp.MustCompile(`(?m)^\s{0,3}>\s?`), ""},
	{regexp.MustCompile(`(?m)^\s*(?:[-*+]|\d+[.)])\s+`), ""},
	{regexp.MustCompile(`https?://\S+`), " "},
	{regexp.MustCompile(`<[^>]+>`), " "},
	{regexp.MustCompile(`(?:\*\*|__|~~|[*_])`), ""},
}

var (
	spaceRun   = regexp.MustCompile(`[ \t]{2,}`)
	newlineRun = regexp.MustCompile(`\n{3,}`)
)

// StripMarkdown is stripMarkdownForSpeech: the text without what is not
// read out, as Markdown marks, links' targets, emoji and arrows.
func StripMarkdown(text string) string {
	for _, r := range stripRules {
		text = r.re.ReplaceAllString(text, r.to)
	}
	text = strings.Map(func(r rune) rune {
		switch {
		case isPictographic(r), r >= 0x2190 && r <= 0x21FF, r >= 0x2500 && r <= 0x27BF, r == 0xFE0F, r == 0x200D:
			return -1
		}
		return r
	}, text)
	text = spaceRun.ReplaceAllString(text, " ")
	text = newlineRun.ReplaceAllString(text, "\n\n")
	return strings.TrimFunc(text, isJSSpace)
}

// isPictographic approximates \p{Extended_Pictographic}, which Go's
// regexp lacks: the emoji and pictograph blocks, and the older symbols
// Unicode marks so.
func isPictographic(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF, r >= 0x1FC00 && r <= 0x1FFFD:
		return true
	case r >= 0x2600 && r <= 0x27BF:
		return true
	}
	switch r {
	case 0x00A9, 0x00AE, 0x203C, 0x2049, 0x2122, 0x2139, 0x231A, 0x231B, 0x2328, 0x23CF,
		0x24C2, 0x25AA, 0x25AB, 0x25B6, 0x25C0, 0x2934, 0x2935, 0x2B05, 0x2B06, 0x2B07,
		0x2B1B, 0x2B1C, 0x2B50, 0x2B55, 0x3030, 0x303D, 0x3297, 0x3299:
		return true
	}
	return r >= 0x23E9 && r <= 0x23FA || r >= 0x25FB && r <= 0x25FE
}

// isJSSpace is what String.prototype.trim removes.
func isJSSpace(r rune) bool { return unicode.IsSpace(r) || r == 0xFEFF }

// isHan is tts.rs's is_han.
func isHan(r rune) bool {
	return r >= 0x3400 && r <= 0x4DBF || r >= 0x4E00 && r <= 0x9FFF || r >= 0xF900 && r <= 0xFAFF || r >= 0x20000 && r <= 0x2FA1F
}

// isHanScript is \p{Script=Han}.
func isHanScript(r rune) bool { return unicode.Is(unicode.Han, r) }

func containsHan(s string) bool { return strings.ContainsFunc(s, isHanScript) }

const (
	maxChunkZh = 30
	maxChunkEn = 80
)

// splitAtWord cuts text into pieces of at most max characters, after a
// space or a comma in the second half of each where there is one.
func splitAtWord(text string, max int) []string {
	chars := []rune(strings.TrimFunc(text, isJSSpace))
	var chunks []string
	for len(chars) > max {
		end := max
		for i := max; float64(i) > float64(max)/2; i-- {
			if strings.ContainsRune(",，、;；:：", chars[i]) || unicode.IsSpace(chars[i]) {
				end = i + 1
				break
			}
		}
		chunks = append(chunks, strings.TrimFunc(string(chars[:end]), isJSSpace))
		chars = chars[end:]
	}
	if rest := strings.TrimFunc(string(chars), isJSSpace); rest != "" {
		chunks = append(chunks, rest)
	}
	out := chunks[:0]
	for _, c := range chunks {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// SplitText is splitSpeechText: the pieces text is synthesized in, a
// sentence or less each, after StripMarkdown.
func SplitText(text string) []string {
	clean := StripMarkdown(text)
	if clean == "" {
		return nil
	}
	var sentences []string
	var cur strings.Builder
	chars := []rune(clean)
	for i, r := range chars {
		cur.WriteRune(r)
		decimal := r == '.' && i > 0 && isDigit(chars[i-1]) && i+1 < len(chars) && isDigit(chars[i+1])
		if !decimal && strings.ContainsRune("。！？.!?；;\n", r) {
			if s := strings.TrimFunc(cur.String(), isJSSpace); s != "" {
				sentences = append(sentences, s)
			}
			cur.Reset()
		}
	}
	if s := strings.TrimFunc(cur.String(), isJSSpace); s != "" {
		sentences = append(sentences, s)
	}
	var out []string
	for _, s := range sentences {
		max := maxChunkEn
		if containsHan(s) {
			max = maxChunkZh
		}
		out = append(out, splitAtWord(s, max)...)
	}
	return out
}

// Part is a piece of a text, as segmentSpeechText cuts it: a word, or what
// is between two. Start and End are byte offsets into the text.
type Part struct {
	Text       string
	Start, End int
	IsWord     bool
	// WordIndex counts the words before this one, for a word.
	WordIndex int
}

// Segment cuts text into words and what is between them, as
// segmentSpeechText does where Intl.Segmenter is missing: a Han character
// is a word, as is a run of letters and digits with apostrophes inside.
// The word indexes Speak's OnWord reports are those of Segment on the
// text spoken.
func Segment(text string) []Part {
	var parts []Part
	cursor, words := 0, 0
	push := func(start, end int, word bool) {
		p := Part{Text: text[start:end], Start: start, End: end, IsWord: word, WordIndex: -1}
		if word {
			p.WordIndex = words
			words++
		}
		parts = append(parts, p)
	}
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		if isHanScript(r) {
			if i > cursor {
				push(cursor, i, false)
			}
			push(i, i+n, true)
			i += n
			cursor = i
			continue
		}
		if !isLetterOrDigit(r) {
			i += n
			continue
		}
		start := i
		end := wordEnd(text, i)
		if start > cursor {
			push(cursor, start, false)
		}
		push(start, end, true)
		i, cursor = end, end
	}
	if cursor < len(text) {
		push(cursor, len(text), false)
	}
	return parts
}

// isLetterOrDigit is [\p{L}\p{N}] less Han, which words of its own take.
func isLetterOrDigit(r rune) bool {
	return (unicode.IsLetter(r) || unicode.IsNumber(r)) && !isHanScript(r)
}

// wordEnd returns where the word starting at i ends: [\p{L}\p{N}]+ then
// any number of an apostrophe and [\p{L}\p{N}]+. As in JavaScript's
// regexp, Han characters are letters here.
func wordEnd(text string, i int) int {
	run := func(i int) int {
		for i < len(text) {
			r, n := utf8.DecodeRuneInString(text[i:])
			if !unicode.IsLetter(r) && !unicode.IsNumber(r) {
				break
			}
			i += n
		}
		return i
	}
	i = run(i)
	for i < len(text) {
		r, n := utf8.DecodeRuneInString(text[i:])
		if r != '\'' && r != '’' {
			break
		}
		j := run(i + n)
		if j == i+n {
			break
		}
		i = j
	}
	return i
}

// Words returns the words of text, in the order of their indexes.
func Words(text string) []Part {
	var out []Part
	for _, p := range Segment(text) {
		if p.IsWord {
			out = append(out, p)
		}
	}
	return out
}

var vowelGroups = regexp.MustCompile(`(?i)[aeiouyàáâäèéêëìíîïòóôöùúûüæø]+`)

// wordWeight is estimateWordWeight: about the syllables a word takes.
func wordWeight(s string) float64 {
	if containsHan(s) {
		return float64(utf8.RuneCountInString(s))
	}
	return float64(max(1, len(vowelGroups.FindAllStringIndex(s, -1)))) + 0.3
}

// pauseWeight is estimatePauseWeight: the pauses punctuation makes.
func pauseWeight(s string) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case strings.ContainsRune("，,、；;：:", r):
			w += 0.6
		case strings.ContainsRune("。．.！!？?…", r):
			w += 1
		}
	}
	return w
}

// WordStarts is getSpeechWordStarts: when each word of text starts, as a
// fraction of the time it takes to say.
func WordStarts(text string) []float64 {
	parts := Segment(text)
	weights := make([]float64, len(parts))
	total := 0.0
	for i, p := range parts {
		if p.IsWord {
			weights[i] = wordWeight(p.Text)
		} else {
			weights[i] = pauseWeight(p.Text)
		}
		total += weights[i]
	}
	var starts []float64
	elapsed := 0.0
	for i, p := range parts {
		if p.IsWord {
			if total > 0 {
				starts = append(starts, elapsed/total)
			} else {
				starts = append(starts, 0)
			}
		}
		elapsed += weights[i]
	}
	return starts
}

// FindWordIndex is findSpeechWordIndex: the index of the word at the byte
// offset at in text, or of the first after it; -1 for none.
func FindWordIndex(text string, at int) int {
	parts := Segment(text)
	for _, p := range parts {
		if p.IsWord && at >= p.Start && at < p.End {
			return p.WordIndex
		}
	}
	for _, p := range parts {
		if p.IsWord && p.Start >= at {
			return p.WordIndex
		}
	}
	return -1
}
