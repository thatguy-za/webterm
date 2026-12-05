package server

import (
	"encoding/base64"
	"log"
	"sync"
	"time"

	"github.com/thatguy-za/webterm/internal/crypto"
	"github.com/thatguy-za/webterm/internal/store"
)

const pendingTTL = 5 * time.Minute

// saveEvery limits how often activity is written to a saved session.
const saveEvery = 30 * time.Second

// session holds the unwrapped vault key in memory; it is zeroed when the
// session ends.
type session struct {
	userID string
	vk     []byte
	last   time.Time
	saved  time.Time // last_seen as written to the database, zero if never
}

// pending is a password-verified login waiting for its second factor.
type pending struct {
	userID  string
	vk      []byte
	expires time.Time
}

type sessions struct {
	mu sync.Mutex
	s  map[string]*session
	p  map[string]*pending

	db     *store.Store
	master []byte
	keep   bool // save sign-ins so they survive a restart
}

func newSessions(db *store.Store, master []byte) *sessions {
	x := &sessions{s: map[string]*session{}, p: map[string]*pending{}, db: db, master: master, keep: keepSessions(db)}
	if !x.keep {
		logSave(db.DeleteAllSessions())
	}
	return x
}

const keepSessionsKey = "keep_sessions"

// keepSessions is on unless an admin turned it off. If that can't be read, it
// stays off.
func keepSessions(db *store.Store) bool {
	v, err := db.Setting(keepSessionsKey)
	return err == nil && v != "0"
}

func logSave(err error) {
	if err != nil {
		log.Printf("saved sessions: %v", err)
	}
}

func (x *sessions) saveLocked(token string, se *session) {
	if !x.keep {
		return
	}
	id, key := crypto.SessionKeys(token)
	err := x.db.SaveSession(store.SavedSession{ID: id, UserID: se.userID,
		SealedVK: crypto.SealSession(x.master, key, se.vk, id, se.userID), LastSeen: se.last.Unix()})
	if err == nil {
		se.saved = se.last
	}
	logSave(err)
}

// restoreLocked brings back a session saved before a restart. Only the browser
// holding the cookie can open it.
func (x *sessions) restoreLocked(token string) (*session, bool) {
	if !x.keep {
		return nil, false
	}
	id, key := crypto.SessionKeys(token)
	row, err := x.db.SavedSession(id)
	if err != nil {
		return nil, false
	}
	vk, err := crypto.OpenSession(x.master, key, row.SealedVK, id, row.UserID)
	if err != nil {
		logSave(x.db.DeleteSession(id))
		return nil, false
	}
	last := time.Unix(row.LastSeen, 0)
	se := &session{userID: row.UserID, vk: vk, last: last, saved: last}
	x.s[token] = se
	return se, true
}

// setKeep turns saving on or off. Off forgets everything saved.
func (x *sessions) setKeep(on bool) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.keep = on
	if on {
		for t, se := range x.s {
			x.saveLocked(t, se)
		}
		return nil
	}
	for _, se := range x.s {
		se.saved = time.Time{}
	}
	return x.db.DeleteAllSessions()
}

// flush writes activity not yet saved, ahead of a shutdown.
func (x *sessions) flush() {
	x.mu.Lock()
	defer x.mu.Unlock()
	for t, se := range x.s {
		if se.last.After(se.saved) {
			x.saveLocked(t, se)
		}
	}
}

func newToken() string { return base64.RawURLEncoding.EncodeToString(crypto.RandomBytes(32)) }

func (x *sessions) create(userID string, vk []byte) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	t := newToken()
	x.addLocked(t, userID, vk)
	return t
}

func (x *sessions) addLocked(token, userID string, vk []byte) {
	se := &session{userID: userID, vk: vk, last: time.Now()}
	x.s[token] = se
	x.saveLocked(token, se)
}

// get returns the live session for token and refreshes its idle timer.
func (x *sessions) get(token string, timeout time.Duration) (*session, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	se, ok := x.s[token]
	if !ok {
		se, ok = x.restoreLocked(token)
	}
	if !ok {
		return nil, false
	}
	if time.Since(se.last) > timeout {
		x.dropLocked(token)
		return nil, false
	}
	se.last = time.Now()
	if se.last.Sub(se.saved) >= saveEvery {
		x.saveLocked(token, se)
	}
	return se, true
}

// alive reports whether a session is still valid without counting as activity.
func (x *sessions) alive(token string, timeout time.Duration) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	se, ok := x.s[token]
	return ok && time.Since(se.last) <= timeout
}

func (x *sessions) dropLocked(token string) {
	if se, ok := x.s[token]; ok {
		crypto.Zero(se.vk)
		delete(x.s, token)
	}
	id, _ := crypto.SessionKeys(token)
	logSave(x.db.DeleteSession(id))
}

func (x *sessions) remove(token string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.dropLocked(token)
}

// removeUser ends every session and pending login for a user. If keep is
// non-empty, that session token survives.
func (x *sessions) removeUser(userID, keep string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for t, se := range x.s {
		if se.userID == userID && t != keep {
			x.dropLocked(t)
		}
	}
	// Includes sign-ins saved before a restart that haven't been used since.
	keepID := ""
	if keep != "" {
		keepID, _ = crypto.SessionKeys(keep)
	}
	logSave(x.db.DeleteUserSessions(userID, keepID))
	for t, p := range x.p {
		if p.userID == userID {
			crypto.Zero(p.vk)
			delete(x.p, t)
		}
	}
}

func (x *sessions) addPending(userID string, vk []byte) string {
	x.mu.Lock()
	defer x.mu.Unlock()
	t := newToken()
	x.p[t] = &pending{userID: userID, vk: vk, expires: time.Now().Add(pendingTTL)}
	return t
}

func (x *sessions) pending(token string) (*pending, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	p, ok := x.p[token]
	if !ok || time.Now().After(p.expires) {
		return nil, false
	}
	return p, true
}

// promote turns a pending login into a full session.
func (x *sessions) promote(pendingToken string) (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	p, ok := x.p[pendingToken]
	if !ok || time.Now().After(p.expires) {
		return "", false
	}
	delete(x.p, pendingToken)
	t := newToken()
	x.addLocked(t, p.userID, p.vk)
	return t, true
}

func (x *sessions) dropPending(token string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if p, ok := x.p[token]; ok {
		crypto.Zero(p.vk)
		delete(x.p, token)
	}
}

func (x *sessions) sweep(timeout time.Duration) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for t, se := range x.s {
		if time.Since(se.last) > timeout {
			x.dropLocked(t)
		} else if se.last.After(se.saved) {
			x.saveLocked(t, se)
		}
	}
	logSave(x.db.DeleteSessionsBefore(time.Now().Add(-timeout).Unix()))
	for t, p := range x.p {
		if time.Now().After(p.expires) {
			crypto.Zero(p.vk)
			delete(x.p, t)
		}
	}
}
