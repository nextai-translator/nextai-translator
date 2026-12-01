package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The hover card is the Tauri translator's WordHoverCard: an English word
// of the translation shows its dictionary entry in a card after the
// pointer rests on it, and a click on it looks it up in the translator.

// wordMeaning and wordPreview are the Tauri app's WordLookupMeaning and
// WordLookupPreview (src/common/services/wordLookup.ts).
type wordMeaning struct {
	partOfSpeech, definition, example string
}

type wordPreview struct {
	word, phonetic, sourceURL string
	meanings                  []wordMeaning
}

// dictionaryURL is the Free Dictionary API's entry of a word.
const dictionaryURL = "https://api.dictionaryapi.dev/api/v2/entries/en/"

// parseDictionary is the Tauri app's parseDictionaryResponse: the first
// two meanings of the first entry that have a definition, each with the
// first example any of its definitions gives; nil when there is none.
func parseDictionary(body []byte, fallback string) *wordPreview {
	var entries []struct {
		Word      *string `json:"word"`
		Phonetic  *string `json:"phonetic"`
		Phonetics []struct {
			Text string `json:"text"`
		} `json:"phonetics"`
		Meanings []struct {
			PartOfSpeech string `json:"partOfSpeech"`
			Definitions  []struct {
				Definition string `json:"definition"`
				Example    string `json:"example"`
			} `json:"definitions"`
		} `json:"meanings"`
		SourceURLs []string `json:"sourceUrls"`
	}
	if json.Unmarshal(body, &entries) != nil || len(entries) == 0 {
		return nil
	}
	e := entries[0]
	var meanings []wordMeaning
	for _, m := range e.Meanings {
		def, ex := "", ""
		for _, d := range m.Definitions {
			if def == "" && d.Definition != "" {
				def = d.Definition
			}
			if ex == "" && d.Example != "" {
				ex = d.Example
			}
		}
		if def == "" {
			continue
		}
		meanings = append(meanings, wordMeaning{m.PartOfSpeech, def, ex})
		if len(meanings) == 2 {
			break
		}
	}
	if len(meanings) == 0 {
		return nil
	}
	p := &wordPreview{word: fallback, meanings: meanings}
	if e.Word != nil {
		p.word = *e.Word
	}
	if e.Phonetic != nil {
		p.phonetic = *e.Phonetic
	} else {
		for _, ph := range e.Phonetics {
			if ph.Text != "" {
				p.phonetic = ph.Text
				break
			}
		}
	}
	if len(e.SourceURLs) > 0 {
		p.sourceURL = e.SourceURLs[0]
	}
	return p
}

// lookupWord is the Tauri app's lookupEnglishWord, without its cache,
// which wordCardState keeps: a word the dictionary lacks is nil.
func lookupWord(ctx context.Context, client *http.Client, base, word string) (*wordPreview, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+url.PathEscape(strings.ToLower(word)), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("Dictionary lookup failed with status %d", resp.StatusCode)
	}
	var b strings.Builder
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
		if b.Len() > 4<<20 {
			break
		}
	}
	return parseDictionary([]byte(b.String()), word), nil
}

// The card's timing, as the Tauri card's timers.
const (
	wordCardShowDelay = 220 * time.Millisecond
	wordCardHideDelay = 130 * time.Millisecond
)

// wordLookupResult is a word's entry, once looked up: done is false while
// it is.
type wordLookupResult struct {
	done    bool
	failed  bool
	preview *wordPreview
}

// wordCardState is the hover card's: the word the pointer rests on, the
// word whose card shows and the entries looked up.
type wordCardState struct {
	// hoverKey and hoverWord are the word under the pointer this frame,
	// and anchor its element; the line renderer sets them.
	hoverKey, hoverWord string
	prevHoverKey        string // the word under the pointer the last frame
	anchor              ui.Element
	hasAnchor           bool
	// hoverAnchor is the element of the word under the pointer: the
	// card's anchor in the frame that shows it, before its word has been
	// drawn as the card's.
	hoverAnchor    ui.Element
	hasHoverAnchor bool

	pendingKey   string // the word waiting for its card
	pendingSince time.Time

	key, word   string // the card's word, "" for none
	cardHovered bool
	leftAt      time.Time // when neither the word nor the card had the pointer

	cache map[string]wordLookupResult
	// dictionaryURL is the dictionary; tests replace it.
	dictionaryURL string
}

