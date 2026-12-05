package store

import (
	"database/sql"
	"errors"
)

// SavedSession is a sign-in kept across restarts.
type SavedSession struct {
	ID, UserID string
	SealedVK   []byte
	LastSeen   int64
}

func (s *Store) SaveSession(x SavedSession) error {
	_, err := s.db.Exec(`INSERT INTO sessions (id, user_id, sealed_vk, last_seen) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET sealed_vk=excluded.sealed_vk, last_seen=excluded.last_seen`,
		x.ID, x.UserID, x.SealedVK, x.LastSeen)
	return err
}

func (s *Store) SavedSession(id string) (*SavedSession, error) {
	x := SavedSession{ID: id}
	err := s.db.QueryRow(`SELECT user_id, sealed_vk, last_seen FROM sessions WHERE id=?`, id).
		Scan(&x.UserID, &x.SealedVK, &x.LastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &x, err
}

func (s *Store) DeleteSession(id string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE id=?`, id)
	return err
}

// DeleteUserSessions forgets a user's saved sign-ins, except the one with id keep.
func (s *Store) DeleteUserSessions(userID, keep string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id=? AND id<>?`, userID, keep)
	return err
}

func (s *Store) DeleteSessionsBefore(lastSeen int64) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE last_seen<?`, lastSeen)
	return err
}

func (s *Store) DeleteAllSessions() error {
	_, err := s.db.Exec(`DELETE FROM sessions`)
	return err
}
