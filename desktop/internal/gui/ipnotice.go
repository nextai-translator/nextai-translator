package gui

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

// The IP notice is the Tauri translator's IpLocationNotification: when it
// talks to OpenAI directly, a warning that OpenAI may ban an account used
// from a country it does not serve.

const supportedRegionsURL = "https://platform.openai.com/docs/supported-countries"

// traceURL is where OpenAI's CDN says where a request came from; tests
// point it elsewhere.
var traceURL = "https://chat.openai.com/cdn-cgi/trace"

// allowedCountries is the Tauri app's ALLOWED_COUNTRY_CODES.
var allowedCountries = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range strings.Fields(`AL DZ AD AO AG AR AM AU AT AZ BS BD BB BE BZ BJ BT BO BA BW BR BN BG BF CV
CA CL CO KM CG CR CI HR CY CZ DK DJ DM DO EC SV EE FJ FI FR GA GM GE DE GH GR GD GT GN GW GY HT
VA HN HU IS IN ID IQ IE IL IT JM JP JO KZ KE KI KW KG LV LB LS LR LI LT LU MG MW MY MV ML MT MH
MR MU MX FM MD MC MN ME MA MZ MM NA NR NP NL NZ NI NE NG MK NO OM PK PW PS PA PG PE PH PL PT QA
RO RW KN LC VC WS SM ST SN RS SC SL SG SK SI SB ZA KR ES LK SR SE CH TW TZ TH TL TG TO TT TN TR
TV UG UA AE GB US UY VN VU ZM`) {
		m[c] = true
	}
	return m
}()

// ipNoticeState is the notice's check: the location found for the
// settings checked, and whether it was closed.
type ipNoticeState struct {
	checkedFor string // the provider and API URL checked
	checking   bool
	done       bool
	loc        string
	closed     bool
}

// parseTraceLoc is the loc of a cdn-cgi/trace body of key=value lines.
func parseTraceLoc(body string) string {
	for _, line := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(k) == "loc" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// usingOpenAIOfficial is the Tauri app's isUsingOpenAIOfficial, under the
// apiURL check the translator puts around the notice.
func usingOpenAIOfficial(s settings.Settings) bool {
	d := settings.Defaults()
	if s.APIURL != d.APIURL {
		return false
	}
	return s.Provider == "ChatGPT" || s.Provider == d.Provider
}

// fetchTraceLoc asks OpenAI's CDN where this machine is; "" when it
// cannot be reached.
func fetchTraceLoc(ctx context.Context, client *http.Client, url string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Cache-Control", "no-store")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return ""
	}
	return parseTraceLoc(string(body))
}

// checkIP runs the check again when the provider or API URL changed, as
// the Tauri notice does when the settings close.
func (a *App) checkIP(s settings.Settings) {
	st := &a.tr.ip
	key := s.Provider + "\x00" + s.APIURL
	if st.checkedFor == key {
		return
	}
	st.checkedFor, st.done, st.loc, st.closed = key, false, "", false
	if !usingOpenAIOfficial(s) {
		return
	}
	st.checking = true
	client := a.httpClient(s)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		loc := fetchTraceLoc(ctx, client, traceURL)
		a.post(func() {
			if st.checkedFor == key {
				st.checking, st.done, st.loc = false, true, loc
			}
		})
	}()
}

// ipNotice is base web's closeable Notification, negative when the
// country is not served and a warning when it is unknown.
func (a *App) ipNotice(c *ui.Context, p palette, s settings.Settings) {
	a.checkIP(s)
	st := &a.tr.ip
	if !usingOpenAIOfficial(s) || !st.done || st.closed || allowedCountries[st.loc] {
		return
	}
	msg := T("Country Not Detected")
	bg, fg := ui.RGB(255, 250, 240), ui.RGB(103, 77, 27)
	if p.dark {
		bg, fg = ui.RGB(84, 68, 34), ui.RGB(255, 243, 217)
	}
	if st.loc != "" {
		msg = T("Country Not Supported", st.loc)
		bg, fg = ui.RGB(255, 239, 237), ui.RGB(171, 19, 0)
		if p.dark {
			bg, fg = ui.RGB(90, 15, 7), ui.RGB(255, 225, 222)
		}
	}
	before, link, after := splitTransLink(msg)
	ui.Row(c.Key("ip-notice")).Margin(0, 0, 10, 0).Padding(12, 16).Gap(12).Radius(8).
		Background(bg).TextColor(fg).AlignItems(ui.Start).Role(ui.RoleAlert).
		Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: ui.CubicBezier(.23, 1, .32, 1),
			Enter: &ui.Motion{Opacity: 0, Y: -4}, ExitDuration: 150 * time.Millisecond}).Children(func() {
		ui.RichText(c, ui.Span{Text: before}).Grow(1).FontSize(14).LineHeight(1.43).Wrap().Children(func() {
			if link != "" {
				ui.Link(c.Key("ip-link"), link, supportedRegionsURL).Underline().TextColor(fg)
			}
			if after != "" {
				ui.Text(c, after)
			}
		})
		x := ui.Row(c.Key("ip-close")).Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(T("Close"))
		if x.Hovered() {
			x.Opacity(.7)
		}
		x.Children(func() { ui.Icon(c, riAiOutlineCloseCircle).Size(16, 16) })
		if x.Clicked() {
			st.closed = true
		}
	})
}

// splitTransLink splits a <Trans> string at its <0>link</0>.
func splitTransLink(s string) (before, link, after string) {
	i := strings.Index(s, "<0>")
	j := strings.Index(s, "</0>")
	if i < 0 || j < i {
		return s, "", ""
	}
	return s[:i], s[i+3 : j], s[j+4:]
}