// beginFrame forgets the last frame's hover.
func (st *wordCardState) beginFrame() {
	st.prevHoverKey = st.hoverKey
	st.hoverKey, st.hoverWord, st.hasAnchor, st.hasHoverAnchor = "", "", false, false
}

func (st *wordCardState) hide() {
	st.key, st.word, st.pendingKey, st.cardHovered = "", "", "", false
	st.leftAt = time.Time{}
}

// step moves the card on at now, as the Tauri card's show and hide
// timers: it returns how long until it should be looked at again, 0 for
// no need.
func (st *wordCardState) step(now time.Time, enabled bool) time.Duration {
	if !enabled {
		st.hide()
		return 0
	}
	var wait time.Duration
	later := func(d time.Duration) {
		if d > 0 && (wait == 0 || d < wait) {
			wait = d
		}
	}
	switch {
	case st.hoverKey == "":
		st.pendingKey = ""
	case st.hoverKey == st.key:
		st.pendingKey = ""
	case st.pendingKey != st.hoverKey:
		st.pendingKey, st.pendingSince = st.hoverKey, now
		later(wordCardShowDelay)
	default:
		if left := wordCardShowDelay - now.Sub(st.pendingSince); left > 0 {
			later(left)
		} else {
			st.key, st.word, st.pendingKey, st.cardHovered = st.hoverKey, st.hoverWord, "", false
			st.leftAt = time.Time{}
		}
	}
	if st.key != "" {
		if st.hoverKey == st.key || st.cardHovered {
			st.leftAt = time.Time{}
		} else {
			if st.leftAt.IsZero() {
				st.leftAt = now
			}
			if left := wordCardHideDelay - now.Sub(st.leftAt); left > 0 {
				later(left)
			} else {
				st.hide()
			}
		}
	}
	return wait
}

// lookup returns the entry of word, looking it up the first time.
func (a *App) lookup(word string) wordLookupResult {
	st := &a.tr.card
	k := strings.ToLower(word)
	if st.cache == nil {
		st.cache = map[string]wordLookupResult{}
	}
	if r, ok := st.cache[k]; ok {
		return r
	}
	st.cache[k] = wordLookupResult{}
	base := st.dictionaryURL
	if base == "" {
		base = dictionaryURL
	}
	client := a.httpClient(a.Settings.Get())
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		p, err := lookupWord(ctx, client, base, word)
		a.post(func() {
			if err != nil {
				// A failed lookup is tried again when the card shows next.
				st.cache[k] = wordLookupResult{done: true, failed: true}
				return
			}
			st.cache[k] = wordLookupResult{done: true, preview: p}
		})
	}()
	return st.cache[k]
}

// openWordDetails looks the word up in the translator, as the Tauri
// translator's handleOpenWordDetails.
func (a *App) openWordDetails(word string) {
	a.tr.card.hide()
	if act, ok := a.Store.ActionByMode("translate"); ok {
		a.tr.actionID = act.ID
	}
	a.tr.selectedWord, a.tr.highlight, a.tr.showWordbook = "", nil, false
	a.tr.vocab.close()
	a.SetInput(word, true)
}

// accent is Base Web's accent, lighter in the dark.
func accent(p palette) ui.Color {
	if p.dark {
		return ui.RGB(160, 191, 248)
	}
	return ui.RGB(39, 110, 241)
}

