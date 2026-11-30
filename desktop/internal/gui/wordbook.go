package gui

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
	"github.com/nextai-translator/nextai-translator/desktop/internal/translate"
)

// The word book is the Tauri translator's Vocabulary modal: the words
// collected, ten at random, with their entries, and the Big Bang, an
// article written from the words reviewed most.

// The Tauri modal's sizes: the words shown at a time, and those an
// article is written from.
const (
	vocabRandomSize = 10
	vocabMaxWords   = 50
)

// articleOptions are the Tauri modal's kinds of article, with the prompt
// of each.
var articleOptions = []struct{ id, prompt, label string }{
	{"story", "an insteresting story", "An insteresting story"},
	{"newsletter", "a political newsletter", "A political newsletter"},
	{"sports", "a sports bulletin", "A sports bulletin"},
	{"lyric", "a catchy lyric", "A catchy lyric"},
	{"poem", "a smooth poem", "A smooth poem"},
}

// articleChunk is a piece of the article as it came; a chunk that is one
// of the words it was written from shows in bold red.
type articleChunk struct {
	text string
	used bool
}

// vocabState is the word book's modal.
type vocabState struct {
	kind        string // "", "vocabulary" or "article"
	words       []store.VocabularyItem
	selected    string // the word whose entry shows
	articleType string
	writing     bool
	article     []articleChunk
	used        []string
	cancel      context.CancelFunc
	gen         int
}

func (v *vocabState) close() {
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
	v.gen++
	v.kind, v.writing = "", false
}

// articleText is the article written so far.
func (v *vocabState) articleText() string {
	var b strings.Builder
	for _, ch := range v.article {
		b.WriteString(ch.text)
	}
	return b.String()
}

// usedWord reports whether chunk is one of the words, as the Tauri
// modal's check of each message.
func usedWord(used []string, chunk string) bool {
	c := strings.ToLower(strings.TrimSpace(chunk))
	for _, w := range used {
		if strings.ToLower(strings.TrimSpace(w)) == c {
			return true
		}
	}
	return false
}

// openVocab shows the modal of kind.
func (a *App) openVocab(kind string) {
	v := &a.tr.vocab
	v.close()
	v.kind, v.selected, v.article, v.used = kind, "", nil, nil
	if v.articleType == "" {
		v.articleType = articleOptions[0].id
	}
	v.words = a.Store.RandomWords(vocabRandomSize)
	// As the Vocabulary modal, each time it opens.
	a.track("screen_view", map[string]any{"name": "Vocabulary"})
}

// generateArticle writes an article of the kind chosen from the words
// reviewed most.
func (a *App) generateArticle() {
	v := &a.tr.vocab
	prompt := ""
	for _, o := range articleOptions {
		if o.id == v.articleType {
			prompt = o.prompt
		}
	}
	if prompt == "" {
		a.toast(T("No article type selected"), "😰", 3*time.Second)
		return
	}
	if v.cancel != nil {
		v.cancel()
	}
	v.gen++
	gen := v.gen
	var words []string
	for _, w := range a.Store.FrequentWords(vocabMaxWords) {
		words = append(words, w.Word)
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel, v.writing, v.article, v.used = cancel, true, nil, words
	s := a.Settings.Get()
	client := a.httpClient(s)
	run := a.Run
	go func() {
		defer cancel()
		_, err := run(ctx, translate.Query{Text: strings.Join(words, ","), ArticlePrompt: prompt}, s, client, func(t string) {
			if t == "" {
				return
			}
			a.post(func() {
				if gen == v.gen {
					v.article = append(v.article, articleChunk{t, usedWord(v.used, t)})
				}
			})
		})
		canceled := ctx.Err() != nil
		a.post(func() {
			if gen != v.gen {
				return
			}
			v.writing, v.cancel = false, nil
			if err != nil && !canceled {
				a.toast(err.Error(), "😰", 3*time.Second)
			}
		})
	}()
}

// insertArticle puts the article in the editor, its words highlighted,
// for the translate action.
func (a *App) insertArticle() {
	v := &a.tr.vocab
	text, used := v.articleText(), append([]string(nil), v.used...)
	v.close()
	a.Stop()
	a.tr.input, a.tr.highlight, a.tr.selectedWord = text, used, ""
	if act, ok := a.Store.ActionByMode(store.ModeTranslate); ok {
		a.tr.actionID = act.ID
	}
	a.tr.focusEditor = true
}

// csvName is the Tauri app's name of the exported word book.
func csvName(now time.Time) string {
	return "nextai-translator-collection-" + strconv.FormatInt(now.UnixMilli(), 10) + ".csv"
}

// exportVocabulary writes the word book to a CSV file on the desktop, as
// the Tauri translator's onCsvExport.
func (a *App) exportVocabulary() {
	words := a.Store.Words()
	if len(words) == 0 {
		return
	}
	go func() {
		dir, err := mygo.App.Path(mygo.PathDesktop)
		if err == nil {
			err = os.MkdirAll(dir, 0o755)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, csvName(time.Now())), []byte(store.VocabularyCSV(words)), 0o644)
		}
		a.post(func() {
			if err != nil {
				a.toast(err.Error(), "❌", 3*time.Second)
				return
			}
			a.toast(T("CSV file saved on Desktop"), "👏", 5*time.Second)
		})
	}()
}

