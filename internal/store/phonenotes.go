package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"nogame/internal/model"
)

// Notes written on Voxel Study's phone app. The notes table there is the
// computer's, as last synced, and is never written by hand: what was
// written on the phone waits beside it (vs_phone_notes) until the computer
// has it, each with the words it was written over. The computer changes a
// note only where it still says just those words; one changed there
// meanwhile (or thrown away) is left as it is, and the phone's is kept as a
// note of its own. So nothing written on either is ever lost. A computer
// too old to know these is sent them again at each sync.

// NoteText is a note's words.
type NoteText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// PhoneNote is a note written or changed on a phone, as it is sent.
type PhoneNote struct {
	UID string `json:"uid"` // the note
	// Copy is the uid it is kept under if the note was changed meanwhile.
	Copy string `json:"copy"`
	NoteText
	// Was is the words the computer may have of it: those it was written
	// over, and those sent before without an answer. None: a new note.
	Was     []NoteText `json:"was"`
	Created int64      `json:"created"` // unix seconds
	Updated int64      `json:"updated"`
}

// ErrEmptyPhoneNote: a note needs something written in it.
var ErrEmptyPhoneNote = errors.New("a note needs a title or some text")

func (t NoteText) empty() bool {
	return strings.TrimSpace(t.Title) == "" && strings.TrimSpace(t.Body) == ""
}

// ---- The phone.

const keptNoteKey = "phone.notes.kept" // the name of a note kept beside the computer's, still to tell of

func (s *Store) makePhoneNotes() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS vs_phone_notes (
		uid TEXT PRIMARY KEY, copy TEXT NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL, was TEXT NOT NULL,
		created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL) WITHOUT ROWID`)
	return err
}

// HasPhoneNotes reports whether this is a phone notes are written on.
func (s *Store) HasPhoneNotes() (bool, error) { return s.hasTable("vs_phone_notes") }

// ShownNote is a note as the phone shows it: the computer's, or what was
// written here since.
type ShownNote struct {
	UID string
	model.Note
	Waiting bool // the computer hasn't it yet
}

const shownNotes = `SELECT n.uid, coalesce(p.title, n.title), coalesce(p.body, n.body), n.pinned, coalesce(p.created_at, n.created_at), coalesce(p.updated_at, n.updated_at), p.uid IS NOT NULL
	FROM notes n LEFT JOIN vs_phone_notes p ON p.uid = n.uid WHERE n.deleted_at IS NULL OR p.uid IS NOT NULL
	UNION ALL SELECT p.uid, p.title, p.body, 0, p.created_at, p.updated_at, 1 FROM vs_phone_notes p WHERE NOT EXISTS (SELECT 1 FROM notes n WHERE n.uid = p.uid)`

// ShownNotes are the notes the phone shows, in the desktop's order.
func (s *Store) ShownNotes() ([]ShownNote, error) {
	rows, err := s.db.Query(`SELECT * FROM (` + shownNotes + `) ORDER BY 4 DESC, 6 DESC, 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShownNote
	for rows.Next() {
		var n ShownNote
		var created, updated int64
		if err := rows.Scan(&n.UID, &n.Title, &n.Body, &n.Pinned, &created, &updated, &n.Waiting); err != nil {
			return nil, err
		}
		n.CreatedAt, n.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
		out = append(out, n)
	}
	return out, rows.Err()
}

