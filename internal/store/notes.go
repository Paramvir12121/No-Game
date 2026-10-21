package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"nogame/internal/model"
)

const noteCols = `id, title, body, pinned, created_at, updated_at, deleted_at`

func scanNote(sc interface{ Scan(...any) error }) (model.Note, error) {
	var n model.Note
	var pinned int
	var created, updated int64
	var deleted sql.NullInt64
	if err := sc.Scan(&n.ID, &n.Title, &n.Body, &pinned, &created, &updated, &deleted); err != nil {
		return n, err
	}
	n.Pinned = pinned != 0
	n.CreatedAt, n.UpdatedAt, n.DeletedAt = time.Unix(created, 0), time.Unix(updated, 0), fromUnix(deleted)
	return n, nil
}

// AddNote stores a new note.
func (s *Store) AddNote(n model.Note) (model.Note, error) {
	res, err := s.db.Exec(`INSERT INTO notes (title, body, pinned, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		n.Title, n.Body, b2i(n.Pinned), n.CreatedAt.Unix(), n.UpdatedAt.Unix())
	if err != nil {
		return n, err
	}
	n.ID, err = res.LastInsertId()
	return n, err
}

// SaveNote stores a note's title, text, pin and last change.
func (s *Store) SaveNote(n model.Note) error {
	res, err := s.db.Exec(`UPDATE notes SET title = ?, body = ?, pinned = ?, updated_at = ? WHERE id = ?`,
		n.Title, n.Body, b2i(n.Pinned), n.UpdatedAt.Unix(), n.ID)
	if err != nil {
		return err
	}
	return mustAffect(res)
}

// Note returns one note, in the trash or not.
func (s *Store) Note(id int64) (model.Note, error) {
	n, err := scanNote(s.db.QueryRow(`SELECT `+noteCols+` FROM notes WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return n, ErrNotFound
	}
	return n, err
}

// Notes returns the notes outside the trash (or in it), pinned first, then
// the most recently changed. With search, only those whose title or text
// holds it (any case).
func (s *Store) Notes(search string, trash bool) ([]model.Note, error) {
	q := `SELECT ` + noteCols + ` FROM notes WHERE deleted_at IS NULL`
	if trash {
		q = `SELECT ` + noteCols + ` FROM notes WHERE deleted_at IS NOT NULL`
	}
	var args []any
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(strings.ToLower(search)) + "%"
		q += ` AND (lower(title) LIKE ? ESCAPE '\' OR lower(body) LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	if trash {
		q += ` ORDER BY deleted_at DESC, id DESC`
	} else {
		q += ` ORDER BY pinned DESC, updated_at DESC, id DESC`
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Note
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// TrashNote moves a note to the trash at at (a zero at takes it out).
func (s *Store) TrashNote(id int64, at time.Time) error {
	res, err := s.db.Exec(`UPDATE notes SET deleted_at = ? WHERE id = ?`, unix(at), id)
	if err != nil {
		return err
	}
	return mustAffect(res)
}

// DeleteNote deletes a note for good.
func (s *Store) DeleteNote(id int64) error {
	_, err := s.db.Exec(`DELETE FROM notes WHERE id = ?`, id)
	return err
}

// PurgeNotes deletes for good the notes put in the trash before before
// (all of the trash with a zero before), and says how many.
func (s *Store) PurgeNotes(before time.Time) (int, error) {
	q, args := `DELETE FROM notes WHERE deleted_at IS NOT NULL`, []any(nil)
	if !before.IsZero() {
		q, args = q+` AND deleted_at < ?`, []any{before.Unix()}
	}
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func mustAffect(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
