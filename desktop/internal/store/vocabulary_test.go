package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVocabulary(t *testing.T) {
	s, path := open(t)
	s.now = func() time.Time { return time.UnixMilli(1700000000000) }
	changes := 0
	s.OnChange(func() { changes++ })

	if s.IsCollected("apple") || s.CountWords() != 0 {
		t.Fatal("empty word book has words")
	}
	if err := s.PutWord(VocabularyItem{Word: "apple", ReviewCount: 1, Description: "n. 苹果"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutWord(VocabularyItem{Word: "pear", ReviewCount: 3, Description: "n. 梨"}); err != nil {
		t.Fatal(err)
	}
	w, ok := s.Word("apple")
	if !ok || w.CreatedAt != "1700000000000" || w.UpdatedAt != "1700000000000" || w.ReviewCount != 1 {
		t.Fatalf("apple = %+v %v", w, ok)
	}
	s.now = func() time.Time { return time.UnixMilli(1700000000500) }
	if ok, err := s.ReviewWord("apple"); !ok || err != nil {
		t.Fatalf("review: %v %v", ok, err)
	}
	if ok, _ := s.ReviewWord("missing"); ok {
		t.Fatal("reviewed a word not collected")
	}
	w, _ = s.Word("apple")
	if w.ReviewCount != 2 || w.UpdatedAt != "1700000000500" || w.CreatedAt != "1700000000000" {
		t.Fatalf("reviewed apple = %+v", w)
	}
	if f := s.FrequentWords(1); len(f) != 1 || f[0].Word != "pear" {
		t.Fatalf("frequent = %+v", f)
	}
	if r := s.RandomWords(10); len(r) != 2 {
		t.Fatalf("random of 2 = %+v", r)
	}
	if r := s.RandomWords(1); len(r) != 1 {
		t.Fatalf("random 1 = %+v", r)
	}
	if changes != 3 {
		t.Fatalf("changes = %d", changes)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Words(); len(got) != 2 || got[0].Word != "apple" || got[1].Word != "pear" {
		t.Fatalf("reopened = %+v", got)
	}
	if err := s2.DeleteWord("apple"); err != nil {
		t.Fatal(err)
	}
	if s2.IsCollected("apple") || s2.CountWords() != 1 {
		t.Fatal("apple still collected")
	}
}

func TestVocabularyCSV(t *testing.T) {
	if VocabularyCSV(nil) != "" {
		t.Fatal("no words should give no file")
	}
	got := VocabularyCSV([]VocabularyItem{
		{Word: "apple", ReviewCount: 2, Description: "n. 苹果", UpdatedAt: "1700000000500", CreatedAt: "1700000000000"},
	})
	want := "word,reviewCount,description,updatedAt,createdAt,\r\n" +
		"\"apple\",\"2\",\"n. 苹果\",\t1700000000500,\"1700000000000\",\r\n"
	if got != want {
		t.Fatalf("csv =\n%q\nwant\n%q", got, want)
	}
}

// Ported from src/common/export-csv.spec.ts.
func TestVocabularyCSVEscapesQuotes(t *testing.T) {
	got := VocabularyCSV([]VocabularyItem{{Word: `say "foo"`, ReviewCount: 1, Description: `a "b" c`, UpdatedAt: "1", CreatedAt: "1"}})
	if !strings.Contains(got, `"say ""foo""","1","a ""b"" c",`) {
		t.Fatalf("csv %q", got)
	}
	if strings.Contains(got, "ufeff") || strings.HasPrefix(got, "\ufeff") {
		t.Fatalf("csv starts with a byte order mark or its name: %q", got)
	}
}

func TestImportTauriVocabulary(t *testing.T) {
	s, path := open(t)
	if err := s.PutWord(VocabularyItem{Word: "kept", ReviewCount: 9, Description: "mine"}); err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(filepath.Dir(path), TauriExportFile)
	const sample = `{"version":1,"exportedAt":1700000000000,"actions":[],"history":[],
"vocabulary":[
 {"word":"kept","reviewCount":1,"description":"theirs","updatedAt":"1","createdAt":"1"},
 {"word":"serendipity","reviewCount":"4","description":"n. 意外发现","updatedAt":1690000000300,"createdAt":"1690000000000"},
 {"word":"  ","reviewCount":1}
]}`
	if err := os.WriteFile(export, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ImportTauri(export); !ok || err != nil {
		t.Fatalf("import: %v %v", ok, err)
	}
	words := s.Words()
	if len(words) != 2 {
		t.Fatalf("words = %+v", words)
	}
	if words[0].Description != "mine" || words[0].ReviewCount != 9 {
		t.Fatalf("existing word replaced: %+v", words[0])
	}
	w := words[1]
	if w.Word != "serendipity" || w.ReviewCount != 4 || w.UpdatedAt != "1690000000300" || w.CreatedAt != "1690000000000" {
		t.Fatalf("imported = %+v", w)
	}
	// The same export is imported once.
	if ok, _ := s.ImportTauri(export); ok {
		t.Fatal("imported twice")
	}
}