// WritePhoneNote keeps what was written on the phone, over the words was
// (nil: a new note), until the computer has it.
func (s *Store) WritePhoneNote(uid string, was *NoteText, now NoteText, at time.Time) error {
	if now.empty() {
		return ErrEmptyPhoneNote
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Waiting already: it is written on, over the same words of the computer's.
	res, err := tx.Exec(`UPDATE vs_phone_notes SET title = ?, body = ?, updated_at = ? WHERE uid = ?`, now.Title, now.Body, at.Unix(), uid)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		over, created := []NoteText{}, at.Unix()
		if was != nil {
			over = append(over, *was)
			err := tx.QueryRow(`SELECT created_at FROM notes WHERE uid = ?`, uid).Scan(&created)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO vs_phone_notes (uid, copy, title, body, was, created_at, updated_at) VALUES (?, lower(hex(randomblob(16))), ?, ?, ?, ?, ?)`,
			uid, now.Title, now.Body, noteTexts(over), created, at.Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func noteTexts(t []NoteText) string {
	b, _ := json.Marshal(t)
	return string(b)
}

// PhoneNotes are the notes waiting for the computer.
func (s *Store) PhoneNotes() ([]PhoneNote, error) {
	rows, err := s.db.Query(`SELECT uid, copy, title, body, was, created_at, updated_at FROM vs_phone_notes ORDER BY updated_at, uid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PhoneNote
	for rows.Next() {
		var n PhoneNote
		var was string
		if err := rows.Scan(&n.UID, &n.Copy, &n.Title, &n.Body, &was, &n.Created, &n.Updated); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(was), &n.Was); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// SendingPhoneNote notes, before n is sent, that the computer may have its
// words from now on: the answer may never come.
func (s *Store) SendingPhoneNote(n PhoneNote) error {
	if slices.Contains(n.Was, n.NoteText) {
		return nil
	}
	_, err := s.db.Exec(`UPDATE vs_phone_notes SET was = ? WHERE uid = ?`, noteTexts(append(slices.Clone(n.Was), n.NoteText)), n.UID)
	return err
}

// PhoneNoteTaken: the computer has n. Written on since it was sent, it
// waits still. kept: it is there as a note of its own, to be told of.
func (s *Store) PhoneNoteTaken(n PhoneNote, kept bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM vs_phone_notes WHERE uid = ? AND title = ? AND body = ?`, n.UID, n.Title, n.Body); err != nil {
		return err
	}
	if kept {
		if _, err := tx.Exec(setPhoneKV, keptNoteKey, model.Note{Title: n.Title, Body: n.Body}.Name()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// KeptNote is the name of a note kept beside the computer's since it was
// last asked for ("": none).
func (s *Store) KeptNote() (string, error) {
	name, err := s.phoneKV(keptNoteKey)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`DELETE FROM vs_kv WHERE key = ?`, keptNoteKey)
	return name, err
}

// ---- The computer.

// copied is the words of a note kept beside the one it was written over.
func (t NoteText) copied() NoteText {
	return NoteText{Title: model.Note{Title: t.Title, Body: t.Body}.Name() + " (from the phone)", Body: t.Body}
}

// TakePhoneNote writes a note from a phone, and returns the uid it is kept
// under: n.UID, or another where that note was changed here meanwhile, or
// thrown away ("": nothing is written in it).
func (s *Store) TakePhoneNote(n PhoneNote, now time.Time) (uid string, err error) {
	if n.UID == "" || n.empty() {
		return "", nil
	}
	n.Updated = min(n.Updated, now.Unix()) // the phone's clock may be ahead
	n.Created = min(n.Created, n.Updated)
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	uid, ok, err := placeNote(tx, n)
	if err == nil && !ok {
		n.NoteText = n.copied()
		for i, w := range n.Was {
			n.Was[i] = w.copied()
		}
		if n.UID = n.Copy; n.UID != "" {
			uid, ok, err = placeNote(tx, n)
		}
	}
	if err == nil && !ok { // (the copy was changed here too)
		if err = tx.QueryRow(`SELECT lower(hex(randomblob(16)))`).Scan(&n.UID); err == nil {
			uid, _, err = placeNote(tx, n)
		}
	}
	if err != nil {
		return "", err
	}
	return uid, tx.Commit()
}

// placeNote writes n under its own uid, if the note there says only what
// the phone knew. ok false: it doesn't, and nothing is written.
func placeNote(tx *sql.Tx, n PhoneNote) (uid string, ok bool, err error) {
	var id int64
	var here NoteText
	var trashed bool
	err = tx.QueryRow(`SELECT id, title, body, deleted_at IS NOT NULL FROM notes WHERE uid = ?`, n.UID).Scan(&id, &here.Title, &here.Body, &trashed)
	if errors.Is(err, sql.ErrNoRows) {
		var gone bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM sync_changes WHERE tbl = 'notes' AND uid = ? AND op = 'delete')`, n.UID).Scan(&gone); err != nil {
			return "", false, err
		}
		if gone {
			return "", false, nil
		}
		_, err = tx.Exec(`INSERT INTO notes (uid, title, body, pinned, created_at, updated_at) VALUES (?, ?, ?, 0, ?, ?)`, n.UID, n.Title, n.Body, n.Created, n.Updated)
		return n.UID, err == nil, err
	}
	switch {
	case err != nil:
		return "", false, err
	case trashed:
		return "", false, nil
	case here == n.NoteText:
		return n.UID, true, nil
	case !slices.Contains(n.Was, here):
		return "", false, nil
	}
	_, err = tx.Exec(`UPDATE notes SET title = ?, body = ?, updated_at = max(updated_at, ?) WHERE id = ?`, n.Title, n.Body, n.Updated, id)
	return n.UID, err == nil, err
}
