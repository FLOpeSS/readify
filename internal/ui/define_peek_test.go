package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"gioui.org/io/pointer"

	"github.com/sneto/reader/internal/dict"
)

type fakeDict struct {
	online bool
	asked  []string
}

func (f *fakeDict) Name() string { return "fake" }
func (f *fakeDict) Online() bool { return f.online }
func (f *fakeDict) Lookup(_ context.Context, word, _ string) ([]dict.Entry, error) {
	f.asked = append(f.asked, word)
	return []dict.Entry{{Word: word, PartOfSpeech: "noun", Definitions: []string{"meaning of " + word}}}, nil
}

// TestPopupShowsMeaning: a double-clicked word shows its first meaning in
// the popup from an offline dictionary, without asking any online one.
func TestPopupShowsMeaning(t *testing.T) {
	offline, online := &fakeDict{}, &fakeDict{online: true}
	old := peekDicts
	peekDicts = func() []dict.Dictionary {
		var out []dict.Dictionary
		for _, d := range []dict.Dictionary{offline, online} {
			if !d.Online() {
				out = append(out, d)
			}
		}
		return out
	}
	t.Cleanup(func() { peekDicts = old })

	h := newAppHarness(t)
	p, _, _ := wordOnScreen(t, h)
	for range 2 {
		h.pointer(pointer.Press, p)
		h.pointer(pointer.Release, p)
	}
	word := h.a.selectionWord()
	if word == "" {
		t.Fatal("no word selected")
	}
	for deadline := time.Now().Add(3 * time.Second); h.a.book.comfort.peek.text == "" && time.Now().Before(deadline); {
		h.frame()
		time.Sleep(10 * time.Millisecond)
	}
	if got := h.a.book.comfort.peek.text; !strings.Contains(got, "meaning of") {
		t.Errorf("popup meaning = %q, want the offline dictionary's", got)
	}
	if len(online.asked) > 0 {
		t.Errorf("an online dictionary was asked for %v before Define was pressed", online.asked)
	}
}
