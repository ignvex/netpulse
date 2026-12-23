package server

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZeroAdminAndNoPasswordInputsAcrossSource(t *testing.T) {
	repoRoot := filepath.Clean("../..")
	forbiddenSubstrings := []string{
		`type="password"`,
		`type='password'`,
		`/api/v1/speedtest`,
		`/wp-admin`,
	}

	scanDirs := []string{
		filepath.Join(repoRoot, "cmd"),
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "web", "src"),
		filepath.Join(repoRoot, "web", "index.html"),
	}

	for _, target := range scanDirs {
		if _, statErr := os.Stat(target); os.IsNotExist(statErr) {
			continue
		}
		err := filepath.WalkDir(target, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, "_test.go") {
				return nil
			}
			raw, readErr := os.ReadFile(p)
			if readErr != nil {
				return readErr
			}
			lower := strings.ToLower(string(raw))
			for _, bad := range forbiddenSubstrings {
				if strings.Contains(lower, bad) {
					t.Errorf("forbidden pattern %q found in %s", bad, p)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("failed scanning %s: %v", target, err)
		}
	}
}
