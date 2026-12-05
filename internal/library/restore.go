package library

import (
	"encoding/json"
	"errors"
)

// RestoreAnnotation puts back an annotation that was deleted, with its
// ID and times, so an undo leaves no trace (the Highlights view sorts by
// creation, and a restored highlight keeps its place).
func (db *DB) RestoreAnnotation(a Annotation) error {
	if a.ID == 0 {
		return errors.New("restore needs the annotation's ID")
	}
	rects := "[]"
	if a.Kind == AnnotHighlight {
		b, err := json.Marshal(a.Rects)
		if err != nil {
			return err
		}
		rects = string(b)
	}
	_, err := db.db.Exec(`
		INSERT INTO annotations (`+annotationCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, cleanPath(a.Path), int(a.Kind), a.Page, a.Start, a.End, rects, a.Text, a.Note, int(a.Color),
		timeToNano(a.Created), timeToNano(a.Updated))
	return err
}