// vocabActionButton is the modal's actionButton: an icon padded 6 on a
// rounded hover.
func vocabActionButton(c *ui.Context, p palette, key string, icon *ui.SVG, size float32, label string, side tipSide) ui.Element {
	b := ui.Row(c.Key(key)).Padding(6).Radius(8).Center().Cursor(ui.CursorPointer).
		Role(ui.RoleButton).Label(label)
	bwTip(c, p, b, label, side)
	actionMotion(b, p)
	b.Children(func() { ui.Icon(c, icon).Size(size, size) })
	return b
}

// vocabModal draws the modal over the translator: Base Web's, sized by the
// Vocabulary container, at least 600 by 480.
func (a *App) vocabModal(c *ui.Context, p palette) {
	v := &a.tr.vocab
	open := v.kind != ""
	modalLayer(c, p, "vocab", &open, func(maxWidth float32) ui.Element {
		box := ui.Column(c.Key("vocab")).Margin(16, 0).MinWidth(600).MaxWidth(max(600, maxWidth)).MinHeight(480).
			Padding(14).Radius(16).Background(p.bg).
			Shadow(0, 8, 32, 0, ui.RGBA(0, 0, 0, .12)).Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, .06)).
			Role(ui.RoleDialog).FontSize(16)
		if bodyFont != "" {
			box.Font(bodyFont)
		}
		box.Children(func() { a.vocabContent(c, p) })
		return box
	})
	if !open && v.kind != "" {
		v.close()
	}
}