// hoverWord draws a word of the translation the card explains, lit while
// the pointer is on it.
func (a *App) hoverWord(c *ui.Context, p palette, key, word string, base ui.Span) {
	st := &a.tr.card
	sp := base
	sp.Text, sp.Radius = word, 3
	lit := st.prevHoverKey == key
	if lit {
		sp.Background = ui.RGBA(39, 110, 241, .09)
		sp.DecorationColor = ui.RGBA(39, 110, 241, .55)
		if p.dark {
			sp.Background, sp.DecorationColor = ui.RGBA(76, 132, 255, .16), ui.RGBA(160, 191, 248, .7)
		}
		sp.DottedUnderline, sp.DecorationThickness, sp.UnderlineOffset = true, 1, 3
	}
	el := ui.RichText(c.Key(key), sp).Cursor(ui.CursorPointer).Role(ui.RoleLink).Label(word)
	hovered := el.Hovered()
	if hovered {
		st.hoverKey, st.hoverWord = key, word
		st.hoverAnchor, st.hasHoverAnchor = el, true
	}
	if hovered != lit {
		// The span's look follows the hover in the next frame.
		c.After(time.Millisecond)
	}
	if st.key == key {
		st.anchor, st.hasAnchor = el, true
	}
	if el.Clicked() {
		a.openWordDetails(word)
	}
}

// hoverText draws text with its English words explained by the card.
func (a *App) hoverText(c *ui.Context, p palette, key, text string, base ui.Span, enabled bool) {
	if !enabled {
		sp := base
		sp.Text = text
		ui.RichText(c.Key(key), sp)
		return
	}
	for i, part := range splitWords(text) {
		if !part.word {
			sp := base
			sp.Text = part.text
			ui.RichText(c.Key(fmt.Sprint(key, "-", i)), sp)
			continue
		}
		a.hoverWord(c, p, fmt.Sprint(key, "-", i), part.text, base)
	}
}

