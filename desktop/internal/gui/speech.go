package gui

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/lang"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
	"github.com/nextai-translator/nextai-translator/desktop/internal/sys"
	"github.com/nextai-translator/nextai-translator/desktop/internal/tts"
)

// ttsTestText is ttsLangTestTextMap in src/common/tts/index.ts: what a
// voice reads when tried, and the languages a voice can be set for.
var ttsTestText = map[string]string{
	"en":      "Hello, welcome to NextAI Translator",
	"zh-Hans": "你好，欢迎使用 NextAI Translator",
	"zh-Hant": "你好，歡迎使用 NextAI Translator",
	"yue":     "你好，歡迎使用 NextAI Translator",
	"lzh":     "你好，歡迎使用 NextAI Translator",
	"ja":      "こんにちは、NextAI Translator をご利用いただきありがとうございます",
	"ko":      "안녕하세요, NextAI Translator 를 사용해 주셔서 감사합니다",
	"fr":      "Bonjour, merci d'utiliser NextAI Translator",
	"de":      "Hallo, vielen Dank, dass Sie NextAI Translator verwenden",
	"es":      "Hola, gracias por usar NextAI Translator",
	"it":      "Ciao, grazie per aver utilizzato NextAI Translator",
	"ru":      "Здравствуйте, спасибо за использование NextAI Translator",
	"pt":      "Olá, obrigado por usar o NextAI Translator",
	"nl":      "Hallo, bedankt voor het gebruik van NextAI Translator",
	"pl":      "Cześć, dziękujemy za korzystanie z NextAI Translator",
	"ar":      "مرحبًا ، شكرًا لك على استخدام NextAI Translator",
	"bg":      "Здравейте, благодаря ви, че използвате NextAI Translator",
	"ca":      "Hola, gràcies per utilitzar NextAI Translator",
	"cs":      "Ahoj, děkujeme, že používáte NextAI Translator",
	"da":      "Hej, tak fordi du bruger NextAI Translator",
	"el":      "Γεια σας, ευχαριστούμε που χρησιμοποιείτε το NextAI Translator",
	"fi":      "Hei, kiitos, že käytät NextAI Translator",
	"he":      "שלום, תודה שהשתמשת ב- NextAI Translator",
	"hi":      "नमस्ते, NextAI Translator का उपयोग करने के लिए धन्यवाद",
	"hr":      "Bok, hvala što koristite NextAI Translator",
	"id":      "Halo, terima kasih telah menggunakan NextAI Translator",
	"vi":      "Xin chào, cảm ơn bạn đã sử dụng NextAI Translator",
	"sv":      "Hej, tack för att du använder NextAI Translator",
}

// speechState is what the TTS tab, the speaker buttons and the model
// download toasts keep.
type speechState struct {
	voices    []sys.Voice
	loaded    bool
	loading   bool
	adding    bool   // the language select of a new voice shows
	addLang   string // what it picked
	speaking  string // key of the speaker reading, "" for none
	started   bool   // it sounds: the speaker moves rather than spins
	cancel    context.CancelFunc
	gen       int
	speakErr  string
	errVoices string

	listening bool // tts.OnProgress feeds toasts
	toasts    []*ttsToast
}

// Tauri's TTS providers (src/common/tts/types.ts). EdgeTTS is read as
// LocalTTS: getSettings migrates it, and doSpeak treats it so.
const (
	providerLocal  = "LocalTTS"
	providerSystem = "WebSpeech"
)

// ttsProvider is the provider the settings name, LocalTTS by default.
func ttsProvider(s settings.Settings) string {
	switch s.TTS.Provider {
	case "", "EdgeTTS":
		return providerLocal
	}
	return s.TTS.Provider
}

// speakLocal and localSpeech are tts.Speak, and whether it runs here;
// tests replace them.
var (
	speakLocal  = tts.Speak
	localSpeech = func() bool { return tts.Supported }
)

// usesLocal is doSpeak's choice: the local models read the languages
// they speak when the provider is LocalTTS, and the system voices the
// rest. A build without sherpa-onnx (windows/arm64) reads all with the
// system's, as the Tauri app does outside Tauri.
func usesLocal(provider, l string) bool {
	return provider == providerLocal && tts.IsLanguage(l) && localSpeech()
}