func (a *App) vocabContent(c *ui.Context, p palette) {
	v := &a.tr.vocab
	head := p.text
	if p.dark {
		head = p.secondary
	}
	title := T("vocabulary")
	if v.kind == "article" {
		title = T("generate article")
	}
	ui.Row(c).AlignItems(ui.Center).TextColor(head).Children(func() {
		ui.Text(c, title).FontWeight(600).SingleLine()
		ui.Spacer(c)
		// The 13px icon sits on the baseline of a 16px line, 2 in: the
		// button is 27.2 tall, which the row takes.
		cb := ui.Row(c.Key("vocab-close")).Padding(7.4, 2, 6.8, 2).Radius(8).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(T("Close"))
		// closeBtn: .8 and 1.1 under the pointer, .6 and .9 pressed.
		scale, opacity := float32(1), float32(1)
		if cb.Hovered() {
			scale, opacity = 1.1, .8
		}
		if cb.Pressed() {
			scale, opacity = .9, .6
		}
		ease := ui.Animation{Duration: 200 * time.Millisecond, Ease: wiFadeEase}
		scale = cb.AnimateTo("scale", scale, ease)
		cb.Scale(scale, scale).Opacity(cb.AnimateTo("opacity", opacity, ease))
		cb.Children(func() { ui.Icon(c, riAiOutlineCloseCircle).Size(13, 13) })
		if cb.Clicked() {
			v.close()
		}
	})
	list := ui.Row(c.Key("vocab-list")).Gap(8).Wrap().Padding(18, 0).BorderWidth(0, 0, 1, 0).BorderColor(ui.RGBA(0, 0, 0, .06))
	list.Children(func() {
		if v.kind == "vocabulary" {
			if a.Store.CountWords() == 0 {
				ui.Text(c, T("no words")).SingleLine()
			}
			for _, it := range v.words {
				b := miniButton(c, p, "word-"+it.Word, nil, it.Word)
				if it.Word != v.selected {
					b.Background(p.secondaryBtn).TextColor(p.text)
				}
				if b.Clicked() {
					v.selected = it.Word
				}
			}
		} else {
			ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
				ids, labels := []string{}, []string{}
				for _, o := range articleOptions {
					ids, labels = append(ids, o.id), append(labels, T(o.label))
				}
				// Base Web's controls set their own family, system-ui.
				sb := ui.Box(c).Grow(1)
				if uiFont != "" {
					sb.Font(uiFont)
				}
				sb.Children(func() {
					// Searchable, but a mini one's value is 12 in.
					if formSelectLook(c, p, "article-type", &v.articleType, ids, labels, nil, selectLook{height: 32, fontSize: 12}) {
						if v.cancel != nil {
							v.cancel()
						}
						v.gen++
						v.writing, v.article = false, nil
					}
				})
				// An actionButton around a mini secondary Button.
				bb := ui.Row(c.Key("big-bang")).Padding(6).Radius(8).Center().Cursor(ui.CursorPointer).
					Role(ui.RoleButton).Label("Big Bang")
				bwTip(c, p, bb, "Big Bang", tipBottom)
				actionMotion(bb, p)
				// The button inside takes the focus, its click the wrapper's.
				pressed := false
				bb.Children(func() {
					in := ui.Row(c.Key("big-bang-button")).Padding(6, 8).Radius(4).Center().Background(p.secondaryBtn).Focusable()
					if bb.Hovered() {
						in.Background(secondaryHover(p))
					}
					in.Children(func() { ui.Image(c, riFcIdea).Size(20, 20) })
					pressed = in.Clicked()
				})
				if bb.Clicked() || pressed {
					a.generateArticle()
				}
			})
		}
		if v.kind == "vocabulary" {
			dice := ui.Row(c.Key("dice")).Absolute().Bottom(0).Left(0).Right(0).Justify(ui.Center).Translate(0, 14.4)
			dice.Children(func() {
				// The 20px icon sits on the baseline of a 10px line: 28.8
				// tall, half of it under the list.
				d := ui.Row(c.Key("dice-btn")).Padding(3, 14, 5.8, 14).Radius(12).Background(p.bg).
					Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, .06)).Shadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, .03)).
					// The browser's black, as the layer is outside the themed page,
					// so the dice is black in the dark theme too.
					TextColor(ui.RGB(0, 0, 0))
				bwTip(c, p, d, T("Random Change"), tipBottom)
				d.Children(func() {
					// diceIcon, which takes the click: 1.15 and turned 15
					// degrees under the pointer, .9 and .6 pressed.
					ic := ui.Box(c.Key("dice-icon")).Size(20, 20).Cursor(ui.CursorPointer).
						Role(ui.RoleButton).Label(T("Random Change"))
					scale, turn, opacity := float32(1), float32(0), float32(1)
					if ic.Hovered() {
						scale, turn = 1.15, 15
					}
					if ic.Pressed() {
						scale, turn, opacity = .9, 0, .6
					}
					ease := ui.Animation{Duration: 200 * time.Millisecond, Ease: wiFadeEase}
					scale = ic.AnimateTo("scale", scale, ease)
					ic.Transform(ui.Rotation(ic.AnimateTo("turn", turn, ease))).Scale(scale, scale).
						Opacity(ic.AnimateTo("opacity", opacity, ease))
					ic.Children(func() { ui.Icon(c, riFaDice).Size(20, 20) })
					if ic.Clicked() {
						v.selected = ""
						v.words = a.Store.RandomWords(vocabRandomSize)
					}
				})
			})
		}
		if v.kind == "article" && v.writing {
			ui.Row(c.Key("writing")).Absolute().Bottom(0).Left(0).Right(0).Justify(ui.Center).Translate(0, 11).Children(func() {
				ui.Row(c).Padding(4, 16).Gap(6).Radius(12).Background(p.pill).AlignItems(ui.Center).TextColor(p.secondary).Children(func() {
					ui.Text(c, T("is writing")).FontSize(10).FontWeight(500).LetterSpacing(.3).SingleLine()
					// The pen, 3 to the right in a box 10 wide, moves 3 to
					// the left and back, 1.3s a cycle, CSS's ease each way.
					pen := ui.Box(c.Key("pen")).Margin(0, 0, 0, 3).Width(10)
					x := float32(0)
					if !c.Preferences().ReduceMotion {
						x = -3 * cssEase(pingPong(pen.Loop("pen", 1300*time.Millisecond, ui.Linear)))
					}
					pen.Children(func() {
						ui.Text(c, "✍️").FontSize(10).FontWeight(500).LetterSpacing(.3).SingleLine().Translate(x, 0)
					})
				})
			})
		}
	})
	body := p.text
	if p.dark {
		body = p.secondary
	}
	ui.Column(c.Key("vocab-display")).Children(func() {
		if v.kind == "vocabulary" {
			ui.Column(c).Padding(16, 10, 10, 10).TextColor(body).Children(func() { a.vocabEntry(c, p) })
			return
		}
		ui.Column(c).Margin(16, 0, 0, 0).Padding(16, 10, 10, 10).TextColor(body).Selectable().Children(func() {
			var spans []ui.Span
			for _, ch := range v.article {
				sp := ui.Span{Text: ch.text}
				if ch.used {
					sp.Weight, sp.Color = 700, ui.RGB(255, 68, 0)
				}
				spans = append(spans, sp)
			}
			if len(spans) > 0 {
				ui.RichText(c, spans...).Wrap()
			}
		})
	})
	if v.kind == "article" && !v.writing && len(v.article) > 0 {
		ui.Row(c).Margin(10, 0, 0, 0).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			// Base Web's auto placement, which takes the left here.
			if vocabActionButton(c, p, "article-insert", riRiPictureInPictureExitLine, 13, T("insert to editor"), tipLeft).Clicked() {
				a.insertArticle()
			}
			if vocabActionButton(c, p, "article-copy", riRxCopy, 13, T("Copy to clipboard"), tipLeft).Clicked() {
				c.WriteClipboardThen(v.articleText(), func(err error) {
					if err == nil {
						a.toast(T("Copy to clipboard"), "👏", 3*time.Second)
					}
				})
			}
		})
	}
}

