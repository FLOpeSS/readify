package ocr

import (
	"bytes"
	"strconv"
	"strings"
)

// pageLog reads OCRmyPDF's verbose log (-v1) as it is written. Lines about
// one page start with its number ("   12 Grafting"); a page is done when its
// text is grafted onto it, or when it is skipped because it has text. It
// also keeps the last line, which explains a failure.
type pageLog struct {
	progress Progress
	partial  []byte
	done     map[int]bool
	last     string
}

func (l *pageLog) Write(p []byte) (int, error) {
	l.partial = append(l.partial, p...)
	for {
		i := bytes.IndexByte(l.partial, '\n')
		if i < 0 {
			break
		}
		l.line(string(l.partial[:i]))
		l.partial = l.partial[i+1:]
	}
	return len(p), nil
}

func (l *pageLog) line(s string) {
	if t := strings.TrimSpace(s); t != "" {
		l.last = t
	}
	page, msg, ok := pageLine(s)
	if !ok || l.done[page] {
		return
	}
	if !strings.HasPrefix(msg, "Grafting") && !strings.Contains(msg, "skipping all processing") {
		return
	}
	if l.done == nil {
		l.done = map[int]bool{}
	}
	l.done[page] = true
	if l.progress != nil {
		l.progress(len(l.done))
	}
}

// pageLine splits "   12 Grafting" into the page number and the message.
func pageLine(s string) (int, string, bool) {
	t := strings.TrimLeft(s, " ")
	if len(t) == len(s) { // page lines are indented
		return 0, "", false
	}
	num, msg, ok := strings.Cut(t, " ")
	if !ok {
		return 0, "", false
	}
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 {
		return 0, "", false
	}
	return n, msg, true
}
