package gui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/engine"
	"github.com/nextai-translator/nextai-translator/desktop/internal/lang"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/store"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
	"github.com/nextai-translator/nextai-translator/desktop/internal/translate"
)

// maxCache is how many translations the translator keeps, as the Tauri
// translator's LRUCache.
const maxCache = 500

// cachedResult is a translation the cache keeps.
type cachedResult struct {
	text     string
	wordMode bool
}

// Translate runs the current action on the input, streaming the answer
// into the output; a run already going is stopped. A translation made
// before shows at once from the cache.
func (a *App) Translate() {
	text := a.tr.input
	if strings.TrimSpace(text) == "" {
		return
	}
	if len(a.Store.Actions()) == 0 {
		a.toast(T("No available action"), "❌", 5*time.Second)
		return
	}
	a.Stop()
	if a.tr.cache == nil {
		a.tr.cache = newResultCache[cachedResult](maxCache)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.tr.gen++
	gen := a.tr.gen
	a.tr.cancel = cancel
	a.tr.output, a.tr.err, a.tr.running, a.tr.done, a.tr.copied, a.tr.stopped = "", "", true, false, false, false
	a.tr.failWord, a.tr.notLogin, a.tr.collected, a.tr.lastSubmitted = "", false, false, text
	a.tr.showWordbook = false
	s := a.Settings.Get()
	action := a.currentAction()
	src, tgt := a.tr.source, a.tr.target
	pickSrc, pickTgt := src, tgt
	selectedWord, retry := a.tr.selectedWord, a.tr.retry
	provider, model := a.poweredBy(s)
	a.tr.ran = navEntry{text: text, actionID: action.ID, actionMode: action.Mode, provider: provider, model: model}
	client := a.httpClient(s)
	current := func() bool { return gen == a.tr.gen }
	go func() {
		defer cancel()
		if src == "" {
			src = a.Detect(ctx, client, s.LanguageDetection, text)
		}
		// A target picked holds, as Tauri's stopAutomaticallyChangeTargetLang,
		// until a translation is of the text's own language.
		if tgt == "" || action.Mode == "translate" && tgt == src {
			tgt = lang.PickAutoTarget(src, s.DefaultTargetLanguage, s.WritingTargetLanguage)
		}
		view := navEntry{text: text, source: src, target: tgt, actionID: action.ID, actionMode: action.Mode,
			provider: provider, model: model, pickSource: pickSrc, pickTarget: pickTgt}
		key := cacheKey(provider, model, action, src, tgt, text, selectedWord, retry)
		hit := make(chan cachedResult, 1)
		a.post(func() {
			if !current() {
				close(hit)
				return
			}
			a.tr.detected, a.tr.resolved = src, tgt
			if a.tr.target != "" {
				a.tr.target = tgt
			}
			a.tr.ran = view
			a.tr.nav.visit(view)
			if r, ok := a.tr.cache.get(key); ok {
				hit <- r
			}
			close(hit)
		})
		if r, ok := <-hit; ok {
			a.post(func() {
				if current() {
					a.tr.cancel = nil
					a.finishRun(view, action, s, r.text, translate.Result{Provider: provider, Model: model, WordMode: r.wordMode}, "", nil)
				}
			})
			return
		}
		// Chunks come faster than frames: hand them over in batches.
		var mu sync.Mutex
		var pending strings.Builder
		flush := func() {
			mu.Lock()
			chunk := pending.String()
			pending.Reset()
			mu.Unlock()
			if chunk != "" {
				a.post(func() {
					if current() {
						a.tr.output += chunk
					}
				})
			}
		}
		stop := make(chan struct{})
		go func() {
			t := time.NewTicker(16 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					flush()
				}
			}
		}()
		res, err := a.Run(ctx, translate.Query{Text: text, Source: src, Target: tgt, Action: action, SelectedWord: selectedWord}, s, client, func(t string) {
			mu.Lock()
			pending.WriteString(t)
			mu.Unlock()
		})
		close(stop)
		flush()
		canceled := ctx.Err() != nil
		a.post(func() {
			if !current() {
				return
			}
			a.tr.cancel = nil
			if canceled {
				err = nil
			}
			a.finishRun(view, action, s, a.tr.output, res, key, err)
		})
	}()
}