// vocabEntry shows the word chosen: its speaker and star, its entry, and
// its reviews.
func (a *App) vocabEntry(c *ui.Context, p palette) {
	v := &a.tr.vocab
	if v.selected == "" {
		return
	}
	it, collected := a.Store.Word(v.selected)
	if !collected {
		for _, w := range v.words {
			if w.Word == v.selected {
				it = w
			}
		}
	}
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Text(c, it.Word).SingleLine()
		// The speaker is in an actionButton here, not a round one.
		sb := ui.Row(c.Key("speak-vocab")).Padding(6).Radius(8).Center().Cursor(ui.CursorPointer).
			Role(ui.RoleButton).Label(T("Speak"))
		bwTip(c, p, sb, T("Speak"), tipBottom)
		actionMotion(sb, p)
		sb.Children(func() { ui.Box(c).Size(15, 15).Center().Children(func() { a.speakerIcon(c, "vocab", 15) }) })
		if sb.Clicked() {
			a.speakWords("vocab", it.Word, "en", a.Settings.Get(), nil)
		}
		label, icon := T("Add to collection"), riMdOutlineGrade
		if collected {
			label, icon = T("Remove from collection"), riMdGrade
		}
		if vocabActionButton(c, p, "vocab-star", icon, 15, label, tipRight).Clicked() {
			if collected {
				_ = a.Store.DeleteWord(it.Word)
			} else {
				_ = a.Store.PutWord(it)
			}
		}
	})
	for i, line := range strings.Split(it.Description, "\n") {
		ui.Text(c.Key(i), line).Wrap().Selectable().MarginY(16)
	}
	// Each line is a <p> in a flex column: 16 above and below, uncollapsed.
	if it.ReviewCount != 0 {
		ui.Text(c, "["+T("review count")+"] "+strconv.Itoa(it.ReviewCount)).Wrap().MarginY(16)
	}
	if ms, err := strconv.ParseInt(it.UpdatedAt, 10, 64); err == nil && it.UpdatedAt != "" {
		ui.Text(c, "["+T("last review")+"] "+time.UnixMilli(ms).Format("2006-01-02 15:04:05")).Wrap().MarginY(16)
	}
}

// pingPong maps a loop's progress, 0 to 1, to there and back: 0 to 1 by
// the middle, and back to 0 at the end.
func pingPong(t float32) float32 {
	if t < .5 {
		return t * 2
	}
	return 2 - t*2
}
