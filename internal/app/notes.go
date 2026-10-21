package app

import (
	"errors"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

// noteTrashDays is how long a note stays in the trash before it is
// deleted for good.
const noteTrashDays = 30

// ErrNoNote: the note was deleted for good (or never was).
var ErrNoNote = errors.New("that note no longer exists")

// Notes returns the notes, pinned first, then the most recently changed;
// with search, only those whose title or text holds it.
func (s *Service) Notes(search string) ([]model.Note, error) { return s.st.Notes(search, false) }

// TrashedNotes returns the notes in the trash, the latest put there first.
func (s *Service) TrashedNotes() ([]model.Note, error) { return s.st.Notes("", true) }

// Note returns one note (in the trash or not).
func (s *Service) Note(id int64) (model.Note, error) {
	n, err := s.st.Note(id)
	if errors.Is(err, store.ErrNotFound) {
		return n, ErrNoNote
	}
	return n, err
}

// NewNote makes a note.
func (s *Service) NewNote(title, body string) (model.Note, error) {
	now := s.now()
	n, err := s.st.AddNote(model.Note{Title: strings.TrimSpace(title), Body: body, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		return n, err
	}
	s.emit(Event{Kind: EvNotes})
	return n, nil
}

// SaveNote stores a note's title and text. It does nothing when neither
// changed, so the note keeps its place in the list (newest change first).
func (s *Service) SaveNote(id int64, title, body string) error {
	n, err := s.Note(id)
	if err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if n.Title == title && n.Body == body {
		return nil
	}
	n.Title, n.Body, n.UpdatedAt = title, body, s.now()
	return s.writeNote(n)
}

// PinNote pins a note at the top of the list, or unpins it.
func (s *Service) PinNote(id int64, pinned bool) error {
	n, err := s.Note(id)
	if err != nil || n.Pinned == pinned {
		return err
	}
	n.Pinned = pinned // the time stays: pinning isn't an edit
	return s.writeNote(n)
}

func (s *Service) writeNote(n model.Note) error {
	if err := s.st.SaveNote(n); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNoNote
		}
		return err
	}
	s.emit(Event{Kind: EvNotes})
	return nil
}

// TrashNote moves a note to the trash, where it stays noteTrashDays.
func (s *Service) TrashNote(id int64) error { return s.trashNote(id, s.now()) }

// RestoreNote takes a note out of the trash.
func (s *Service) RestoreNote(id int64) error { return s.trashNote(id, time.Time{}) }

func (s *Service) trashNote(id int64, at time.Time) error {
	if err := s.st.TrashNote(id, at); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNoNote
		}
		return err
	}
	s.emit(Event{Kind: EvNotes})
	return nil
}

// DeleteNote deletes a note for good.
func (s *Service) DeleteNote(id int64) error {
	if err := s.st.DeleteNote(id); err != nil {
		return err
	}
	s.emit(Event{Kind: EvNotes})
	return nil
}

// EmptyTrash deletes every note in the trash for good.
func (s *Service) EmptyTrash() error {
	if _, err := s.st.PurgeNotes(time.Time{}); err != nil {
		return err
	}
	s.emit(Event{Kind: EvNotes})
	return nil
}

// purgeOldNotes deletes the notes in the trash for longer than
// noteTrashDays (at start-up).
func (s *Service) purgeOldNotes() {
	n, err := s.st.PurgeNotes(s.now().AddDate(0, 0, -noteTrashDays))
	if err != nil {
		s.log.Warn("emptying old notes from the trash", "err", err)
		return
	}
	if n > 0 {
		s.log.Info("deleted notes left in the trash", "notes", n, "days", noteTrashDays)
		s.emit(Event{Kind: EvNotes})
	}
}
