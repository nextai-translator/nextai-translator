package gui

import (
	"container/list"
	"strconv"
	"strings"

	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
)

// resultCache keeps the latest translations, as the Tauri translator's
// LRUCache of 500 entries, so that asking again for one already made shows
// it at once.
type resultCache[V any] struct {
	max   int
	order *list.List // most recent first, of *cacheEntry[V]
	items map[string]*list.Element
}

type cacheEntry[V any] struct {
	key   string
	value V
}

func newResultCache[V any](max int) *resultCache[V] {
	return &resultCache[V]{max: max, order: list.New(), items: map[string]*list.Element{}}
}

func (c *resultCache[V]) get(key string) (V, bool) {
	el, ok := c.items[key]
	if !ok {
		var zero V
		return zero, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*cacheEntry[V]).value, true
}

func (c *resultCache[V]) put(key string, value V) {
	if el, ok := c.items[key]; ok {
		el.Value.(*cacheEntry[V]).value = value
		c.order.MoveToFront(el)
		return
	}
	c.items[key] = c.order.PushFront(&cacheEntry[V]{key, value})
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.items, last.Value.(*cacheEntry[V]).key)
	}
}

func (c *resultCache[V]) len() int { return c.order.Len() }

// cacheKey is the Tauri translator's: what makes a translation differ,
// down to the retry count that forces a fresh one.
func cacheKey(provider, model string, act store.Action, src, tgt, text, selectedWord string, retry int) string {
	return strings.Join([]string{"translate", provider, model, strconv.FormatInt(act.ID, 10), act.RolePrompt,
		act.CommandPrompt, act.OutputRenderingFormat, src, tgt, text, selectedWord, strconv.Itoa(retry)}, ":")
}

// navEntry is a translation the translator showed, for going back to it.
type navEntry struct {
	text, translated string
	wordMode         bool
	source, target   string
	actionID         int64
	actionMode       string
	provider, model  string
	// pickSource and pickTarget are the selects' values, "" for Auto,
	// which going back to the entry puts back.
	pickSource, pickTarget string
}

// sameView reports whether e shows what v does, whatever its result.
func (e navEntry) sameView(v navEntry) bool {
	return e.text == v.text && e.source == v.source && e.target == v.target &&
		e.actionID == v.actionID && e.actionMode == v.actionMode
}

// maxNav bounds the translator's back and forward history.
const maxNav = 50

// navStack is the browser-like history of the translator's views: a new
// translation of another view drops what was ahead and goes on top, and
// back and forward step through it.
type navStack struct {
	entries []navEntry
	index   int // the current entry, -1 for none
}

func newNavStack() navStack { return navStack{index: -1} }

// visit records that the translator started on view v; it reports whether
// v became a new entry.
func (n *navStack) visit(v navEntry) bool {
	if n.index >= 0 && n.index < len(n.entries) && n.entries[n.index].sameView(v) {
		return false
	}
	n.entries = append(n.entries[:n.index+1], v)
	n.entries[len(n.entries)-1].translated, n.entries[len(n.entries)-1].wordMode = "", false
	if len(n.entries) > maxNav {
		n.entries = n.entries[len(n.entries)-maxNav:]
	}
	n.index = len(n.entries) - 1
	return true
}

// settle keeps the result of view v on its entry, when it is the current.
func (n *navStack) settle(v navEntry, translated string, wordMode bool) {
	if n.index < 0 || n.index >= len(n.entries) || !n.entries[n.index].sameView(v) {
		return
	}
	n.entries[n.index].translated, n.entries[n.index].wordMode = translated, wordMode
}

func (n *navStack) canBack() bool    { return n.index > 0 }
func (n *navStack) canForward() bool { return n.index < len(n.entries)-1 }

// step moves by d entries and returns the one it lands on.
func (n *navStack) step(d int) (navEntry, bool) {
	i := n.index + d
	if i < 0 || i >= len(n.entries) {
		return navEntry{}, false
	}
	n.index = i
	return n.entries[i], true
}
