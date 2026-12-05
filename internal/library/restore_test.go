package library

import (
	"path/filepath"
	"testing"
)

func TestRestoreAnnotation(t *testing.T) {
	db := newTestDB(t)
	path := filepath.Join(t.TempDir(), "undo.pdf")
	id := addHighlight(t, db, path, 3, 10, 20)
	if err := db.UpdateAnnotation(id, "a note", ColorBlue); err != nil {
		t.Fatal(err)
	}
	anns, _ := db.Annotations(path)
	before := anns[0]
	if err := db.DeleteAnnotation(id); err != nil {
		t.Fatal(err)
	}
	if err := db.RestoreAnnotation(before); err != nil {
		t.Fatal(err)
	}
	anns, _ = db.Annotations(path)
	if len(anns) != 1 {
		t.Fatalf("%d annotations after restore, want 1", len(anns))
	}
	got := anns[0]
	if got.ID != id || got.Note != "a note" || got.Color != ColorBlue || got.Start != 10 || len(got.Rects) != 1 ||
		!got.Created.Equal(before.Created) || !got.Updated.Equal(before.Updated) {
		t.Errorf("restored %+v, want %+v", got, before)
	}
}
