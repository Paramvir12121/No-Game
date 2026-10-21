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

// ErrEmptyNote: a note is made only once something is written in it.
var ErrEmptyNote = errors.New("a note needs a title or some text")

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

// NewNote makes a note, with something in it: an empty note isn't kept
// (ErrEmptyNote).
func (s *Service) NewNote(title, body string) (model.Note, error) {
	now := s.now()
	n := model.Note{Title: strings.TrimSpace(title), Body: body, CreatedAt: now, UpdatedAt: now}
	if n.Empty() {
		return n, ErrEmptyNote
	}
	n, err := s.st.AddNote(n)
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

// DropIfEmpty deletes a note, for good, if all was erased from it (a note
// is only kept with something in it), and reports whether it did.
func (s *Service) DropIfEmpty(id int64) (bool, error) {
	n, err := s.Note(id)
	if err != nil || !n.Empty() || !n.DeletedAt.IsZero() {
		return false, err
	}
	return true, s.DeleteNote(id)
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
// noteTrashDays, and any left empty (at start-up).
func (s *Service) purgeOldNotes() {
	empty := 0
	if ns, err := s.st.Notes("", false); err == nil {
		for _, n := range ns {
			if n.Empty() {
				if err := s.st.DeleteNote(n.ID); err != nil {
					s.log.Warn("deleting an empty note", "err", err)
					continue
				}
				empty++
			}
		}
	}
	old, err := s.st.PurgeNotes(s.now().AddDate(0, 0, -noteTrashDays))
	if err != nil {
		s.log.Warn("emptying old notes from the trash", "err", err)
	}
	if old > 0 {
		s.log.Info("deleted notes left in the trash", "notes", old, "days", noteTrashDays)
	}
	if old+empty > 0 {
		s.emit(Event{Kind: EvNotes})
	}
}
