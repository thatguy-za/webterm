-- Sign-ins kept across restarts, when an admin turns that on. id is a hash of the
-- cookie, and the vault key can only be opened with the cookie itself.
CREATE TABLE sessions (
	id        TEXT PRIMARY KEY,
	user_id   TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	sealed_vk BLOB NOT NULL,
	last_seen INTEGER NOT NULL
);
CREATE INDEX sessions_user ON sessions(user_id);