// loadVoices asks the system for its voices, once.
func (a *App) loadVoices() {
	if a.sp.loaded || a.sp.loading {
		return
	}
	a.sp.loading = true
	go func() {
		vs, err := a.Voices()
		a.post(func() {
			a.sp.voices, a.sp.loaded, a.sp.loading = vs, true, false
			if err != nil {
				a.sp.errVoices = err.Error()
			}
		})
	}()
}

// localVoices are fetchLocalVoices' voices, as sys.Voices.
func localVoices() []sys.Voice {
	var out []sys.Voice
	for _, v := range tts.Voices() {
		out = append(out, sys.Voice{ID: v.ID, Name: v.Name, Lang: v.Lang})
	}
	return out
}

// voiceLang is a voice's language as SpeechSynthesisVoice.lang gives it.
func voiceLang(v sys.Voice) string { return strings.ReplaceAll(v.Lang, "_", "-") }

// voicesFor lists the voices that speak the app's language code l, as
// getVoiceOptions does: those of its locale, or of its primary language
// when the code is one, once each by name.
func voicesFor(voices []sys.Voice, l string) []sys.Voice {
	loc := sys.TTSLocale(l)
	var out []sys.Voice
	for _, v := range voices {
		vl := voiceLang(v)
		if strings.SplitN(vl, "-", 2)[0] != l && vl != loc {
			continue
		}
		if slices.ContainsFunc(out, func(o sys.Voice) bool { return o.Name == v.Name }) {
			continue
		}
		out = append(out, v)
	}
	return out
}

// ttsRate is the speed doSpeak reads at for the setting's 1–20 scale,
// where 10 is normal.
func ttsRate(s settings.Settings) float64 {
	if s.TTS.Rate == nil {
		return 1
	}
	return min(max(*s.TTS.Rate, 1), 20) / 10
}

// ttsVolume is the setting's 0–100 as a gain.
func ttsVolume(s settings.Settings) float64 {
	if s.TTS.Volume == nil {
		return 1
	}
	return min(max(*s.TTS.Volume, 0), 100) / 100
}

func ttsVoice(s settings.Settings, l string) string {
	for _, v := range s.TTS.Voices {
		if v.Lang == l {
			return v.Voice
		}
	}
	return ""
}

// speech is what a speaker reads, and how.
type speech struct {
	key, text, lang, voice string
	s                      settings.Settings
	onWord                 func(start, end int)
}

// speak reads text in the app's language l with the voice the settings
// give it; key names the button that started it, and speaking again with
// the same key stops it.
func (a *App) speak(key, text, l string, s settings.Settings) {
	a.startSpeech(speech{key: key, text: text, lang: l, voice: ttsVoice(s, l), s: s})
}

// speakWords is speak, calling onWord on the window's thread as each word
// starts to sound, with the byte offsets of the word in text: the i-th
// word of tts.Words(text), as Translator.tsx highlights the
// segmentSpeechText word onWordBoundary names. Only the local models
// report words; the system voices read without calling it.
func (a *App) speakWords(key, text, l string, s settings.Settings, onWord func(start, end int)) {
	a.startSpeech(speech{key: key, text: text, lang: l, voice: ttsVoice(s, l), s: s, onWord: onWord})
}

