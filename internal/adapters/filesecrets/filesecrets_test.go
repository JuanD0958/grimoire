package filesecrets

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetGetDelete(t *testing.T) {
	p := filepath.Join(t.TempDir(), "g", "secrets.yaml")
	s := New(p)
	if _, err := s.Get("secrets:jira/work"); !errors.Is(err, ErrMissing) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.Set("secrets:jira/work", "tok-123"); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	if v, err := s.Get("secrets:jira/work"); err != nil || v != "tok-123" {
		t.Errorf("get %q %v", v, err)
	}
	if err := s.Delete("secrets:jira/work"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("secrets:jira/work"); !errors.Is(err, ErrMissing) {
		t.Error("not deleted")
	}
	if err := s.Set("env:X", "v"); err == nil {
		t.Error("env refs must be read-only")
	}
}

func TestRefusesInsecureFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secrets.yaml")
	if err := os.WriteFile(p, []byte("version: 1\nsecrets:\n  jira/work: super-secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := New(p).Get("secrets:jira/work")
	var ins ErrInsecure
	if !errors.As(err, &ins) || !strings.Contains(err.Error(), "chmod 600 "+p) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Error("error leaks the secret")
	}
	if New(p).Set("secrets:x", "y") == nil {
		t.Error("write to insecure file allowed")
	}
}

func TestBadYAMLDoesNotLeak(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secrets.yaml")
	_ = os.WriteFile(p, []byte("secrets: [super-secret-value\n"), 0o600)
	_, err := New(p).Get("secrets:a")
	if err == nil || strings.Contains(err.Error(), "super-secret") {
		t.Errorf("got %v", err)
	}
}

func TestEnvRef(t *testing.T) {
	t.Setenv("GRIMOIRE_TEST_TOKEN", "from-env")
	if v, err := New("/nonexistent").Get("env:GRIMOIRE_TEST_TOKEN"); err != nil || v != "from-env" {
		t.Errorf("%q %v", v, err)
	}
	if _, err := New("/nonexistent").Get("env:GRIMOIRE_UNSET_X"); !errors.Is(err, ErrMissing) {
		t.Error(err)
	}
}

func TestSymlinkTargetModeCounts(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.yaml")
	_ = os.WriteFile(real, []byte("version: 1\nsecrets: {a: b}\n"), 0o600)
	link := filepath.Join(dir, "link.yaml")
	_ = os.Symlink(real, link)
	if v, err := New(link).Get("secrets:a"); err != nil || v != "b" {
		t.Errorf("%q %v", v, err)
	}
}
