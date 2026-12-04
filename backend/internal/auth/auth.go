// Package auth protects the dashboard and its API.
//
// Viman has one owner account, created on first run from this machine. A
// browser logs in and gets a session cookie; programs (viman-mcp, viman-bench)
// send an API token as "Authorization: Bearer vmn_…". Session ids and tokens
// are random 256-bit values and only their SHA-256 hashes are stored.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	SessionTTL     = 30 * 24 * time.Hour
	TokenPrefix    = "vmn_"
	MinPassword    = 10
	maxPassword    = 72 // bcrypt's limit, in bytes
	maxFailures    = 5  // failed logins per client before a pause
	failureWindow  = 15 * time.Minute
	lockoutPenalty = 15 * time.Minute
)

var (
	ErrSetupDone    = errors.New("the owner account already exists")
	ErrBadLogin     = errors.New("wrong username or password")
	ErrLocked       = errors.New("too many failed logins")
	ErrWeakPassword = fmt.Errorf("use a password of at least %d characters", MinPassword)
)

// Service stores users, sessions and API tokens.
type Service struct {
	db   *sql.DB
	now  func() time.Time
	cost int // bcrypt cost (lower only in tests)

	// internal is a token minted at start-up for Viman's own calls to its
	// API (the dashboard chat's tools). It lives only in memory.
	internal string

	decoyOnce sync.Once
	decoy     []byte

	mu       sync.Mutex
	failures map[string][]time.Time // client -> recent failed logins
	locked   map[string]time.Time   // client -> locked until
}

func New(db *sql.DB) *Service {
	return &Service{db: db, now: time.Now, cost: bcrypt.DefaultCost, internal: TokenPrefix + random(), failures: map[string][]time.Time{}, locked: map[string]time.Time{}}
}

// InternalToken is accepted like an API token but never stored.
func (s *Service) InternalToken() string { return s.internal }

func random() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the OS random source failing is not recoverable
	}
	return hex.EncodeToString(b)
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

/* ---------------- owner account ---------------- */

// User is the logged-in account.
type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// SetupNeeded reports whether no owner account exists yet.
func (s *Service) SetupNeeded(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n == 0, err
}

// decoyHash is checked against when the username does not exist, so a wrong
// username takes as long as a wrong password.
func (s *Service) decoyHash() []byte {
	s.decoyOnce.Do(func() { s.decoy, _ = bcrypt.GenerateFromPassword([]byte(random()), s.cost) })
	return s.decoy
}

func checkPassword(p string) error {
	if utf8.RuneCountInString(p) < MinPassword {
		return ErrWeakPassword
	}
	if len(p) > maxPassword {
		return fmt.Errorf("use a password of at most %d bytes", maxPassword)
	}
	return nil
}

func cleanUsername(u string) (string, error) {
	u = strings.TrimSpace(u)
	if u == "" || len(u) > 64 {
		return "", errors.New("choose a username (1-64 characters)")
	}
	return u, nil
}

// Setup creates the owner account. It fails once one exists.
func (s *Service) Setup(ctx context.Context, username, password string) (User, error) {
	username, err := cleanUsername(username)
	if err != nil {
		return User{}, err
	}
	if err := checkPassword(password); err != nil {
		return User{}, err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return User{}, err
	}
	// INSERT … WHERE NOT EXISTS makes "only the first" atomic.
	res, err := s.db.ExecContext(ctx, `INSERT INTO users (username, password_hash, created_at)
		SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)`, username, string(h), s.now().Unix())
	if err != nil {
		return User{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return User{}, ErrSetupDone
	}
	id, _ := res.LastInsertId()
	return User{ID: id, Username: username}, nil
}

// Login checks the password and returns a new session id. client (the
// caller's IP) is used to slow down password guessing.
func (s *Service) Login(ctx context.Context, client, username, password string) (string, User, error) {
	if wait := s.lockedFor(client); wait > 0 {
		return "", User{}, fmt.Errorf("%w: try again in %d minutes", ErrLocked, int(wait.Minutes())+1)
	}
	var u User
	var h string
	err := s.db.QueryRowContext(ctx, `SELECT id, username, password_hash FROM users WHERE username = ?`, strings.TrimSpace(username)).Scan(&u.ID, &u.Username, &h)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same time as a real check so usernames cannot be probed.
		_ = bcrypt.CompareHashAndPassword(s.decoyHash(), []byte(password))
		s.fail(client)
		return "", User{}, ErrBadLogin
	}
	if err != nil {
		return "", User{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(h), []byte(password)) != nil {
		s.fail(client)
		return "", User{}, ErrBadLogin
	}
	s.clearFailures(client)
	sid, err := s.newSession(ctx, u.ID)
	return sid, u, err
}

func (s *Service) newSession(ctx context.Context, userID int64) (string, error) {
	sid := random()
	now := s.now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		hash(sid), userID, now.Unix(), now.Add(SessionTTL).Unix())
	// Drop expired sessions while we are here.
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now.Unix())
	return sid, err
}

