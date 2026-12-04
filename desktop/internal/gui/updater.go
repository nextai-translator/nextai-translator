package gui

import (
	"context"
	_ "embed"
	"errors"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The updater is the Tauri app's UpdaterWindow: it checks the release feed,
// lists what is new and installs it with MyGo's updater, then relaunches.

type updaterState struct {
	checking    bool
	checked     bool // a check finished
	update      *mygo.Update
	err         string
	downloading bool
	progress    float64
	scroll      ui.ScrollState
	monkey      *ui.VideoPlayer // while it checks
}

// CheckForUpdates checks in the background at startup and then every ten
// minutes, as the Tauri app does, each time only while "Automatic check for
// updates" is on, which it reads afresh each round; the tray's "Check for
// updates" checks whatever it says (#2002). A new version found by the
// check at startup shows the updater.
func (a *App) CheckForUpdates() {
	if !mygo.Updater.Enabled() {
		return
	}
	go func() {
		for first := true; ; first = false {
			if !first {
				time.Sleep(10 * time.Minute)
			}
			if !a.Settings.Get().AutomaticCheckForUpdates {
				continue
			}
			u, err := mygo.Updater.Check(context.Background())
			a.post(func() {
				if err != nil {
					log.Printf("check for updates: %v", err)
					return
				}
				if a.upd.downloading {
					return
				}
				had := a.upd.update != nil
				a.upd.update, a.upd.checked = u, true
				if a.OnUpdateFound != nil && had != (u != nil) {
					a.OnUpdateFound(u != nil)
				}
			})
			if first && err == nil && u != nil {
				time.Sleep(3 * time.Second)
				a.post(a.OpenUpdater)
			}
		}
	}()
}

// UpdateAvailable reports whether a check found a newer version.
func (a *App) UpdateAvailable() bool { return a.upd.update != nil }

// OpenUpdater shows the updater and checks for a new version.
func (a *App) OpenUpdater() {
	if a.updaterWin == nil || a.updaterWin.IsDestroyed() {
		a.updaterWin = mygo.NewWindow(framed(mygo.WindowOptions{
			Title:       "NextAI Translator Updater",
			Content:     ui.View(themed(a.updaterView, uiFont)),
			Width:       500,
			Height:      500,
			MinWidth:    200,
			MinHeight:   200,
			SkipTaskbar: true,
			Transparent: pageWindowClear,
		}, 90))
	} else {
		a.updaterWin.Show()
		focusWindow(a.updaterWin)
	}
	a.track("screen_view", map[string]any{"name": "Updater"})
	if a.upd.downloading || a.upd.checking {
		return
	}
	if !mygo.Updater.Enabled() {
		a.upd.checking, a.upd.checked, a.upd.update, a.upd.err = false, true, nil, ""
		return
	}
	a.upd.checking, a.upd.err = true, ""
	go func() {
		u, err := mygo.Updater.Check(context.Background())
		a.post(func() {
			a.upd.checking, a.upd.checked = false, true
			// A failed check reads as no new version, as in the Tauri app,
			// which shows nothing for it.
			if err != nil {
				if !errors.Is(err, mygo.ErrUpdatesDisabled) {
					log.Printf("check for updates: %v", err)
				}
				u = nil
			}
			had := a.upd.update != nil
			a.upd.update = u
			if a.OnUpdateFound != nil && had != (u != nil) {
				a.OnUpdateFound(u != nil)
			}
		})
	}()
}

func (a *App) installUpdate() {
	u := a.upd.update
	if u == nil || a.upd.downloading {
		return
	}
	a.upd.downloading, a.upd.progress, a.upd.err = true, 0, ""
	go func() {
		err := u.Install(context.Background(), func(done, total int64) {
			if total <= 0 {
				return
			}
			p := float64(done) / float64(total)
			a.post(func() { a.upd.progress = min(p, 1) })
		})
		a.post(func() {
			a.upd.downloading = false
			if err != nil {
				a.upd.err = err.Error()
				return
			}
			a.upd.progress = 1
			mygo.App.Relaunch()
		})
	}()
}

var bulletRE = regexp.MustCompile(`^[-*]\s+`)

// updateItems splits release notes into their items: hard-wrapped lines
// continue the item above them.
func updateItems(body string) []string {
	var items []string
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if bulletRE.MatchString(t) || len(items) == 0 {
			items = append(items, bulletRE.ReplaceAllString(t, ""))
		} else {
			items[len(items)-1] += " " + t
		}
	}
	return items
}

