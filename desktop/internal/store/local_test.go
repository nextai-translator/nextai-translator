package store

import (
	"path/filepath"
	"testing"
)

func TestLocalItemsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetItem("promotion:a:showed", "true"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItem("promotion:b:showed", "true"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveItem("promotion:b:showed"); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.GetItem("promotion:a:showed"); got != "true" {
		t.Fatalf("a: %q", got)
	}
	if got := s.GetItem("promotion:b:showed"); got != "" {
		t.Fatalf("b: %q", got)
	}
}
