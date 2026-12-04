package store

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

// VocabularyItem is a word of the word book, as the Tauri app's
// VocabularyItem (src/common/internal-services/db.ts): the word is its key,
// and the times are milliseconds since the epoch, as strings.
type VocabularyItem struct {
	Word        string `json:"word"`
	ReviewCount int    `json:"reviewCount"`
	Description string `json:"description"`
	UpdatedAt   string `json:"updatedAt"`
	CreatedAt   string `json:"createdAt"`
}

// PutWord adds the word to the word book, or replaces it. An item without
// times gets the present one.
func (s *Store) PutWord(w VocabularyItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.stamp()
	if w.CreatedAt == "" {
		w.CreatedAt = now
	}
	if w.UpdatedAt == "" {
		w.UpdatedAt = now
	}
	if i := s.wordIndex(w.Word); i >= 0 {
		s.d.Vocabulary[i] = w
	} else {
		s.d.Vocabulary = append(s.d.Vocabulary, w)
	}
	return s.commit()
}

// Word returns the word book's item of the word.
func (s *Store) Word(word string) (VocabularyItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.wordIndex(word); i >= 0 {
		return s.d.Vocabulary[i], true
	}
	return VocabularyItem{}, false
}

// IsCollected reports whether the word is in the word book.
func (s *Store) IsCollected(word string) bool {
	_, ok := s.Word(word)
	return ok
}

// DeleteWord takes the word out of the word book.
func (s *Store) DeleteWord(word string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.wordIndex(word)
	if i < 0 {
		return nil
	}
	s.d.Vocabulary = slices.Delete(s.d.Vocabulary, i, i+1)
	return s.commit()
}

// ReviewWord counts another review of a collected word, as the translator
// does when it looks the word up again; it reports whether the word is
// collected.
func (s *Store) ReviewWord(word string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.wordIndex(word)
	if i < 0 {
		return false, nil
	}
	s.d.Vocabulary[i].ReviewCount++
	s.d.Vocabulary[i].UpdatedAt = s.stamp()
	return true, s.commit()
}

// CountWords returns how many words the word book has.
func (s *Store) CountWords() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.Vocabulary)
}

// Words lists the word book in the order the words were put.
func (s *Store) Words() []VocabularyItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.d.Vocabulary)
}

// FrequentWords lists the limit words reviewed most, most first.
func (s *Store) FrequentWords(limit int) []VocabularyItem {
	out := s.Words()
	slices.SortStableFunc(out, func(a, b VocabularyItem) int { return cmp.Compare(b.ReviewCount, a.ReviewCount) })
	if limit >= 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// RandomWords picks limit words at random, or returns them all when the
// word book has no more.
func (s *Store) RandomWords(limit int) []VocabularyItem {
	out := s.Words()
	if len(out) <= limit {
		return out
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out[:limit]
}

func (s *Store) wordIndex(word string) int {
	return slices.IndexFunc(s.d.Vocabulary, func(w VocabularyItem) bool { return w.Word == word })
}

// mergeWords puts words from another store, keeping those already here;
// it reports whether any was added. s.mu must be held.
func (s *Store) mergeWords(words []VocabularyItem) bool {
	added := false
	for _, w := range words {
		if strings.TrimSpace(w.Word) == "" || s.wordIndex(w.Word) >= 0 {
			continue
		}
		s.d.Vocabulary = append(s.d.Vocabulary, w)
		added = true
	}
	return added
}

// VocabularyCSV is the word book as exportToCsv (src/common/utils.ts)
// writes it: a header of the keys, each followed by a comma, then a row per
// word, its updatedAt behind a tab (so that a spreadsheet keeps it as text)
// and the other fields quoted, a quote inside one doubled, lines ended by
// CRLF. The desktop export has no byte order mark: the Tauri app wrote the
// file with writeTextFile, and only the browser download starts with one.
func VocabularyCSV(words []VocabularyItem) string {
	if len(words) == 0 {
		return ""
	}
	var b strings.Builder
	for _, k := range []string{"word", "reviewCount", "description", "updatedAt", "createdAt"} {
		b.WriteString(k + ",")
	}
	b.WriteString("\r\n")
	// toCsvField: one bare quote would end the field early and shift every
	// column after it.
	q := func(v string) { b.WriteString(`"` + strings.ReplaceAll(v, `"`, `""`) + `",`) }
	for _, w := range words {
		q(w.Word)
		q(strconv.Itoa(w.ReviewCount))
		q(w.Description)
		b.WriteString("\t" + w.UpdatedAt + ",")
		q(w.CreatedAt)
		b.WriteString("\r\n")
	}
	return b.String()
}
