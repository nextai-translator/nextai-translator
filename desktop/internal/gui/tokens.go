package gui

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"math"
	"sync"
	"unicode"
)

// cl100k.bin.gz is OpenAI's cl100k_base.tiktoken (sha256 223921b7…65b2a7):
// each token in rank order, a byte of its length and its bytes, gzipped.
//
//go:embed cl100k.bin.gz
var cl100kData []byte

var cl100k = sync.OnceValue(func() map[string]int {
	r, err := gzip.NewReader(bytes.NewReader(cl100kData))
	if err != nil {
		return nil
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil
	}
	ranks := make(map[string]int, 100256)
	for i := 0; i < len(raw); {
		n := int(raw[i])
		ranks[string(raw[i+1:i+1+n])] = len(ranks)
		i += 1 + n
	}
	return ranks
})

// tokenCache keeps the last count: the editor asks on every frame.
var tokenCache struct {
	text string
	n    int
}

// countTokens is the Tauri editor's countTokens: the number of
// cl100k_base tokens of text, as js-tiktoken encodes it for the
// gpt-3.5-turbo-0613 it falls back to.
func countTokens(text string) int {
	if text == tokenCache.text {
		return tokenCache.n
	}
	ranks := cl100k()
	n := 0
	for _, piece := range cl100kPieces(text) {
		if _, ok := ranks[piece]; ok {
			n++
			continue
		}
		n += bpeCount(ranks, piece)
	}
	tokenCache.text, tokenCache.n = text, n
	return n
}

// bpeCount is the number of tokens tiktoken's byte pair merge leaves of
// piece: it merges the adjacent pair of the lowest rank until none has one.
func bpeCount(ranks map[string]int, piece string) int {
	// parts are the starts of the parts, and the end.
	parts := make([]int, len(piece)+1)
	for i := range parts {
		parts[i] = i
	}
	for len(parts) > 2 {
		best, at := math.MaxInt, -1
		for i := 0; i+2 < len(parts); i++ {
			if r, ok := ranks[piece[parts[i]:parts[i+2]]]; ok && r < best {
				best, at = r, i
			}
		}
		if at < 0 {
			break
		}
		parts = append(parts[:at+1], parts[at+2:]...)
	}
	return len(parts) - 1
}

// cl100kPieces splits text as cl100k_base's pattern does:
//
//	(?i:'s|'t|'re|'ve|'m|'ll|'d)|[^\r\n\p{L}\p{N}]?\p{L}+|\p{N}{1,3}|
//	 ?[^\s\p{L}\p{N}]+[\r\n]*|\s*[\r\n]+|\s+(?!\S)|\s+
func cl100kPieces(text string) []string {
	rs := []rune(text)
	var out []string
	isL := func(i int) bool { return i < len(rs) && unicode.IsLetter(rs[i]) }
	isN := func(i int) bool { return i < len(rs) && unicode.IsNumber(rs[i]) }
	isS := func(i int) bool { return i < len(rs) && (unicode.IsSpace(rs[i]) || rs[i] == '\uFEFF') }
	isNL := func(i int) bool { return i < len(rs) && (rs[i] == '\r' || rs[i] == '\n') }
	isP := func(i int) bool { return i < len(rs) && !isS(i) && !isL(i) && !isN(i) }
	for i := 0; i < len(rs); {
		j := cl100kMatch(rs, i, isL, isN, isS, isNL, isP)
		out = append(out, string(rs[i:j]))
		i = j
	}
	return out
}

// cl100kMatch is the end of the pattern's match at i, the first of its
// alternatives that matches there.
func cl100kMatch(rs []rune, i int, isL, isN, isS, isNL, isP func(int) bool) int {
	// (?i:'s|'t|'re|'ve|'m|'ll|'d)
	if rs[i] == '\'' && i+1 < len(rs) {
		lower := func(k int) rune { return unicode.ToLower(rs[k]) }
		switch lower(i + 1) {
		case 's', 't', 'm', 'd':
			return i + 2
		case 'r', 'v', 'l':
			if i+2 < len(rs) {
				pair := string([]rune{lower(i + 1), lower(i + 2)})
				if pair == "re" || pair == "ve" || pair == "ll" {
					return i + 3
				}
			}
		}
	}
	// [^\r\n\p{L}\p{N}]?\p{L}+
	if isL(i) || (!isNL(i) && !isL(i) && !isN(i) && isL(i+1)) {
		j := i + 1
		for isL(j) {
			j++
		}
		return j
	}
	// \p{N}{1,3}
	if isN(i) {
		j := i + 1
		for j < i+3 && isN(j) {
			j++
		}
		return j
	}
	// ' '?[^\s\p{L}\p{N}]+[\r\n]*
	if k := i + btoi(rs[i] == ' '); isP(k) {
		j := k + 1
		for isP(j) {
			j++
		}
		for isNL(j) {
			j++
		}
		return j
	}
	// The rest start with white space: \s*[\r\n]+ ends at its run's last
	// line break; \s+(?!\S) leaves the run's last space to the next
	// piece, unless the text ends; \s+ takes a lone space.
	end := i
	for isS(end) {
		end++
	}
	for k := end - 1; k >= i; k-- {
		if isNL(k) {
			return k + 1
		}
	}
	if end == len(rs) || end-i == 1 {
		return end
	}
	return end - 1
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
