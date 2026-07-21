package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveReceivedDataWritesFile(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("hello txqr")

	path, err := saveReceivedData(dir, "demo.bin", payload)
	if err != nil {
		t.Fatalf("saveReceivedData returned error: %v", err)
	}

	if filepath.Dir(path) != dir {
		t.Fatalf("expected file in %s, got %s", dir, path)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read saved file: %v", err)
	}

	if string(content) != string(payload) {
		t.Fatalf("expected %q, got %q", payload, content)
	}
}
