package auth

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ARZU-V/viman/internal/db"
)

func newService(t *testing.T) *Service {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	s := New(d)
	s.SetBcryptCost(4) // bcrypt.MinCost: fast tests
	return s
}

var ctx = context.Background()

func TestSetupOnlyOnce(t *testing.T) {
	s := newService(t)
	if need, _ := s.SetupNeeded(ctx); !need {
		t.Fatal("fresh database should need setup")
	}
	if _, err := s.Setup(ctx, "arjit", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("short password: %v", err)
	}
	if _, err := s.Setup(ctx, "arjit", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Setup(ctx, "intruder", "another long password"); !errors.Is(err, ErrSetupDone) {
		t.Errorf("second setup: %v", err)
	}
	var h string
	_ = s.db.QueryRow(`SELECT password_hash FROM users`).Scan(&h)
	if !strings.HasPrefix(h, "$2") || strings.Contains(h, "horse") {
		t.Errorf("password must be stored as bcrypt, got %q", h)
	}
}

func TestLoginSessionsAndLogout(t *testing.T) {
	s := newService(t)
	_, _ = s.Setup(ctx, "arjit", "correct horse battery")
	if _, _, err := s.Login(ctx, "1.2.3.4", "arjit", "wrong password!"); !errors.Is(err, ErrBadLogin) {
		t.Errorf("wrong password: %v", err)
	}
	if _, _, err := s.Login(ctx, "1.2.3.4", "nobody", "correct horse battery"); !errors.Is(err, ErrBadLogin) {
		t.Errorf("unknown user: %v", err)
	}
	sid, u, err := s.Login(ctx, "1.2.3.4", " arjit ", "correct horse battery")
	if err != nil || u.Username != "arjit" {
		t.Fatalf("login: %v %v", u, err)
	}
	if got, ok := s.Session(ctx, sid); !ok || got.Username != "arjit" {
		t.Error("session should be valid")
	}
	var stored string
	_ = s.db.QueryRow(`SELECT token_hash FROM sessions`).Scan(&stored)
	if stored == sid {
		t.Error("session id must be stored hashed")
	}
	if _, ok := s.Session(ctx, sid+"x"); ok {
		t.Error("altered session id accepted")
	}
	_ = s.Logout(ctx, sid)
	if _, ok := s.Session(ctx, sid); ok {
		t.Error("session valid after logout")
	}

	// Expiry.
	sid, _, _ = s.Login(ctx, "1.2.3.4", "arjit", "correct horse battery")
	s.now = func() time.Time { return time.Now().Add(SessionTTL + time.Minute) }
	if _, ok := s.Session(ctx, sid); ok {
		t.Error("expired session accepted")
	}
}

func TestLockoutAfterRepeatedFailures(t *testing.T) {
	s := newService(t)
	_, _ = s.Setup(ctx, "arjit", "correct horse battery")
	for i := 0; i < maxFailures; i++ {
		_, _, _ = s.Login(ctx, "6.6.6.6", "arjit", "guess")
	}
	if _, _, err := s.Login(ctx, "6.6.6.6", "arjit", "correct horse battery"); !errors.Is(err, ErrLocked) {
		t.Errorf("should be locked even with the right password: %v", err)
	}
	if _, _, err := s.Login(ctx, "7.7.7.7", "arjit", "correct horse battery"); err != nil {
		t.Errorf("other clients must not be locked out: %v", err)
	}
	s.now = func() time.Time { return time.Now().Add(lockoutPenalty + time.Minute) }
	if _, _, err := s.Login(ctx, "6.6.6.6", "arjit", "correct horse battery"); err != nil {
		t.Errorf("lock should expire: %v", err)
	}
}

func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	s := newService(t)
	u, _ := s.Setup(ctx, "arjit", "correct horse battery")
	keep, _, _ := s.Login(ctx, "a", "arjit", "correct horse battery")
	other, _, _ := s.Login(ctx, "b", "arjit", "correct horse battery")
	if err := s.ChangePassword(ctx, u.ID, keep, "wrong", "a brand new password"); err == nil {
		t.Error("wrong current password accepted")
	}
	if err := s.ChangePassword(ctx, u.ID, keep, "correct horse battery", "a brand new password"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Session(ctx, keep); !ok {
		t.Error("current session should survive")
	}
	if _, ok := s.Session(ctx, other); ok {
		t.Error("other sessions must end")
	}
	if _, _, err := s.Login(ctx, "a", "arjit", "a brand new password"); err != nil {
		t.Errorf("new password: %v", err)
	}
}

func TestAPITokens(t *testing.T) {
	s := newService(t)
	if !s.CheckToken(ctx, s.InternalToken()) {
		t.Error("internal token rejected")
	}
	tok, value, err := s.CreateToken(ctx, "viman-mcp")
	if err != nil || !strings.HasPrefix(value, TokenPrefix) || !strings.HasPrefix(value, tok.Prefix) {
		t.Fatalf("create: %v %q %v", tok, value, err)
	}
	if !s.CheckToken(ctx, value) || s.CheckToken(ctx, value+"0") || s.CheckToken(ctx, "") {
		t.Error("token check wrong")
	}
	list, _ := s.Tokens(ctx)
	if len(list) != 1 || list[0].LastUsedAt == nil {
		t.Errorf("list = %+v", list)
	}
	_ = s.DeleteToken(ctx, tok.ID)
	if s.CheckToken(ctx, value) {
		t.Error("deleted token still works")
	}
	if err := s.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if need, _ := s.SetupNeeded(ctx); !need {
		t.Error("reset should bring setup back")
	}
}