// Session returns the user a session id belongs to.
func (s *Service) Session(ctx context.Context, sid string) (User, bool) {
	if sid == "" {
		return User{}, false
	}
	var u User
	err := s.db.QueryRowContext(ctx, `SELECT u.id, u.username FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, hash(sid), s.now().Unix()).Scan(&u.ID, &u.Username)
	return u, err == nil
}

// Logout ends one session.
func (s *Service) Logout(ctx context.Context, sid string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hash(sid))
	return err
}

// ChangePassword sets a new password and ends every other session.
func (s *Service) ChangePassword(ctx context.Context, userID int64, keepSID, current, next string) error {
	var h string
	if err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&h); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(h), []byte(current)) != nil {
		return errors.New("the current password is wrong")
	}
	if err := checkPassword(next); err != nil {
		return err
	}
	nh, err := bcrypt.GenerateFromPassword([]byte(next), s.cost)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, string(nh), userID); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, hash(keepSID))
	return err
}

// Reset deletes the owner account, its sessions and all API tokens, so the
// first-run setup appears again. For "I forgot my password".
func (s *Service) Reset(ctx context.Context) error {
	for _, q := range []string{`DELETE FROM sessions`, `DELETE FROM api_tokens`, `DELETE FROM users`} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

/* ---------------- API tokens ---------------- */

// Token describes an API token (never its value, except once at creation).
type Token struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	CreatedAt  int64  `json:"createdAt"`
	LastUsedAt *int64 `json:"lastUsedAt,omitempty"`
}

// CreateToken makes a token and returns its value; it cannot be shown again.
func (s *Service) CreateToken(ctx context.Context, name string) (Token, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return Token{}, "", errors.New("give the token a name (1-64 characters), e.g. \"viman-mcp on laptop\"")
	}
	value := TokenPrefix + random()
	t := Token{Name: name, Prefix: value[:len(TokenPrefix)+6], CreatedAt: s.now().Unix()}
	res, err := s.db.ExecContext(ctx, `INSERT INTO api_tokens (name, token_hash, prefix, created_at) VALUES (?, ?, ?, ?)`,
		t.Name, hash(value), t.Prefix, t.CreatedAt)
	if err != nil {
		return Token{}, "", err
	}
	t.ID, _ = res.LastInsertId()
	return t, value, nil
}

func (s *Service) Tokens(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, prefix, created_at, last_used_at FROM api_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		var last sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			t.LastUsedAt = &last.Int64
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) DeleteToken(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// CheckToken reports whether value is a valid API token (or the internal one).
func (s *Service) CheckToken(ctx context.Context, value string) bool {
	if !strings.HasPrefix(value, TokenPrefix) {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(value), []byte(s.internal)) == 1 {
		return true
	}
	res, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE token_hash = ?`, s.now().Unix(), hash(value))
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

/* ---------------- login throttling ---------------- */

func (s *Service) lockedFor(client string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if until, ok := s.locked[client]; ok {
		if d := until.Sub(s.now()); d > 0 {
			return d
		}
		delete(s.locked, client)
	}
	return 0
}

func (s *Service) fail(client string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	recent := s.failures[client][:0]
	for _, t := range s.failures[client] {
		if now.Sub(t) < failureWindow {
			recent = append(recent, t)
		}
	}
	recent = append(recent, now)
	s.failures[client] = recent
	if len(recent) >= maxFailures {
		s.locked[client] = now.Add(lockoutPenalty)
		delete(s.failures, client)
	}
}

func (s *Service) clearFailures(client string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, client)
}

// SetBcryptCost lowers hashing cost; for tests only.
func (s *Service) SetBcryptCost(c int) { s.cost = c }
