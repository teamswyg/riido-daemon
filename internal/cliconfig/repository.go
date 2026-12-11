package cliconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
)

// RepositoryRoot returns the nearest Git checkout, including linked worktrees.
// The marker is used only to locate the checkout. Its contents supply no settings.
func RepositoryRoot(dir string) (string, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	dir, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	for {
		info, err := os.Lstat(filepath.Join(dir, ".git"))
		switch {
		case err == nil && (info.IsDir() || info.Mode().IsRegular()):
			return dir, nil
		case err == nil:
			return "", ErrInvalid
		case !errors.Is(err, os.ErrNotExist):
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// Each endpoint and login method has its own local selection. Reusing Store
// also gives repository settings the same locking and atomic writes as profiles.
func (s Store) repositoryStore(root string, r Resolved) (Store, error) {
	if s.Dir == "" || !filepath.IsAbs(root) || r.APIOrigin == "" || !ValidProfile(r.Profile) || !ValidAuthOrigin(r.AuthOrigin) {
		return Store{}, ErrInvalid
	}
	hash := sha256.Sum256([]byte(root + "\x00" + r.Profile + "\x00" + r.APIOrigin + "\x00" + r.AuthOrigin))
	return Store{Dir: filepath.Join(s.Dir, "repositories", hex.EncodeToString(hash[:]))}, nil
}

func (s Store) Repository(root string, r Resolved) (Profile, error) {
	store, err := s.repositoryStore(root, r)
	if err != nil {
		return Profile{}, err
	}
	config, err := store.Load()
	if err != nil {
		return Profile{}, err
	}
	return config.Profiles[r.Profile], nil
}

func (s Store) SetRepository(ctx context.Context, root string, r Resolved, workspace, team, project string) error {
	store, err := s.repositoryStore(root, r)
	if err != nil {
		return err
	}
	empty := workspace == "" && team == "" && project == ""
	if !empty && (!ValidID(workspace) || !ValidID(team) || project != "" && !ValidID(project)) {
		return ErrInvalid
	}
	return store.Update(ctx, func(config *Config) error {
		if empty {
			delete(config.Profiles, r.Profile)
		} else {
			config.Profiles[r.Profile] = Profile{SelectionOrigin: r.APIOrigin, Workspace: workspace, Team: team, Project: project}
		}
		return nil
	})
}
