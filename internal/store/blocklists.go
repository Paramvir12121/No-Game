package store

import (
	"database/sql"
	"errors"

	"nogame/internal/model"
)

// BlockLists returns all lists with their rules, ordered by name.
func (s *Store) BlockLists() ([]model.BlockList, error) {
	rows, err := s.db.Query(`SELECT id, name, color FROM block_lists ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	var lists []model.BlockList
	idx := map[int64]int{}
	for rows.Next() {
		var l model.BlockList
		if err := rows.Scan(&l.ID, &l.Name, &l.Color); err != nil {
			rows.Close()
			return nil, err
		}
		idx[l.ID] = len(lists)
		lists = append(lists, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rrows, err := s.db.Query(`SELECT id, list_id, kind, value FROM block_rules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rrows.Close()
	for rrows.Next() {
		var r model.BlockRule
		if err := rrows.Scan(&r.ID, &r.ListID, &r.Kind, &r.Value); err != nil {
			return nil, err
		}
		if i, ok := idx[r.ListID]; ok {
			lists[i].Rules = append(lists[i].Rules, r)
		}
	}
	return lists, rrows.Err()
}

// BlockList returns one list.
func (s *Store) BlockList(id int64) (model.BlockList, error) {
	lists, err := s.BlockLists()
	if err != nil {
		return model.BlockList{}, err
	}
	for _, l := range lists {
		if l.ID == id {
			return l, nil
		}
	}
	return model.BlockList{}, ErrNotFound
}

// SaveBlockList inserts (ID == 0) or updates a list and replaces its rules.
func (s *Store) SaveBlockList(l model.BlockList) (model.BlockList, error) {
	err := s.tx(func(tx *sql.Tx) error {
		if l.ID == 0 {
			res, err := tx.Exec(`INSERT INTO block_lists (name, color) VALUES (?, ?)`, l.Name, l.Color)
			if err != nil {
				return err
			}
			l.ID, err = res.LastInsertId()
			if err != nil {
				return err
			}
		} else {
			res, err := tx.Exec(`UPDATE block_lists SET name = ?, color = ? WHERE id = ?`, l.Name, l.Color, l.ID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrNotFound
			}
			if _, err := tx.Exec(`DELETE FROM block_rules WHERE list_id = ?`, l.ID); err != nil {
				return err
			}
		}
		for i := range l.Rules {
			r := &l.Rules[i]
			if r.Kind == "" {
				r.Kind = model.RuleExeName
			}
			res, err := tx.Exec(`INSERT INTO block_rules (list_id, kind, value) VALUES (?, ?, ?)`, l.ID, r.Kind, r.Value)
			if err != nil {
				return err
			}
			r.ID, _ = res.LastInsertId()
			r.ListID = l.ID
		}
		return nil
	})
	return l, err
}

// DeleteBlockList removes a list (schedules referencing it stop blocking).
func (s *Store) DeleteBlockList(id int64) error {
	_, err := s.db.Exec(`DELETE FROM block_lists WHERE id = ?`, id)
	return err
}

// FindBlockListByName returns the list with that exact name.
func (s *Store) FindBlockListByName(name string) (model.BlockList, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM block_lists WHERE name = ?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return model.BlockList{}, ErrNotFound
	}
	if err != nil {
		return model.BlockList{}, err
	}
	return s.BlockList(id)
}