// finishRun ends a run of view with its answer, as afterTranslate does in
// the Tauri translator: a finish reason other than a stop is an error, or a
// toast when the answer was cut short; a good answer is kept for going
// back to it, cached, recorded in the history and checked against the word
// book.
func (a *App) finishRun(view navEntry, action store.Action, s settings.Settings, output string, res translate.Result, key string, err error) {
	a.tr.running, a.tr.done, a.tr.wordMode = false, true, res.WordMode
	a.tr.output = output
	if err != nil {
		var apiErr *engine.APIError
		if errors.As(err, &apiErr) {
			a.tr.notLogin = apiErr.Status == 401 || apiErr.Status == 403 || apiErr.Status == 422
		}
		a.tr.err = err.Error()
		return
	}
	if a.tr.stopped {
		return
	}
	switch reason := res.Reason; reason {
	case "", "stop", "eos", "end_turn", "STOP":
	case "length", "max_tokens", "MAX_TOKENS":
		a.toast(T("Chars Limited"), "😥", 5*time.Second)
		return
	case "content_filter":
		a.tr.err = "很抱歉！由于您使用的 LLM 有敏感词限制，很不幸这个请求已经触发了敏感词，请您接受这个结果。"
		return
	default:
		running, _ := a.statusWords()
		a.tr.err = running + " failed, finish_reason: " + reason
		return
	}
	if strings.TrimSpace(output) == "" {
		return
	}
	a.tr.nav.settle(view, output, res.WordMode)
	if key != "" {
		a.tr.cache.put(key, cachedResult{output, res.WordMode})
	}
	_, _ = a.Store.RecordHistory(store.HistoryItem{
		Text: view.text, TranslatedText: output, SourceLang: view.source, TargetLang: view.target,
		ActionID: action.ID, ActionName: action.Name, ActionMode: action.Mode,
		Provider: res.Provider, EngineModel: res.Model, WordMode: res.WordMode,
	})
	a.checkWordCollection(view.text, output, res.WordMode, s.AutoCollect)
}

// checkWordCollection counts another review of a word looked up again,
// and collects a word looked up while auto collect is on.
func (a *App) checkWordCollection(text, output string, wordMode, autoCollect bool) {
	word := strings.TrimSpace(text)
	if ok, _ := a.Store.ReviewWord(word); ok {
		a.tr.collected = true
		return
	}
	a.tr.collected = false
	if wordMode && autoCollect {
		a.collectWord(text, output)
	}
}

// collectWord puts the word in the word book, with the rest of its
// dictionary entry, after the first line, as its description.
func (a *App) collectWord(text, output string) {
	if err := a.Store.PutWord(store.VocabularyItem{Word: text, ReviewCount: 1, Description: afterUTF16(output, len(utf16.Encode([]rune(text)))+1)}); err == nil {
		a.tr.collected = true
	}
}

// afterUTF16 is s from its nth UTF-16 unit on, as JavaScript's slice.
func afterUTF16(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if n >= len(u) {
		return ""
	}
	return string(utf16.Decode(u[n:]))
}

// toggleCollection collects the word translated, or takes it out of the
// word book.
func (a *App) toggleCollection() {
	if a.tr.collected {
		if err := a.Store.DeleteWord(strings.TrimSpace(a.tr.input)); err == nil {
			a.tr.collected = false
		}
		return
	}
	a.collectWord(a.tr.input, a.tr.output)
}

// Retry translates again, past the cache.
func (a *App) Retry() {
	a.tr.retry++
	a.Translate()
}

