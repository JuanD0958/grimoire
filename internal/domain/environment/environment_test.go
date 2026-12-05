package environment

import (
	"errors"
	"testing"
)

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"esm-api":        "esm-api",
		"My Repo_2":      "my-repo-2",
		"--weird--":      "weird",
		"Ñandú":          "and",
		"日本":             "repo",
		"":               "repo",
		"A.B.C":          "a-b-c",
		"trailing-dash-": "trailing-dash",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
		if !ValidID(Slug(in)) {
			t.Errorf("Slug(%q) = %q is not a valid id", in, Slug(in))
		}
	}
}

func TestRegistryAddRejectsDuplicates(t *testing.T) {
	var r Registry
	if err := r.Add(Environment{ID: "api", Path: "/code/api"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(Environment{ID: "api2", Path: "/code/api/"}); !errors.Is(err, ErrAlreadyRegistered) {
		t.Errorf("duplicate path: got %v", err)
	}
	if err := r.Add(Environment{ID: "api", Path: "/code/other"}); !errors.Is(err, ErrAlreadyRegistered) {
		t.Errorf("duplicate id: got %v", err)
	}
	if err := r.Add(Environment{ID: "Bad ID", Path: "/x"}); !errors.Is(err, ErrInvalidID) {
		t.Errorf("invalid id: got %v", err)
	}
	if r.Version != RegistryVersion {
		t.Errorf("version not set")
	}
	if got := r.UniqueID("api"); got != "api-2" {
		t.Errorf("UniqueID = %q", got)
	}
}

func TestDetect(t *testing.T) {
	r := Registry{Environments: []Environment{
		{ID: "api", Path: "/code/api"},
		{ID: "nested", Path: "/code/api/tools/nested"},
		{ID: "web", Path: "/code/web"},
	}}
	cases := []struct {
		cwd, want string
	}{
		{"/code/api", "api"},
		{"/code/api/internal/x", "api"},
		{"/code/api/tools/nested/a", "nested"},
		{"/code/apix", ""},
		{"/home/u/.grimoire/worktrees/web/ESM-1/src", "web"},
		{"/home/u/.grimoire/worktrees/unknown/ESM-1", ""},
		{"/elsewhere", ""},
	}
	for _, c := range cases {
		got, ok := r.Detect(c.cwd, "/home/u/.grimoire/worktrees")
		if (c.want == "") == ok || got.ID != c.want {
			t.Errorf("Detect(%q) = %q,%v want %q", c.cwd, got.ID, ok, c.want)
		}
	}
}

func TestSetLastUsed(t *testing.T) {
	r := Registry{Environments: []Environment{{ID: "api", Path: "/a"}}}
	if err := r.SetLastUsed("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if err := r.SetLastUsed("api"); err != nil || r.LastUsed != "api" {
		t.Errorf("got %v %q", err, r.LastUsed)
	}
}
