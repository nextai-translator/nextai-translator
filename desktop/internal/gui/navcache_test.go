package gui

import (
	"strconv"
	"testing"

	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

func TestResultCache(t *testing.T) {
	c := newResultCache[string](2)
	c.put("a", "1")
	c.put("b", "2")
	if v, ok := c.get("a"); !ok || v != "1" {
		t.Fatalf("a = %q %v", v, ok)
	}
	// a was used last, so b goes.
	c.put("c", "3")
	if _, ok := c.get("b"); ok {
		t.Fatal("b kept past the limit")
	}
	if _, ok := c.get("a"); !ok {
		t.Fatal("a evicted although used")
	}
	c.put("a", "1b")
	if v, _ := c.get("a"); v != "1b" || c.len() != 2 {
		t.Fatalf("a = %q, len %d", v, c.len())
	}
}

func TestCacheKey(t *testing.T) {
	act := store.Action{ID: 3, RolePrompt: "r", CommandPrompt: "c", OutputRenderingFormat: "markdown"}
	k := cacheKey("OpenAI", "gpt-4o", act, "en", "zh-Hans", "hi", "", 0)
	if k != "translate:OpenAI:gpt-4o:3:r:c:markdown:en:zh-Hans:hi::0" {
		t.Fatalf("key = %q", k)
	}
	if k == cacheKey("OpenAI", "gpt-4o", act, "en", "zh-Hans", "hi", "", 1) {
		t.Fatal("a retry has the same key")
	}
	if k == cacheKey("OpenAI", "gpt-4o", act, "en", "zh-Hans", "hi", "hi", 0) {
		t.Fatal("a selected word has the same key")
	}
}

func TestNavStack(t *testing.T) {
	n := newNavStack()
	if n.canBack() || n.canForward() {
		t.Fatal("empty stack can move")
	}
	v := func(s string) navEntry { return navEntry{text: s, source: "en", target: "zh-Hans", actionID: 1} }
	if !n.visit(v("a")) || n.visit(v("a")) {
		t.Fatal("visit of the same view should not push twice")
	}
	n.settle(v("a"), "A", true)
	n.visit(v("b"))
	n.settle(v("a"), "wrong", false) // not the current entry
	n.visit(v("c"))
	if !n.canBack() || n.canForward() {
		t.Fatal("at the top")
	}
	e, ok := n.step(-2)
	if !ok || e.text != "a" || e.translated != "A" || !e.wordMode {
		t.Fatalf("back to a = %+v %v", e, ok)
	}
	if _, ok := n.step(-1); ok {
		t.Fatal("stepped before the first")
	}
	if !n.canForward() {
		t.Fatal("cannot go forward")
	}
	// A new view drops what was ahead.
	n.visit(v("d"))
	if n.canForward() || len(n.entries) != 2 || n.entries[1].text != "d" {
		t.Fatalf("entries = %+v", n.entries)
	}
	for i := range maxNav + 10 {
		n.visit(v(strconv.Itoa(i)))
	}
	if len(n.entries) != maxNav || n.index != maxNav-1 || n.entries[maxNav-1].text != strconv.Itoa(maxNav+9) {
		t.Fatalf("len %d index %d", len(n.entries), n.index)
	}
	// A new entry starts without a result even if the view was settled before.
	n.settle(v(strconv.Itoa(maxNav+9)), "x", false)
	n.step(-1)
	n.visit(v("new"))
	if n.entries[n.index].translated != "" {
		t.Fatal("new entry carries a result")
	}
}