// navigate goes back (d < 0) or forward in the translator's history: a
// view whose result is kept shows it again, others are translated again.
func (a *App) navigate(d int) {
	e, ok := a.tr.nav.step(d)
	if !ok {
		return
	}
	a.Stop()
	if act, ok := a.Store.Action(e.actionID); ok {
		a.tr.actionID = act.ID
	} else if act, ok := a.Store.ActionByMode(e.actionMode); ok && e.actionMode != "" {
		a.tr.actionID = act.ID
	}
	a.tr.source, a.tr.target, a.tr.detected, a.tr.resolved = e.pickSource, e.pickTarget, e.source, e.target
	a.tr.input, a.tr.lastSubmitted = e.text, e.text
	a.tr.selectedWord, a.tr.highlight, a.tr.showWordbook = "", nil, false
	a.tr.output, a.tr.err, a.tr.failWord, a.tr.notLogin, a.tr.stopped, a.tr.copied = e.translated, "", "", false, false, false
	a.tr.wordMode = e.wordMode
	a.tr.ran = e
	if e.translated == "" {
		a.Translate()
		return
	}
	a.tr.running, a.tr.done = false, true
	a.tr.collected = a.Store.IsCollected(strings.TrimSpace(e.text))
}

// toast shows a toast like react-hot-toast's, with an emoji, from any
// frame: the translator's next frame adds it.
func (a *App) toast(msg, icon string, d time.Duration) {
	a.tr.toasts = append(a.tr.toasts, ui.Toast{ID: msg, Title: msg, Timeout: d, Data: icon})
	if a.translator != nil && !a.translator.IsDestroyed() {
		a.translator.Invalidate()
	}
}

// insertIntoPrevious types the translation into the input the user was in
// before the translator showed, as the Tauri app's
// insertTranslationIntoPreviousInput.
func (a *App) insertIntoPrevious() {
	text := a.tr.output
	if text == "" {
		return
	}
	insert := a.InsertText
	go func() {
		err := insert(text)
		a.post(func() {
			if err != nil {
				a.toast(T("Failed to insert into previous input"), "⚠️", 3*time.Second)
				return
			}
			a.toast(T("Inserted into previous input"), "✅", 2*time.Second)
		})
	}()
}

// missingKey reports whether the provider chosen needs a key the settings
// lack, for which the translator opens the settings as the Tauri one did.
func missingKey(s settings.Settings) bool {
	switch s.Provider {
	case engine.OpenAI:
		return s.APIKeys == ""
	case engine.Azure:
		return s.AzureAPIKeys == ""
	case engine.ChatGPT:
		return s.ChatGPTModel == ""
	case engine.MiniMax:
		return s.MiniMaxAPIKey == ""
	case engine.Moonshot:
		return s.MoonshotAPIKey == ""
	case engine.Groq:
		return s.GroqAPIKey == ""
	}
	return false
}

// rememberForeground notes the app the user is in before the translator
// takes the focus, waiting for it briefly: it asks the system off the
// main thread, which it must not hold up.
func (a *App) rememberForeground() {
	if a.RememberForeground == nil {
		return
	}
	done := make(chan struct{})
	remember := a.RememberForeground
	go func() {
		remember()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(150 * time.Millisecond):
	}
}

// insertIntoForeground gives the focus back to the app remembered and
// types text into it, as the Tauri app's insertion.rs.
func insertIntoForeground(text string) error {
	if err := sys.RestoreForeground(); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond)
	return sys.TypeText(text, "", 0)
}

// blurOn reports whether the translator shows the desktop through it:
// the setting asks, and the system has a material for it (macOS, Windows).
func blurOn(s settings.Settings) bool {
	return s.EnableBackgroundBlur && (mygoGOOS == "darwin" || mygoGOOS == "windows")
}

// blurMaterial is the Tauri app's effect: the window background on macOS,
// Mica on Windows.
func blurMaterial(s settings.Settings) mygo.Vibrancy {
	switch {
	case !blurOn(s):
		return mygo.VibrancyNone
	case mygoGOOS == "windows":
		return mygo.VibrancyMica
	}
	return mygo.VibrancyWindow
}

// watchBlur follows the blur setting in the translator window.
func (a *App) watchBlur() {
	last := blurMaterial(a.Settings.Get())
	a.Settings.OnChange(func(s settings.Settings) {
		v := blurMaterial(s)
		if v == last {
			return
		}
		last = v
		a.onMain(func() {
			if a.translator != nil && !a.translator.IsDestroyed() {
				a.translator.SetVibrancy(v)
			}
		})
	})
}
