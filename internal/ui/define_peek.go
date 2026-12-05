package ui

import (
	"context"
	"strings"
	"time"

	"github.com/sneto/reader/internal/dict"
)

// A single selected word shows its first meaning right in the selection
// popup, as Kindle and Apple Books do, so a quick look needs no click.
// Only offline (StarDict) dictionaries are asked: nothing is sent online
// until the reader presses Define.

type peekState struct {
	word string
	text string // first meaning, "" while looking or when none
	ch   chan peekResult
}

type peekResult struct{ word, text string }

// peekDicts returns the offline dictionaries (a variable for tests).
var peekDicts = func() []dict.Dictionary {
	var out []dict.Dictionary
	for _, d := range loadDicts() {
		if !d.Online() {
			out = append(out, d)
		}
	}
	return out
}

// peekDefinition starts an offline lookup of word unless it is the one
// already shown or looked up.
func (a *App) peekDefinition(word string) {
	p := &a.book.comfort.peek
	if word == p.word {
		return
	}
	p.word, p.text = word, ""
	ds := peekDicts()
	if word == "" || len(ds) == 0 {
		return
	}
	p.ch = make(chan peekResult, 1)
	ch, lang, inv := p.ch, a.bookLang(), a.invalidate
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		entries, _, err := dict.Lookup(ctx, ds, word, lang)
		text := ""
		if err == nil {
			text = firstSense(entries)
		}
		ch <- peekResult{word, text}
		inv()
	}()
}

// pollPeek takes a finished lookup.
func (a *App) pollPeek() {
	p := &a.book.comfort.peek
	select {
	case r := <-p.ch:
		if r.word == p.word {
			p.text = r.text
		}
	default:
	}
}

// firstSense is the first definition, with its part of speech.
func firstSense(entries []dict.Entry) string {
	for _, e := range entries {
		for _, d := range e.Definitions {
			if d = strings.TrimSpace(d); d != "" {
				if e.PartOfSpeech != "" {
					return e.PartOfSpeech + " · " + d
				}
				return d
			}
		}
	}
	return ""
}
