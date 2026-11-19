// Package speech reads text aloud sentence by sentence using an external
// speech synthesizer (Piper when installed, otherwise espeak-ng) and an
// audio player (pw-play, paplay or aplay).
//
// The Narrator asks its caller for the next sentence, synthesizes it while
// the previous one is still playing (so there are no gaps), and reports
// which sentence is being spoken so the UI can highlight it.
package speech

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Engine turns text into a WAV file.
type Engine interface {
	Name() string
	// Synthesize writes speech for text to a WAV file at out. rate 1.0 is
	// the normal speed. lang is an ISO 639-1 code with optional region.
	Synthesize(ctx context.Context, text, lang string, rate float64, out string) error
}

// Espeak uses espeak-ng. Voice picks the espeak voice for a language.
type Espeak struct {
	Voice func(lang string) string
}

func (e Espeak) Name() string { return "eSpeak NG" }

func (e Espeak) Synthesize(ctx context.Context, text, lang string, rate float64, out string) error {
	voice := "en-us"
	if e.Voice != nil {
		voice = e.Voice(lang)
	}
	wpm := int(175 * rate)
	cmd := exec.CommandContext(ctx, "espeak-ng", "-v", voice, "-s", strconv.Itoa(wpm), "-w", out, "--", text)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("espeak-ng: %v: %s", err, strings.TrimSpace(string(b)))
	}
	return nil
}

// Piper uses the Piper neural synthesizer with one voice model per
// language, found in PiperVoiceDir.
type Piper struct {
	Bin    string            // path of the piper executable
	Models map[string]string // language prefix ("pt", "en") -> .onnx model
}

func (p Piper) Name() string { return "Piper" }

// Model returns the voice model for lang, if any.
func (p Piper) Model(lang string) (string, bool) {
	if m, ok := p.Models[strings.ToLower(lang)]; ok {
		return m, true
	}
	base, _, _ := strings.Cut(strings.ToLower(lang), "-")
	m, ok := p.Models[base]
	return m, ok
}

func (p Piper) Synthesize(ctx context.Context, text, lang string, rate float64, out string) error {
	model, ok := p.Model(lang)
	if !ok {
		return fmt.Errorf("no Piper voice for %q", lang)
	}
	// length_scale > 1 is slower speech.
	cmd := exec.CommandContext(ctx, p.Bin, "--model", model, "--output_file", out,
		"--length_scale", strconv.FormatFloat(1/rate, 'f', 2, 64))
	cmd.Stdin = strings.NewReader(text)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("piper: %v: %s", err, strings.TrimSpace(string(b)))
	}
	return nil
}

// PiperVoiceDir is where Piper voice models (*.onnx with their .json) are
// looked for: $XDG_DATA_HOME/piper-voices or ~/.local/share/piper-voices.
func PiperVoiceDir() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "piper-voices")
}

// FindPiper returns a Piper engine when the executable and at least one
// voice model exist. Model files are named like "pt_BR-faber-medium.onnx";
// the part before "_" or "-" is the language.
func FindPiper() (Piper, bool) {
	bin, err := exec.LookPath("piper")
	if err != nil {
		if bin, err = exec.LookPath("piper-tts"); err != nil {
			return Piper{}, false
		}
	}
	models, _ := filepath.Glob(filepath.Join(PiperVoiceDir(), "*.onnx"))
	if len(models) == 0 {
		return Piper{}, false
	}
	p := Piper{Bin: bin, Models: map[string]string{}}
	for _, m := range models {
		name := strings.ToLower(filepath.Base(m))
		region, _, _ := strings.Cut(name, "-")        // "pt_br"
		region = strings.ReplaceAll(region, "_", "-") // "pt-br"
		lang, _, _ := strings.Cut(region, "-")        // "pt"
		if _, ok := p.Models[region]; !ok {
			p.Models[region] = m
		}
		if _, ok := p.Models[lang]; !ok {
			p.Models[lang] = m
		}
	}
	return p, true
}

// Fallback uses the first engine and falls back to the second when the
// first fails (e.g. Piper has no voice for the book's language).
type Fallback struct{ Primary, Secondary Engine }

func (f Fallback) Name() string { return f.Primary.Name() }

func (f Fallback) Synthesize(ctx context.Context, text, lang string, rate float64, out string) error {
	if err := f.Primary.Synthesize(ctx, text, lang, rate, out); err == nil || ctx.Err() != nil {
		return err
	}
	return f.Secondary.Synthesize(ctx, text, lang, rate, out)
}

// DefaultEngine picks Piper when installed with voices, else espeak-ng.
// It returns an error when no synthesizer is installed.
func DefaultEngine(voice func(lang string) string) (Engine, error) {
	_, espeakErr := exec.LookPath("espeak-ng")
	esp := Espeak{Voice: voice}
	if p, ok := FindPiper(); ok {
		if espeakErr == nil {
			return Fallback{Primary: p, Secondary: esp}, nil
		}
		return p, nil
	}
	if espeakErr == nil {
		return esp, nil
	}
	return nil, errors.New("no speech synthesizer found: install espeak-ng or piper")
}

// play plays a WAV file; a variable so tests can run silently.
var play = playWAV

