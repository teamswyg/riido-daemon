package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	usageDays     = 7
	maxUsageBytes = 4 << 20
)

var errUsageFile = errors.New("invalid local CLI diagnostics")

func usageRoot(dir string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(dir) {
		return nil, errUsageFile
	}
	dir = filepath.Join(dir, "riido-cli-usage-v1")
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, errUsageFile
	}
	return os.OpenRoot(dir)
}

func saveUsage(dir string, now time.Time, e usageEvent) error {
	root, err := usageRoot(dir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	today := now.Format(time.DateOnly) + ".jsonl"
	if info, err := root.Lstat(today); err == nil {
		if !info.Mode().IsRegular() || info.Size() >= maxUsageBytes || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			return errUsageFile
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := root.OpenFile(today, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	expiry := now.AddDate(0, 0, 1-usageDays).Format(time.DateOnly)
	for _, entry := range entries {
		date, ok := strings.CutSuffix(entry.Name(), ".jsonl")
		if !ok || date >= expiry || !entry.Type().IsRegular() {
			continue
		}
		if _, err := time.Parse(time.DateOnly, date); err == nil {
			if err = root.Remove(entry.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return json.NewEncoder(f).Encode(e)
}

func readUsage(dir string, now time.Time, requestID string) ([]usageEvent, error) {
	root, err := usageRoot(dir, false)
	if errors.Is(err, os.ErrNotExist) {
		return []usageEvent{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	commands := make(map[string]bool)
	for _, cmd := range completionCatalog() {
		commands[cmd.Path] = true
	}
	var events []usageEvent
	for day := range usageDays {
		name := now.AddDate(0, 0, -day).Format(time.DateOnly) + ".jsonl"
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxUsageBytes+4096 {
			return nil, errUsageFile
		}
		f, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		scanner := bufio.NewScanner(io.LimitReader(f, info.Size()))
		for scanner.Scan() {
			var e usageEvent
			if json.Unmarshal(scanner.Bytes(), &e) != nil || !commands[e.Command] || !usageVersionPattern.MatchString(e.Version) || !slices.Contains([]string{"darwin", "linux", "windows"}, e.OS) || (e.Mode != "user" && e.Mode != "agent") || e.Millis < 0 || e.Millis > 86400000 || e.Exit < 0 || e.Exit > 255 || (e.RequestID != "" && !usageIDPattern.MatchString(e.RequestID)) {
				continue
			}
			if e.Invocation != "" && e.Invocation != "command" && e.Invocation != "dry_run" {
				continue
			}
			if requestID == "" || e.RequestID == requestID {
				events = append(events, e)
			}
		}
		closeErr := f.Close()
		if err := errors.Join(scanner.Err(), closeErr); err != nil {
			return nil, err
		}
	}
	return events, nil
}
