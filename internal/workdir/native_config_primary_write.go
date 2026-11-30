package workdir

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func writePrimaryRuntimeInstructions(ws Workspace, plan ProviderNativeConfigPlan, content []byte) (string, error) {
	path, err := safeJoin(ws.Workdir, plan.PrimaryInstructionFile)
	if err != nil {
		return "", err
	}
	managed := false
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		file, createErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if createErr == nil {
			_, err = file.Write(content)
			closeErr := file.Close()
			if err != nil {
				return "", err
			}
			if closeErr != nil {
				return "", closeErr
			}
			managed = true
		} else if !errors.Is(createErr, os.ErrExist) {
			return "", createErr
		}
	case err != nil:
		return "", err
	case info.Mode().IsRegular() && ownsPrimaryInstructions(ws, plan, path):
		if err := os.WriteFile(path, content, info.Mode().Perm()); err != nil {
			return "", err
		}
		managed = true
	}
	if ws.NativeConfig != "" {
		if err := writeFileUnder(ws.NativeConfig, plan.PrimaryInstructionFile, content, 0o644); err != nil {
			return "", err
		}
	}
	if managed {
		return fmt.Sprintf("%x", sha256.Sum256(content)), nil
	}
	return "", nil
}

func ownsPrimaryInstructions(ws Workspace, plan ProviderNativeConfigPlan, path string) bool {
	if ws.NativeConfig == "" {
		return false
	}
	data, err := os.ReadFile(filepath.Join(ws.NativeConfig, plan.ManifestFile))
	if err != nil {
		return false
	}
	var manifest NativeConfigManifest
	if json.Unmarshal(data, &manifest) != nil || manifest.SchemaVersion != NativeConfigManifestSchemaVersion || manifest.PrimaryInstructionFile != plan.PrimaryInstructionFile || manifest.ManagedPrimarySHA256 == "" {
		return false
	}
	current, err := os.ReadFile(path)
	return err == nil && fmt.Sprintf("%x", sha256.Sum256(current)) == manifest.ManagedPrimarySHA256
}