func (a *App) startSpeech(sp speech) {
	if a.sp.speaking != "" {
		was := a.sp.speaking
		a.stopSpeaking()
		if was == sp.key {
			return
		}
	}
	if strings.TrimSpace(sp.text) == "" {
		return
	}
	if sp.lang == "" {
		sp.lang = "en"
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.sp.gen++
	gen := a.sp.gen
	a.sp.cancel, a.sp.speaking, a.sp.started, a.sp.speakErr = cancel, sp.key, false, ""
	started := func() {
		a.post(func() {
			if gen == a.sp.gen {
				a.sp.started = true
			}
		})
	}
	local := usesLocal(ttsProvider(sp.s), sp.lang)
	var client *http.Client
	if local {
		client = a.httpClient(sp.s)
	}
	go func() {
		var err error
		if local {
			var words []tts.Part
			var onWord func(int)
			if sp.onWord != nil {
				words = tts.Words(sp.text)
				onWord = func(i int) {
					if i < 0 || i >= len(words) {
						return
					}
					w := words[i]
					a.post(func() {
						if gen == a.sp.gen {
							sp.onWord(w.Start, w.End)
						}
					})
				}
			}
			err = speakLocal(ctx, tts.Options{Text: sp.text, Lang: sp.lang, Rate: ttsRate(sp.s),
				Volume: ttsVolume(sp.s), Client: client, OnStart: started, OnWord: onWord})
		} else {
			// The system voice starts at once (onStartSpeaking before
			// speechSynthesis.speak), and a volume of 0 is read as 1.
			vol := ttsVolume(sp.s)
			if vol == 0 {
				vol = 1
			}
			started()
			err = a.Say(ctx, sp.text, sp.lang, sp.voice, ttsRate(sp.s), vol)
		}
		canceled := ctx.Err() != nil
		cancel()
		a.post(func() {
			if gen != a.sp.gen {
				return
			}
			a.sp.cancel, a.sp.speaking, a.sp.started = nil, "", false
			if err != nil && !canceled {
				a.sp.speakErr = err.Error()
			}
		})
	}()
}

// stopSpeaking ends what is being read.
func (a *App) stopSpeaking() {
	if a.sp.cancel != nil {
		a.sp.cancel()
	}
	a.sp.gen++
	a.sp.cancel, a.sp.speaking, a.sp.started = nil, "", false
}

var (
	riRxSpeakerModerate = svg(`<svg viewBox="0 0 15 15" fill="none" xmlns="http://www.w3.org/2000/svg"><path fill-rule="evenodd" clip-rule="evenodd" d="M8 1.5C8 1.31062 7.893 1.13749 7.72361 1.05279C7.55421 0.968093 7.35151 0.986371 7.2 1.1L3.33333 4H1.5C0.671573 4 0 4.67158 0 5.5V9.5C0 10.3284 0.671573 11 1.5 11H3.33333L7.2 13.9C7.35151 14.0136 7.55421 14.0319 7.72361 13.9472C7.893 13.8625 8 13.6894 8 13.5V1.5ZM3.8 4.9L7 2.5V12.5L3.8 10.1C3.71345 10.0351 3.60819 10 3.5 10H1.5C1.22386 10 1 9.77614 1 9.5V5.5C1 5.22386 1.22386 5 1.5 5H3.5C3.60819 5 3.71345 4.96491 3.8 4.9ZM10.833 3.95949C10.7106 3.77557 10.4623 3.72567 10.2784 3.84804C10.0944 3.97041 10.0445 4.21871 10.1669 4.40264C11.4111 6.27268 11.4111 8.72728 10.1669 10.5973C10.0445 10.7813 10.0944 11.0296 10.2784 11.1519C10.4623 11.2743 10.7106 11.2244 10.833 11.0405C12.2558 8.90199 12.2558 6.09798 10.833 3.95949Z" fill="currentColor"></path></svg>`)
	riRxSpeakerQuiet    = svg(`<svg viewBox="0 0 15 15" fill="none" xmlns="http://www.w3.org/2000/svg"><path fill-rule="evenodd" clip-rule="evenodd" d="M8 1.5C8 1.31062 7.893 1.13749 7.72361 1.05279C7.55421 0.968093 7.35151 0.986371 7.2 1.1L3.33333 4H1.5C0.671573 4 0 4.67158 0 5.5V9.5C0 10.3284 0.671573 11 1.5 11H3.33333L7.2 13.9C7.35151 14.0136 7.55421 14.0319 7.72361 13.9472C7.893 13.8625 8 13.6894 8 13.5V1.5ZM3.8 4.9L7 2.5V12.5L3.8 10.1C3.71345 10.0351 3.60819 10 3.5 10H1.5C1.22386 10 1 9.77614 1 9.5V5.5C1 5.22386 1.22386 5 1.5 5H3.5C3.60819 5 3.71345 4.96491 3.8 4.9ZM10.083 5.05577C9.96066 4.87185 9.71235 4.82195 9.52843 4.94432C9.3445 5.06669 9.2946 5.31499 9.41697 5.49892C10.2207 6.70693 10.2207 8.29303 9.41697 9.50104C9.2946 9.68496 9.3445 9.93326 9.52843 10.0556C9.71235 10.178 9.96066 10.1281 10.083 9.94418C11.0653 8.46773 11.0653 6.53222 10.083 5.05577Z" fill="currentColor"></path></svg>`)
)

// speakerMotion is SpeakerMotion: the loud, moderate and quiet speakers
// fading into one another over 1.3s, linearly, round and round.
func speakerMotion(c *ui.Context, size float32) {
	const period = 1300 * time.Millisecond
	t := float32(c.Now().UnixNano()%int64(period)) / float32(period)
	ramp := func(from, to, at float32) float32 { return from + (to-from)*at }
	var loud, moderate, quiet float32
	if t < .5 {
		loud, moderate, quiet = 0, ramp(0, 1, t*2), ramp(1, 0, t*2)
	} else {
		loud, moderate, quiet = ramp(0, 1, (t-.5)*2), ramp(1, 0, (t-.5)*2), 0
	}
	ui.Box(c).Size(size, size).Children(func() {
		for _, l := range []struct {
			icon *ui.SVG
			o    float32
		}{{riRxSpeakerLoud, loud}, {riRxSpeakerModerate, moderate}, {riRxSpeakerQuiet, quiet}} {
			ui.Icon(c, l.icon).Absolute().Top(0).Left(0).Size(size, size).Opacity(l.o)
		}
	})
	c.After(16 * time.Millisecond)
}

// speakerIcon is SpeakerIcon's face: a spinner while the speech loads,
// the moving speaker while it sounds, the speaker otherwise.
func (a *App) speakerIcon(c *ui.Context, key string, size float32) {
	switch {
	case a.sp.speaking == key && !a.sp.started:
		ui.Spinner(c).Size(size*.8, size*.8)
	case a.sp.speaking == key:
		speakerMotion(c, size)
	default:
		ui.Icon(c, riRxSpeakerLoud).Size(size, size)
	}
}

// speakerButton is the Tauri app's SpeakerIcon in an action button: it
// reads text, and spins while it loads; a second click stops it.
func (a *App) speakerButton(c *ui.Context, p palette, key, text, l string, size float32) {
	a.speakerButtonWords(c, p, key, text, l, size, nil)
}

// speakerButtonWords is speakerButton calling onWord as each word sounds,
// as speakWords.
func (a *App) speakerButtonWords(c *ui.Context, p palette, key, text, l string, size float32, onWord func(start, end int)) {
	b := actionIconButton(c, p, "speak-"+key, nil, size, T("Speak"))
	b.Children(func() {
		ui.Box(c).Size(size, size).Center().Children(func() { a.speakerIcon(c, key, size) })
	})
	if b.Clicked() {
		a.speakWords(key, text, l, a.Settings.Get(), onWord)
	}
}

// voicePreview is the SpeakerButton before a voice in its select: round,
// secondary, a 12px speaker in 4px of padding, reading the test text of
// lang with that voice and the form's provider, rate and volume.
func (a *App) voicePreview(c *ui.Context, p palette, d *settings.Settings, l, voice string) {
	key := "voice-" + l + "-" + voice
	b := ui.Row(c.Key("preview-"+voice)).Size(20, 20).Shrink(0).Center().Radius(10).
		Background(p.secondaryBtn).Cursor(ui.CursorPointer).TextColor(p.text).Role(ui.RoleButton).Label(T("Speak"))
	b.Children(func() {
		ui.Box(c).Size(12, 12).Center().Children(func() { a.speakerIcon(c, key, 12) })
	})
	if b.Clicked() {
		s := *d
		a.startSpeech(speech{key: key, text: ttsTestText[l], lang: l, voice: voice, s: s})
	}
}

// ttsSettings is the TTS tab: whether selected words are read, and
// TTSVoicesSettings.
func (a *App) ttsSettings(c *ui.Context, p palette, d *settings.Settings) {
	provider := ttsProvider(*d)
	if provider == providerSystem {
		a.loadVoices()
	}
	formItem(c, p, T("Read the selected words in input"), false, nil, func() {
		formCheckbox(c, p, "read-selected", &d.ReadSelectedWordsFromInputElementsText)
	})
	// On macOS the measures are the stylesheet's, which WebKit keeps: the
	// labels' 22.4 lines, 20 under the heading.
	top, lh, voiceGap := float32(13), float32(1.5), float32(0.8)
	if mygoGOOS == "darwin" {
		top, lh, voiceGap = 12, 1.6, 0
	}
	formItem(c, p, T("TTS"), false, nil, func() {
		ui.Column(c).Gap(20).Margin(top, 0, 0, 0).Children(func() {
			ui.Column(c).Gap(10).Children(func() {
				plainText(ui.Text(c, T("Provider"))).FontSize(14).LineHeight(lh).FontWeight(500).TextColor(p.text)
				// The labels are not translated in the Tauri app either.
				if formSelect(c, p, "provider", &provider, []string{providerLocal, providerSystem},
					[]string{"Local TTS (MeloTTS / Kokoro)", "System Default"}, nil, false) {
					d.TTS.Provider = provider
				}
			})
			ttsSlider(c, p, "rate", T("Rate"), &d.TTS.Rate, 10, 1, 20, T("Slow"), T("Fast"))
			ttsSlider(c, p, "volume", T("Volume"), &d.TTS.Volume, 100, 0, 100, T("Quiet"), T("Loud"))
			ui.Column(c).Gap(10).Children(func() {
				// 0.8 more under it, as the Tauri app's label measures.
				plainText(ui.Text(c, T("Voice"))).FontSize(14).LineHeight(lh).FontWeight(500).TextColor(p.text).Margin(0, 0, voiceGap, 0)
				a.voiceRows(c, p, d, provider)
			})
		})
	})
}

func ttsSlider(c *ui.Context, p palette, key, label string, value **float64, def, lo, hi float64, left, right string) {
	v := def
	if *value != nil {
		v = **value
	}
	// Spaced as Base Web's slider measures in the Tauri app's settings:
	// on macOS, the label's and the ends' 22.4 lines, the thumb 15 under
	// the label in its 34 high track, the rail 11 under the thumb's top.
	lh, above, below, after, trackY := float32(1.5), float32(14.8), float32(6.7), float32(1.3), float32(12)
	if mygoGOOS == "darwin" {
		lh, above, below, after, trackY = 1.6, 15, 5, 0, 11
	}
	ui.Column(c).Margin(0, 0, after, 0).Children(func() {
		plainText(ui.Text(c, label)).FontSize(14).LineHeight(lh).FontWeight(500).TextColor(p.text)
		// Its track is 2 high in 16 of padding, primary up to the thumb
		// and borderOpaque after; the thumb is sliderHandleFill, primaryA.
		s := ui.SliderBase(c.Key(key), &v, lo, hi).Step(1).Height(24).PaddingX(16).Margin(above, 0, 0, 0)
		frac := float32((v - lo) / (hi - lo))
		track, fill, thumb := ui.RGB(238, 238, 238), p.text, ui.RGB(0, 0, 0)
		if p.dark {
			track, thumb = ui.RGB(51, 51, 51), ui.RGB(226, 226, 226)
		}
		s.Draw(func(pt *ui.Painter, r ui.Rect) {
			w := r.W - 32
			pt.Fill(ui.Rect{X: r.X + 16, Y: r.Y + trackY, W: w, H: 2}, track, 1)
			pt.Fill(ui.Rect{X: r.X + 16, Y: r.Y + trackY, W: w * frac, H: 2}, fill, 1)
			knob := ui.Rect{X: r.X + 16 + w*frac - 12, Y: r.Y, W: 24, H: 24}
			pt.Shadow(knob, 12, 0, 1, 4, 0, ui.RGBA(0, 0, 0, .12))
			pt.Fill(knob, thumb, 12)
		})
		if s.Changed() {
			nv := v
			*value = &nv
		}
		plainText(ui.Row(c)).Padding(0, 16).Margin(below, 0, 0, 0).Children(func() {
			ui.Text(c, left).FontSize(14).LineHeight(lh).TextColor(p.text)
			ui.Spacer(c)
			ui.Text(c, right).FontSize(14).LineHeight(lh).TextColor(p.text)
		})
	})
}

// voiceRows lists a voice per language, as TTSVoicesSettings does, from
// the voices of the provider: the local models' or the system's.
func (a *App) voiceRows(c *ui.Context, p palette, d *settings.Settings, provider string) {
	voices := localVoices()
	if provider == providerSystem {
		if !a.sp.loaded {
			voiceSkeleton(c, p)
			return
		}
		voices = a.sp.voices
		if a.sp.errVoices != "" {
			ui.Text(c, a.sp.errVoices).FontSize(12).TextColor(p.errText).Wrap()
		}
	}
	// Base Web's mini select is 32 tall, 4 taller than its mini button.
	mini := selectLook{height: 32, fontSize: 12, searchable: true}
	// langCodes is getLangOptions: the languages some voice speaks, less
	// those another row has.
	langCodes := func(keep string) ([]string, []string) {
		var codes, names []string
		for _, l := range lang.Targets() {
			if _, ok := ttsTestText[l.Code]; !ok {
				continue
			}
			loc := sys.TTSLocale(l.Code)
			if !slices.ContainsFunc(voices, func(v sys.Voice) bool { return voiceLang(v) == loc }) {
				continue
			}
			if l.Code != keep && slices.ContainsFunc(d.TTS.Voices, func(v settings.TTSVoice) bool { return v.Lang == l.Code }) {
				continue
			}
			codes, names = append(codes, l.Code), append(names, l.Name)
		}
		return codes, names
	}
	remove := -1
	ui.Column(c).Gap(10).Children(func() {
		for i := range d.TTS.Voices {
			v := &d.TTS.Voices[i]
			ui.Row(c.Key("voice-" + v.Lang)).Gap(6).AlignItems(ui.Center).Children(func() {
				codes, names := langCodes(v.Lang)
				ui.Column(c).Width(115).Shrink(0).Children(func() {
					look := mini
					look.placeholder = T("Please select a language")
					l := v.Lang
					if !slices.Contains(codes, l) {
						l = ""
					}
					if formSelectLook(c, p, "lang", &l, codes, names, nil, look) && l != v.Lang {
						v.Lang, v.Voice = l, ""
					}
				})
				ui.Column(c).Grow(1).Shrink(1).MinWidth(215).Children(func() {
					var ids, labels []string
					for _, sv := range voicesFor(voices, v.Lang) {
						ids, labels = append(ids, sv.ID), append(labels, sv.Name)
					}
					voice := v.Voice
					if !slices.Contains(ids, voice) {
						voice = ""
					}
					look := mini
					look.placeholder = T("Please select a voice")
					look.autoFocus = voice == ""
					l := v.Lang
					if formSelectLook(c, p, "voice", &voice, ids, labels, func(id string) { a.voicePreview(c, p, d, l, id) }, look) {
						v.Voice = voice
					}
				})
				// Base Web's buttons are primary unless they say otherwise.
				del := ui.Row(c.Key("del")).Size(28, 28).Shrink(0).Center().Radius(14).Background(p.primaryBg).
					Cursor(ui.CursorPointer).TextColor(p.primaryFg).Role(ui.RoleButton).Label(T("Delete"))
				del.Children(func() { ui.Icon(c, riRiDeleteBin5Line).Size(12, 12) })
				if del.Clicked() {
					remove = i
				}
			})
		}
	})
	if remove >= 0 {
		d.TTS.Voices = slices.Delete(slices.Clone(d.TTS.Voices), remove, remove+1)
	}
	ui.Row(c).Gap(10).Margin(10, 0, 0, 0).AlignItems(ui.Center).Children(func() {
		if a.sp.adding {
			codes, names := langCodes("")
			ui.Column(c).Grow(1).Children(func() {
				look := mini
				look.placeholder = T("Please select a language")
				look.autoFocus = true
				if formSelectLook(c, p, "add-lang", &a.sp.addLang, codes, names, nil, look) && a.sp.addLang != "" {
					d.TTS.Voices = append(slices.Clone(d.TTS.Voices), settings.TTSVoice{Lang: a.sp.addLang})
					a.sp.adding, a.sp.addLang = false, ""
				}
			})
		}
		if miniButton(c, p, "add", riIoMdAdd, T("Add")).Shrink(0).Clicked() {
			a.sp.adding = true
		}
	})
}

// voiceSkeleton is Base Web's Skeleton of six rows, 300 tall, while the
// system lists its voices.
func voiceSkeleton(c *ui.Context, p palette) {
	ui.Column(c).Height(300).Gap(15).Children(func() {
		for i := range 6 {
			ui.Box(c.Key(i)).Height(15).Background(p.control)
		}
	})
}

// ttsToast is a toast of the TTSDownloadNotifier: the download card of a
// model while it comes, then a line saying it is ready, or failed.
type ttsToast struct {
	lang  string // zh or en: the toast's id
	p     tts.Progress
	text  string    // the line, once it is ready or failed
	until time.Time // when it goes; zero while the card shows
}

const (
	ttsToastReady = 1800 * time.Millisecond
	ttsToastError = 5000 * time.Millisecond
)

var ttsEase = ui.CubicBezier(.23, 1, .32, 1)

// ttsVoiceName is the model's name in the toasts.
func ttsVoiceName(l string) string {
	if l == "zh" {
		return T("MeloTTS Chinese voice")
	}
	return T("Kokoro English voice")
}

// formatDownloadSize is TTSDownloadNotifier's formatDownloadSize.
func formatDownloadSize(bytes float64) string {
	if math.IsNaN(bytes) || math.IsInf(bytes, 0) || bytes <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB"}
	unit := min(int(math.Floor(math.Log(bytes)/math.Log(1024))), len(units)-1)
	v := bytes / math.Pow(1024, float64(unit))
	if v >= 100 || unit == 0 {
		return strconv.FormatFloat(v, 'f', 0, 64) + " " + units[unit]
	}
	return strconv.FormatFloat(v, 'f', 1, 64) + " " + units[unit]
}

// onTTSProgress is handleProgress: the toast of p's model shows its card
// while it downloads and extracts, and says it is ready or failed.
func (a *App) onTTSProgress(p tts.Progress, now time.Time) {
	var t *ttsToast
	for _, o := range a.sp.toasts {
		if o.lang == p.Lang {
			t = o
		}
	}
	if t == nil {
		// A new toast goes on top, as react-hot-toast stacks them.
		t = &ttsToast{lang: p.Lang}
		a.sp.toasts = append([]*ttsToast{t}, a.sp.toasts...)
	}
	t.p = p
	voice := ttsVoiceName(p.Lang)
	switch p.Phase {
	case "ready":
		t.text, t.until = strings.ReplaceAll(T("{{voice}} is ready"), "{{voice}}", voice), now.Add(ttsToastReady)
	case "error":
		t.text, t.until = strings.ReplaceAll(T("Failed to download {{voice}}"), "{{voice}}", voice), now.Add(ttsToastError)
	default:
		t.text, t.until = "", time.Time{}
	}
}

// ttsNotifier is TTSDownloadNotifier with the Toaster of the Tauri
// windows: the model downloads' toasts at the top of the window.
func (a *App) ttsNotifier(c *ui.Context, p palette) {
	if !a.sp.listening {
		a.sp.listening = true
		tts.OnProgress(func(pr tts.Progress) {
			a.post(func() { a.onTTSProgress(pr, time.Now()) })
		})
	}
	now := c.Now()
	a.sp.toasts = slices.DeleteFunc(a.sp.toasts, func(t *ttsToast) bool { return !t.until.IsZero() && !now.Before(t.until) })
	if len(a.sp.toasts) == 0 {
		return
	}
	for _, t := range a.sp.toasts {
		if !t.until.IsZero() {
			c.After(t.until.Sub(now))
		}
	}
	// The toasts take no input, so that what is under them still does.
	ui.Column(c.Key("tts-toasts")).Absolute().Top(16).Left(16).Right(16).Gap(8).AlignItems(ui.Center).
		ZIndex(1000).IgnoreInput(true).Children(func() {
		for _, t := range a.sp.toasts {
			a.ttsToastView(c, t)
		}
	})
}

func (a *App) ttsToastView(c *ui.Context, t *ttsToast) {
	text := ui.RGB(26, 26, 26)
	card := ui.Row(c.Key("toast-"+t.lang)).MaxWidth(360).Padding(12, 16).Radius(14).AlignItems(ui.Center).
		Material(frosted{16, ui.RGBA(255, 255, 255, .92)}).TextColor(text).
		Shadow(0, 4, 24, 0, ui.RGBA(0, 0, 0, .1)).Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, .04)).
		Shadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, .03)).
		Transition(ui.ElementTransition{
			Duration: 220 * time.Millisecond, Ease: ttsEase,
			ExitDuration: 160 * time.Millisecond, ExitEase: ttsEase,
			Enter: &ui.Motion{Y: -8, Scale: .95}, Exit: &ui.Motion{Y: -8, Scale: .95},
			Position: true,
		})
	if t.text != "" {
		card.Role(ui.RoleStatus).Label(t.text)
	}
	line := func(s string, size float32, weight int) ui.Element {
		return ui.Text(c, s).FontSize(size).LineHeight(1.4).LetterSpacing(-.01 * size).FontWeight(weight).TextColor(text)
	}
	card.Children(func() {
		ui.Column(c).Margin(4, 10).Children(func() {
			if t.text != "" {
				line(t.text, 13, 400).Wrap()
				return
			}
			pr := t.p
			progress := 0.0
			if pr.Total > 0 {
				progress = min(1, float64(pr.Downloaded)/float64(pr.Total))
			}
			extracting := pr.Phase == "extracting"
			voice := ttsVoiceName(pr.Lang)
			ui.Column(c).Width(300).Children(func() {
				ui.Row(c).Gap(12).Children(func() {
					title := T("Downloading {{voice}}")
					if extracting {
						title = T("Installing {{voice}}")
					}
					line(strings.ReplaceAll(title, "{{voice}}", voice), 13, 600).Grow(1).Shrink(1).Wrap()
					if pr.Total > 0 {
						line(strconv.Itoa(int(math.Round(progress*100)))+"%", 13, 600)
					}
				})
				fill := float32(progress)
				if extracting {
					fill = 1
				}
				bar := ui.Box(c.Key("bar")).Height(6).Margin(10, 0, 0, 0).Radius(999).Clip().
					Background(ui.RGBA(127, 127, 127, .2)).Role(ui.RoleProgress).
					Label(strings.ReplaceAll(T("Download progress for {{voice}}"), "{{voice}}", voice))
				w := bar.AnimateTo("fill", 300*fill, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.Linear})
				bar.Children(func() {
					ui.Box(c).Width(w).Height(6).Radius(999).Background(ui.RGB(52, 56, 61))
				})
				ui.Row(c).Gap(12).Margin(7, 0, 0, 0).Opacity(.72).Children(func() {
					size := formatDownloadSize(float64(pr.Downloaded))
					if pr.Total > 0 {
						size += " / " + formatDownloadSize(float64(pr.Total))
					}
					line(size, 11, 400)
					ui.Spacer(c)
					if extracting {
						line(T("Verifying and extracting…"), 11, 400)
					} else {
						line(formatDownloadSize(pr.BytesPerSecond)+"/s", 11, 400)
					}
				})
			})
		})
	})
}

func (a *App) writingSettings(c *ui.Context, p palette, d *settings.Settings) {
	tc, tn := langOptions(lang.Targets(), "")
	formItem(c, p, T("Writing target language"), false, nil, func() {
		formSelectLook(c, p, "writing-target", &d.WritingTargetLanguage, tc[1:], tn[1:], nil, selectLook{height: 36, fontSize: 14, searchable: true})
	})
	a.hotkeyItem(c, p, T("Writing Hotkey"), "writingHotkey", &d.WritingHotkey,
		T("Press this shortcut key in the input box of any application, and the text already entered in the input box will be automatically translated into the writing target language."))
	a.hotkeyItem(c, p, T("Writing line break shortcut"), "writingNewlineHotkey", &d.WritingNewlineHotkey,
		T("When writing, which key should be pressed when encountering a line break?"))
}
