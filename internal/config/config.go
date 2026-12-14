// Package config locates CloudCent's local files under ~/.cloudcent.
package config

import (
	"fmt"
	"os"
	"path/filepath"
)

// Dir returns ~/.cloudcent, creating it if needed.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	dir := filepath.Join(home, ".cloudcent")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("failed to create config directory: %w", err)
	}
	return dir, nil
}

// MetadataGzPath returns ~/.cloudcent/metadata.json.gz
func MetadataGzPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "metadata.json.gz"), nil
}

// DBPath returns ~/.cloudcent/cloudcent.db
func DBPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cloudcent.db"), nil
}
