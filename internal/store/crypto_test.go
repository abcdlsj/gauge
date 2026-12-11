package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadKeyDoesNotOverwriteCorruptOrUnreadableFile(t *testing.T) {
	dir := t.TempDir()
	shortPath := filepath.Join(dir, "short.key")
	orig := []byte("too-short")
	if err := os.WriteFile(shortPath, orig, 0o600); err != nil {
		t.Fatalf("write short key: %v", err)
	}

	if _, err := LoadKey(shortPath); err == nil {
		t.Fatal("expected error for truncated key file, got nil")
	}
	after, err := os.ReadFile(shortPath)
	if err != nil {
		t.Fatalf("re-read short key: %v", err)
	}
	if !bytes.Equal(after, orig) {
		t.Fatalf("LoadKey overwrote existing key file: got %q want %q", after, orig)
	}

	dirPath := filepath.Join(dir, "dir-not-file")
	if err := os.Mkdir(dirPath, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := LoadKey(dirPath); err == nil {
		t.Fatal("expected error when key path is a directory, got nil")
	}
}
