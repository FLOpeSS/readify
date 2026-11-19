package speech

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestEspeakSynthesize(t *testing.T) {
	if _, err := exec.LookPath("espeak-ng"); err != nil {
		t.Skip("espeak-ng not installed")
	}
	out := filepath.Join(t.TempDir(), "s.wav")
	e := Espeak{Voice: func(string) string { return "pt-br" }}
	start := time.Now()
	if err := e.Synthesize(context.Background(), "Deixa lá dizer Pascal que o homem é um caniço pensante.", "pt", 1, out); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(out)
	if err != nil || st.Size() < 10000 {
		t.Fatalf("expected a WAV file, got %v %v", st, err)
	}
	b, _ := os.ReadFile(out)
	if string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		t.Fatalf("not a WAV file: %q", b[:12])
	}
	t.Logf("synthesized %d bytes in %v", st.Size(), time.Since(start))
}

// fakeEngine writes a tiny file; fakeSource has 5 sentences on 2 pages.
type fakeEngine struct{}

func (fakeEngine) Name() string { return "fake" }
func (fakeEngine) Synthesize(ctx context.Context, text, lang string, rate float64, out string) error {
	return os.WriteFile(out, []byte(text), 0o644)
}

type fakeSource struct{}

func (fakeSource) Text(r Ref) string { return "sentence" }
func (fakeSource) Next(r Ref) (Ref, bool) {
	switch {
	case r.Page == 0 && r.Start < 20:
		return Ref{0, r.Start + 10, r.Start + 20}, true
	case r.Page == 0:
		return Ref{1, 0, 10}, true
	case r.Start < 10:
		return Ref{1, r.Start + 10, r.Start + 20}, true
	}
	return Ref{}, false
}

func TestNarratorReadsInOrderAndStops(t *testing.T) {
	var mu sync.Mutex
	var played []Ref
	var blockAt = Ref{1, 0, 10}
	release := make(chan struct{})
	play = func(ctx context.Context, wav string) error {
		if _, err := os.Stat(wav); err != nil {
			t.Errorf("played a missing file: %v", err)
		}
		return nil
	}
	defer func() { play = playWAV }()

	stopped := make(chan error, 1)
	n := &Narrator{Engine: fakeEngine{}, Lang: "pt"}
	n.OnSentence = func(r Ref) {
		mu.Lock()
		played = append(played, r)
		mu.Unlock()
		if r == blockAt {
			<-release
		}
	}
	n.OnStop = func(err error) { stopped <- err }
	defer n.Close()

	// 1. reads to the end of the book in order
	blockAt = Ref{-1, 0, 0}
	n.Start(fakeSource{}, Ref{0, 0, 10})
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	want := []Ref{{0, 0, 10}, {0, 10, 20}, {0, 20, 30}, {1, 0, 10}, {1, 10, 20}}
	mu.Lock()
	if len(played) != len(want) {
		t.Fatalf("played %v, want %v", played, want)
	}
	for i := range want {
		if played[i] != want[i] {
			t.Fatalf("played %v, want %v", played, want)
		}
	}
	played = nil
	mu.Unlock()

	// 2. Stop while playing ends promptly without an error
	blockAt = Ref{1, 0, 10}
	play = func(ctx context.Context, wav string) error { <-ctx.Done(); return ctx.Err() }
	n.Start(fakeSource{}, Ref{0, 20, 30})
	time.Sleep(50 * time.Millisecond)
	if !n.Playing() || n.Current() != (Ref{0, 20, 30}) {
		t.Fatalf("should be playing the first sentence, current %v", n.Current())
	}
	close(release)
	n.Stop()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("stop reported %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("narrator did not stop")
	}
	if n.Playing() {
		t.Error("still playing after Stop")
	}
}

// slowEngine blocks until cancelled, like a slow Piper run.
type slowEngine struct{ started chan struct{} }

func (slowEngine) Name() string { return "slow" }
func (e slowEngine) Synthesize(ctx context.Context, text, lang string, rate float64, out string) error {
	close(e.started)
	<-ctx.Done()
	time.Sleep(50 * time.Millisecond) // still busy shortly after cancellation
	return ctx.Err()
}

type countingSource struct {
	mu    sync.Mutex
	calls int
	after bool // Text called after Stop returned
	done  bool
}

func (s *countingSource) Text(r Ref) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.done {
		s.after = true
	}
	return "text"
}
func (s *countingSource) Next(r Ref) (Ref, bool) { return Ref{r.Page, r.End, r.End + 10}, true }

func TestStopWaitsForSynthesis(t *testing.T) {
	e := slowEngine{started: make(chan struct{})}
	src := &countingSource{}
	stops := 0
	n := &Narrator{Engine: e, OnStop: func(error) { stops++ }}
	defer n.Close()
	n.Start(src, Ref{0, 0, 10})
	<-e.started
	n.Stop()
	src.mu.Lock()
	src.done = true
	src.mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	src.mu.Lock()
	defer src.mu.Unlock()
	if src.after {
		t.Error("the source was used after Stop returned")
	}
	if stops != 1 {
		t.Errorf("OnStop called %d times before/at Stop, want 1", stops)
	}
}