func (a *App) updaterView(c *ui.Context) {
	p := pal(c)
	// The theme's positive, as the Tauri app's computed it.
	bar := ui.RGBA(255, 255, 255, .5)
	positive := ui.RGB(3, 112, 60)
	if p.dark {
		bar, positive = ui.RGBA(31, 31, 31, .5), ui.RGB(4, 136, 72)
	}
	checking := a.upd.checking || !a.upd.checked
	if !checking && a.upd.monkey != nil {
		a.upd.monkey.Close()
		a.upd.monkey = nil
	}
	// The page scrolls under its header and footer, which stay over it,
	// the bar too, frosted. The browser composites each of them on its
	// own, and draws their text in grayscale.
	st := &a.upd.scroll
	gutter := modalGutter(st)
	ui.Box(c).Fill().Background(p.bg).TextColor(p.text).CaretColor(p.text).GrayscaleText().Children(func() {
		sc := ui.Scroll(c.Key("body")).Fill().TrackScroll(st)
		if gutter > 0 {
			browserBars(sc, ui.Color{})
		}
		sc.Children(func() {
			ui.Row(c).Padding(90, 20+gutter, 97, 20).Justify(ui.Center).Children(func() {
				ui.Column(c).Gap(10).AlignItems(ui.Center).Children(func() {
					a.updaterBody(c, p, positive, checking)
				})
			})
		})
		if gutter > 0 {
			browserBarArrows(c, true, false, ui.Color{})
		}
		header := ui.Row(c).Absolute().Top(0).Left(0).Right(0).Height(90).Gap(10).Center().
			Material(frosted{10, bar}).BorderWidth(0, 0, 1, 0).BorderColor(p.line).DragWindow()
		header.Children(func() {
			ui.Image(c, logo).Size(20, 20)
			plainText(ui.Text(c, "NextAI Translator "+T("Updater")).FontSize(20).FontWeight(700).LineHeight(1.6).SingleLine())
		})
		footer := ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Padding(20).Gap(20).AlignItems(ui.Center).
			Material(frosted{10, bar}).BorderWidth(1, 0, 0, 0).BorderColor(p.line)
		footer.Children(func() {
			ui.Spacer(c)
			cancel := ui.Row(c.Key("close")).Height(36).Padding(10, 12).Gap(6).Radius(8).AlignItems(ui.Center).
				Background(p.secondaryBtn).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			cancel.Children(func() {
				ui.Icon(c, riIoIosCloseCircleOutline).Size(12, 12)
				ui.Text(c, T("Close")).FontSize(14).FontWeight(500).SingleLine()
			})
			if cancel.Clicked() {
				a.updaterWin.Hide()
			}
			if a.upd.update == nil {
				return
			}
			if a.upd.downloading {
				ui.Progress(c, a.upd.progress).Width(120).Height(4).Radius(2).TextColor(p.text)
				return
			}
			ok := ui.Row(c.Key("update")).Height(36).Padding(10, 12).Gap(6).Radius(8).AlignItems(ui.Center).
				Background(p.primaryBg).TextColor(p.primaryFg).Cursor(ui.CursorPointer).Focusable().Role(ui.RoleButton)
			bwPrimary(ok, p, false)
			ok.Children(func() {
				ui.Icon(c, riMdBrowserUpdated).Size(12, 12)
				ui.Text(c, T("Update")).FontSize(14).FontWeight(500).SingleLine()
			})
			if ok.Clicked() {
				a.installUpdate()
			}
		})
	})
}

// updaterBody is the updater page's content: the monkey while it checks,
// then the news, in the page's font.
func (a *App) updaterBody(c *ui.Context, p palette, positive ui.Color, checking bool) {
	switch u := a.upd.update; {
	case checking:
		ui.Column(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if m := a.updaterMonkey(); m != nil {
				ui.Video(c, m).Size(40, 40)
			}
			plainText(ui.Text(c, T("Checking for the latest version ...")).FontSize(14).LineHeight(1.6))
		})
	case u == nil:
		plainText(ui.Text(c, T("Congratulations! You are now using the latest version!")).FontSize(16).LineHeight(1.6).Wrap())
	default:
		// Two paragraphs, 16 apart and from what is around them.
		ui.Column(c).Padding(16, 0).Gap(16).Children(func() {
			plainText(ui.RichText(c,
				ui.Span{Text: T("A new version is available!"), Weight: 700},
				ui.Span{Text: " " + strings.ReplaceAll(T("The current version is {{0}}, and the latest version is"), "{{0}}", mygo.App.Version()) + " "},
				ui.Span{Text: u.Version, Weight: 700, Color: positive},
				ui.Span{Text: "."},
			).FontSize(16).LineHeight(1.6).Wrap())
			plainText(ui.Text(c, T("The update content:")).FontSize(16).LineHeight(1.6).Wrap())
		})
		// A list of square bullets, 40 in, each 14 before its text.
		ui.Column(c).Padding(0, 0, 0, 26).Children(func() {
			for i, item := range updateItems(u.Notes) {
				ui.Row(c.Key(i)).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Size(5.6, 5.6).Margin(12.4, 8.4, 0, 0).Background(p.text)
					plainText(ui.Text(c, item).FontSize(16).LineHeight(1.8).Wrap().Grow(1))
				})
			}
		})
	}
	if a.upd.err != "" {
		ui.Text(c, a.upd.err).FontSize(13).TextColor(p.errText).Selectable().Wrap()
	}
}

//go:embed assets/monkey.gif
var monkeyGIF []byte

// updaterMonkey is the monkey the page shows while it checks, playing.
func (a *App) updaterMonkey() *ui.VideoPlayer {
	if a.upd.monkey == nil {
		d, err := ui.NewGIFDecoder(monkeyGIF)
		if err != nil {
			return nil
		}
		m, err := ui.NewVideoPlayer(d)
		if err != nil {
			return nil
		}
		a.upd.monkey = m.SetLoop(true)
	}
	return a.upd.monkey
}
