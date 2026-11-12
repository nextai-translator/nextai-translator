package tts

import (
	"context"
	"io"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
)

// Options is what Speak reads.
type Options struct {
	Text string
	// Lang is the app's language code: en, zh-Hans, zh-Hant, yue or lzh.
	Lang string
	// Rate is the speed, 1 normal (0.1–2).
	Rate float64
	// Volume is a gain, 0–1.
	Volume float64
	// Client downloads the models; nil for http.DefaultClient.
	Client *http.Client
	// OnStart is called once, when the first piece is ready to sound.
	OnStart func()
	// OnWord is called as each word starts to sound, about, with its
	// index among the words of Segment, counted over the pieces the text
	// is read in (SplitText) one after another, as the Tauri app's
	// onWordBoundary is. Translator.tsx finds the word with
	// Segment(text)[i], the i-th word of the text read.
	OnWord func(index int)
}

const (
	lookahead       = 3
	silence         = 0.01
	highlightLead   = 100 * time.Millisecond
	stopRamp        = 30 * time.Millisecond
	boundaryPollGap = 15 * time.Millisecond
)

var (
	activeMu sync.Mutex
	active   *context.CancelFunc
)

// synthesize is Synthesize, which tests replace.
var synthesize = Synthesize

// piece is a synthesized piece of the text.
type piece struct {
	index   int
	samples []float32
	rate    int
}

// Speak reads o.Text with the local models, a piece at a time with the
// next ones synthesized while one plays, and returns when it has been
// read, or when ctx is done, which stops it within a few milliseconds and
// returns ctx's error. A Speak stops the one before it. Pieces that fail
// are skipped; when none could be read, Speak returns the last error.
func Speak(ctx context.Context, o Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	mine := &cancel
	activeMu.Lock()
	if active != nil {
		(*active)()
	}
	active = mine
	activeMu.Unlock()
	defer func() {
		activeMu.Lock()
		if active == mine {
			active = nil
		}
		activeMu.Unlock()
	}()

	chunks := SplitText(o.Text)
	if len(chunks) == 0 {
		return nil
	}
	offsets := make([]int, len(chunks))
	n := 0
	for i, c := range chunks {
		offsets[i] = n
		n += len(Words(c))
	}

	pieces := make(chan piece, lookahead-1)
	var lastErr error
	go func() {
		defer close(pieces)
		for i, c := range chunks {
			if ctx.Err() != nil {
				return
			}
			s, r, err := synthesize(ctx, o.Client, c, o.Lang, o.Rate)
			if err != nil {
				lastErr = err
				continue
			}
			select {
			case pieces <- piece{i, s, r}:
			case <-ctx.Done():
				return
			}
		}
	}()

	var first piece
	select {
	case p, ok := <-pieces:
		if !ok {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// The channel's close orders lastErr's write before this.
			return lastErr
		}
		first = p
	case <-ctx.Done():
		return ctx.Err()
	}

	d := &decoder{ctx: ctx, rate: first.rate, pieces: pieces, chunks: chunks, offsets: offsets, words: o.OnWord != nil}
	d.queue(first)
	player := audio.NewPlayer(d)
	player.SetVolume(min(max(o.Volume, 0), 1))
	done := make(chan struct{})
	var once sync.Once
	player.OnEnd(func() { once.Do(func() { close(done) }) })
	player.Play()
	if o.OnStart != nil {
		o.OnStart()
	}

	ticker := time.NewTicker(boundaryPollGap)
	defer ticker.Stop()
	fired := 0
	fire := func() {
		if o.OnWord == nil {
			return
		}
		at := player.Position() + highlightLead
		for _, m := range d.marksUntil(fired, at) {
			if ctx.Err() != nil {
				return
			}
			o.OnWord(m.word)
			fired++
		}
	}
	for {
		select {
		case <-done:
			fire()
			player.Close()
			return nil
		case <-ctx.Done():
			player.SetVolume(0)
			time.Sleep(stopRamp)
			player.Close()
			return ctx.Err()
		case <-ticker.C:
			fire()
		}
	}
}

// mark is when a word starts, in the player's time.
type mark struct {
	at   time.Duration
	word int
}

// decoder plays the pieces one after another, gaplessly, at the first
// one's sample rate.
type decoder struct {
	ctx    context.Context
	rate   int
	pieces <-chan piece

	chunks  []string
	offsets []int
	words   bool

	cur   []float32
	frame int64 // frames returned so far

	mu    sync.Mutex
	marks []mark
}

// queue makes p the piece Read returns next, and notes when its words
// start: over its audible part, by their weights, as getAudibleWindow and
// getSpeechWordStarts.
func (d *decoder) queue(p piece) {
	s := resample(p.samples, p.rate, d.rate)
	d.cur = s
	if !d.words {
		return
	}
	start := 0
	for start < len(s) && math.Abs(float64(s[start])) < silence {
		start++
	}
	end := len(s)
	for end > start && math.Abs(float64(s[end-1])) < silence {
		end--
	}
	rate := float64(d.rate)
	base := float64(d.frame)/rate + float64(start)/rate
	span := max(0.05, float64(end-start)/rate)
	d.mu.Lock()
	for i, f := range WordStarts(d.chunks[p.index]) {
		at := time.Duration((base + span*f) * float64(time.Second))
		d.marks = append(d.marks, mark{at, d.offsets[p.index] + i})
	}
	d.mu.Unlock()
}

// marksUntil returns the marks after the first from that are due by at.
func (d *decoder) marksUntil(from int, at time.Duration) []mark {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []mark
	for i := from; i < len(d.marks) && d.marks[i].at <= at; i++ {
		out = append(out, d.marks[i])
	}
	return out
}

func (d *decoder) SampleRate() int { return d.rate }
func (d *decoder) Channels() int   { return 1 }
func (d *decoder) Len() int64      { return -1 }

func (d *decoder) SetPosition(frame int64) error { return nil }

// Read returns what is left of the piece playing, waiting for the next
// one when it is over; the player sounds silence meanwhile, without
// moving on.
func (d *decoder) Read(buf []float32) (int, error) {
	for len(d.cur) == 0 {
		select {
		case p, ok := <-d.pieces:
			if !ok {
				return 0, io.EOF
			}
			d.queue(p)
		case <-d.ctx.Done():
			return 0, io.EOF
		}
	}
	n := copy(buf, d.cur)
	d.cur = d.cur[n:]
	d.frame += int64(n)
	return n, nil
}

// resample converts mono samples from rate from to rate to, linearly: the
// models' rates differ, and a text can go to both.
func resample(s []float32, from, to int) []float32 {
	if from == to || from <= 0 || len(s) == 0 {
		return s
	}
	n := int(int64(len(s)) * int64(to) / int64(from))
	out := make([]float32, n)
	step := float64(from) / float64(to)
	for i := range out {
		x := float64(i) * step
		j := int(x)
		if j+1 >= len(s) {
			out[i] = s[len(s)-1]
			continue
		}
		f := float32(x - float64(j))
		out[i] = s[j]*(1-f) + s[j+1]*f
	}
	return out
}