// wordCard steps the card and draws it, above the window.
func (a *App) wordCard(c *ui.Context, p palette, enabled bool) {
	st := &a.tr.card
	if wait := st.step(c.Now(), enabled); wait > 0 {
		c.After(wait)
	}
	if st.key == "" {
		return
	}
	if !st.hasAnchor && st.hasHoverAnchor && st.hoverKey == st.key {
		// The card shows this frame, on the word under the pointer.
		st.anchor, st.hasAnchor = st.hoverAnchor, true
	}
	if !st.hasAnchor {
		st.hide()
		return
	}
	word := st.word
	res := a.lookup(word)
	if res.done && res.failed {
		// Keep the failure for this card only.
		defer delete(st.cache, strings.ToLower(word))
	}
	bg, border := ui.RGBA(255, 255, 255, .97), ui.RGBA(15, 23, 42, .08)
	sh1, sh2 := ui.RGBA(15, 23, 42, .12), ui.RGBA(15, 23, 42, .06)
	sep, hover := ui.RGBA(15, 23, 42, .065), ui.RGBA(15, 23, 42, .06)
	if p.dark {
		bg, border = ui.RGBA(36, 36, 38, .96), ui.RGBA(255, 255, 255, .09)
		sh1, sh2 = ui.RGBA(0, 0, 0, .32), ui.RGBA(0, 0, 0, .2)
		sep, hover = ui.RGBA(255, 255, 255, .07), ui.RGBA(255, 255, 255, .08)
	}
	ease := ui.CubicBezier(.23, 1, .32, 1)
	// Transitions keep to the fade when the system asks for less motion.
	enter := &ui.Motion{Y: -4, Scale: .975, Flip: true}
	anchor := st.anchor
	ui.Overlay(c, func() {
		card := ui.Column(c.Key("word-card:"+st.key)).Width(320).Padding(14).Radius(12).
			Background(bg).Border(1, border).Shadow(0, 8, 24, 0, sh1).Shadow(0, 1, 3, 0, sh2).
			TextColor(p.text).FontSize(13).LineHeight(1.45).Selectable().Role(ui.RoleDialog).
			Label(T("Definition of {{word}}", word)).
			AttachTo(anchor, ui.AnchorBottom, ui.AnchorTop).Margin(9, 12, 9, 12).TransformOrigin(.5, 0).
			Transition(ui.ElementTransition{Duration: 180 * time.Millisecond, Ease: ease, Enter: enter, ExitDuration: -1})
		st.cardHovered = card.Hovered()
		card.Children(func() {
			title, phonetic := word, ""
			if res.preview != nil {
				title, phonetic = res.preview.word, res.preview.phonetic
			}
			ui.Row(c).Gap(9).AlignItems(ui.Center).Margin(0, 0, 10, 0).Children(func() {
				ui.Column(c).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, title).FontSize(17).FontWeight(600).LineHeight(1.2).LetterSpacing(-.17).SingleLine().Ellipsis("…")
					if phonetic != "" {
						ui.Text(c, phonetic).FontSize(12).TextColor(p.tertiary).SingleLine().Ellipsis("…")
					}
				})
				ui.Spacer(c)
				sb := ui.Row(c.Key("card-speak")).Size(28, 28).Center().Radius(8).Cursor(ui.CursorPointer).
					Role(ui.RoleButton).Label(T("Speak")).TextColor(p.secondary)
				titleTip(c, sb, T("Speak"))
				if sb.Hovered() {
					sb.Background(hover).TextColor(p.text)
				}
				sb.Children(func() {
					if a.sp.speaking == "card" {
						ui.Spinner(c).Size(15, 15)
					} else {
						ui.Icon(c, riRxSpeakerLoud).Size(15, 15)
					}
				})
				if sb.Clicked() {
					a.speak("card", word, "en", a.Settings.Get())
				}
			})
			switch {
			case !res.done:
				ui.Row(c).MinHeight(72).Center().TextColor(p.tertiary).Children(func() {
					ui.Spinner(c).Size(18, 18)
				})
			case res.preview != nil:
				ui.Column(c).Children(func() {
					for i, m := range res.preview.meanings {
						mc := ui.Column(c.Key(i))
						if i > 0 {
							mc.Margin(11, 0, 0, 0).Padding(11, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(sep)
						}
						mc.Children(func() {
							var spans []ui.Span
							if m.partOfSpeech != "" {
								spans = append(spans, ui.Span{Text: m.partOfSpeech, Size: 11, Italic: true, Weight: 500, Color: accent(p)},
									ui.Span{Text: " ", Size: 6})
							}
							spans = append(spans, ui.Span{Text: m.definition})
							ui.RichText(c, spans...).Wrap()
							if m.example != "" {
								ui.Text(c, m.example).Margin(6, 0, 0, 0).FontSize(12).Italic().TextColor(p.tertiary).Wrap()
							}
						})
					}
				})
			default:
				msg := T("No concise definition found")
				if res.failed {
					msg = T("Preview unavailable")
				}
				ui.Row(c).MinHeight(72).Center().TextColor(p.tertiary).Children(func() {
					ui.Text(c, msg).Wrap()
				})
			}
			fb := ui.Row(c.Key("card-open")).Margin(12, 0, 0, 0).Gap(4).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Role(ui.RoleButton).TextColor(accent(p))
			hot := fb.Hovered()
			fb.Children(func() {
				t := ui.Text(c, T("Open full definition")).FontSize(12).FontWeight(500).SingleLine()
				if hot {
					t.Underline().UnderlineOffset(3)
				}
				ui.Icon(c, riRxArrowRight).Size(13, 13)
			})
			if fb.Clicked() {
				a.openWordDetails(word)
			}
			if res.preview != nil && res.preview.sourceURL != "" {
				src := res.preview.sourceURL
				sl := ui.Row(c.Key("card-source")).Margin(9, 0, 0, 0).Gap(3).AlignItems(ui.Center).
					Cursor(ui.CursorPointer).Role(ui.RoleLink).TextColor(p.tertiary)
				if sl.Hovered() {
					sl.TextColor(p.secondary)
				}
				sl.Children(func() {
					ui.Text(c, T("Source: Wiktionary")).FontSize(10).SingleLine()
					ui.Icon(c, riRxExternalLink).Size(9, 9)
				})
				if sl.Clicked() {
					c.OpenURL(src)
				}
			}
		})
	})
}