// playWAV plays a WAV file and blocks until it ends or ctx is cancelled.
func playWAV(ctx context.Context, wav string) error {
	for _, p := range [][]string{{"pw-play"}, {"paplay"}, {"aplay", "-q"}} {
		if _, err := exec.LookPath(p[0]); err != nil {
			continue
		}
		cmd := exec.CommandContext(ctx, p[0], append(p[1:], wav)...)
		err := cmd.Run()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	return errors.New("no audio player found: install pipewire-utils, pulseaudio-utils or alsa-utils")
}

// ---------------------------------------------------------------- narrator

// Ref identifies a sentence: characters [Start, End) of a page.
type Ref struct {
	Page, Start, End int
}

// Source supplies sentences to read. It is called from the narrator's
// goroutine and must be safe for that.
type Source interface {
	// Text returns what to say for a sentence.
	Text(r Ref) string
	// Next returns the sentence after r, or false at the end of the book.
	Next(r Ref) (Ref, bool)
}

// Narrator reads sentences aloud one after another.
type Narrator struct {
	Engine Engine
	Lang   string
	// OnSentence is called when a sentence starts playing; OnStop when
	// reading ends (at the end of the book, on Stop/Pause, or on error).
	OnSentence func(Ref)
	OnStop     func(err error)

	mu      sync.Mutex
	rate    float64
	cancel  context.CancelFunc
	done    chan struct{}
	current Ref
	playing bool
	tmpDir  string
	runs    int // numbers runs, so their audio files never collide
}

// Rate returns the speech rate (1.0 = normal).
func (n *Narrator) Rate() float64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.rate == 0 {
		return 1
	}
	return n.rate
}

// SetRate changes the speed from the next sentence on.
func (n *Narrator) SetRate(r float64) {
	n.mu.Lock()
	n.rate = min(max(r, 0.5), 3)
	n.mu.Unlock()
}

// Playing reports whether the narrator is reading.
func (n *Narrator) Playing() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.playing
}

// Current is the sentence being (or last) spoken.
func (n *Narrator) Current() Ref {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.current
}

// Start reads from sentence r on, stopping any reading in progress.
func (n *Narrator) Start(src Source, r Ref) {
	n.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	n.mu.Lock()
	n.cancel, n.done, n.current, n.playing = cancel, done, r, true
	if n.tmpDir == "" {
		n.tmpDir, _ = os.MkdirTemp("", "reader-speech-")
	}
	dir := n.tmpDir
	n.runs++
	run := n.runs
	n.mu.Unlock()
	go n.run(ctx, done, src, r, dir, run)
}

// Stop ends reading and waits until playback has stopped.
func (n *Narrator) Stop() {
	n.mu.Lock()
	cancel, done := n.cancel, n.done
	n.cancel, n.done = nil, nil
	n.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// Close stops reading and removes temporary audio files.
func (n *Narrator) Close() {
	n.Stop()
	n.mu.Lock()
	dir := n.tmpDir
	n.tmpDir = ""
	n.mu.Unlock()
	if dir != "" {
		os.RemoveAll(dir)
	}
}

type synthResult struct {
	ref  Ref
	path string
	err  error
}

func (n *Narrator) run(ctx context.Context, done chan struct{}, src Source, r Ref, dir string, run int) {
	var err error
	// Synthesis goroutines read the book through src; Stop must not return
	// while one still runs, or the caller could close the document under it.
	var synthWG sync.WaitGroup
	defer func() {
		synthWG.Wait()
		n.mu.Lock()
		n.playing = false
		n.mu.Unlock()
		// Report before signalling done, so after Stop returns no stale
		// OnStop from this run can arrive.
		if n.OnStop != nil {
			if ctx.Err() != nil {
				err = nil // stopped on purpose
			}
			n.OnStop(err)
		}
		close(done)
	}()

	slot := 0
	synth := func(ref Ref) <-chan synthResult {
		ch := make(chan synthResult, 1)
		slot++
		path := filepath.Join(dir, fmt.Sprintf("r%d-s%d.wav", run, slot%3))
		synthWG.Add(1)
		go func() {
			defer synthWG.Done()
			if ctx.Err() != nil {
				ch <- synthResult{ref: ref, err: ctx.Err()}
				return
			}
			text := src.Text(ref)
			if strings.TrimSpace(text) == "" {
				ch <- synthResult{ref: ref}
				return
			}
			e := n.Engine.Synthesize(ctx, text, n.Lang, n.Rate(), path)
			ch <- synthResult{ref, path, e}
		}()
		return ch
	}

	pending := synth(r)
	for {
		res := <-pending
		if ctx.Err() != nil {
			return
		}
		if res.err != nil {
			err = res.err
			return
		}
		// Prepare the next sentence while this one plays.
		next, more := src.Next(res.ref)
		if more {
			pending = synth(next)
		}
		if res.path != "" {
			n.mu.Lock()
			n.current = res.ref
			n.mu.Unlock()
			if n.OnSentence != nil {
				n.OnSentence(res.ref)
			}
			if e := play(ctx, res.path); e != nil {
				if ctx.Err() == nil {
					err = e
				}
				return
			}
		}
		if !more {
			return
		}
	}
}
