package cliconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepositorySettingsStayInsideSelectedCheckoutAndProfile(t *testing.T) {
	parent := t.TempDir()
	one := filepath.Join(parent, "one")
	nested := filepath.Join(one, "src", "lib")
	two := filepath.Join(parent, "two")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(one, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(two, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(two, ".git"), []byte("gitdir: elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	root1, err := RepositoryRoot(nested)
	if err != nil {
		t.Fatal(err)
	}
	root2, err := RepositoryRoot(two)
	if err != nil || root2 == root1 || root2 == "" || root1 == "" {
		t.Fatal(root1, root2, err)
	}
	staged, err := Resolve(Default(), "staging", true, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	store := Store{Dir: t.TempDir()}
	if err := store.SetRepository(t.Context(), root1, staged, "ws-a", "team-a", "project-a"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetRepository(t.Context(), root2, staged, "ws-b", "team-b", ""); err != nil {
		t.Fatal(err)
	}
	read := func(root string, r Resolved) Profile {
		t.Helper()
		link, e := store.Repository(root, r)
		if e != nil {
			t.Fatal(e)
		}
		return link
	}
	if a, b := read(root1, staged), read(root2, staged); a.Project != "project-a" || a.Team != "team-a" || a.Workspace != "ws-a" || b.Team != "team-b" || b.Project != "" {
		t.Fatal(a, b)
	}
	prod, err := Resolve(Default(), "production", true, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	desktop := staged
	desktop.AuthOrigin = "desktop"
	if read(root1, prod).Workspace != "" || read(root1, desktop).Team != "" {
		t.Fatal("repository selection crossed a login method or profile")
	}
	if err := store.SetRepository(t.Context(), root2, staged, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if read(root2, staged).Workspace != "" || read(root1, staged).Team != "team-a" {
		t.Fatal("unlink changed a different checkout")
	}
}
