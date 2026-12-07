// Tests for resolveModulePath and related small bits. End-to-end runs live in main_test.go.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResolveModulePath covers explicit -module, go.mod inference, template go.mod rejection, and missing go.mod.
func TestResolveModulePath(t *testing.T) {
	t.Parallel()
	t.Run("uses flag when set", func(t *testing.T) {
		t.Parallel()

		got, err := resolveModulePath(".", "  my.mod/foo  ")
		if err != nil {
			t.Fatal(err)
		}
		if got != "my.mod/foo" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("template module requires explicit flag", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		// Unmodified template checkout: inference must refuse so user passes -module or runs gonew.
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+templateModule+"\n"), 0644); err != nil {
			t.Fatal(err)
		}

		_, err := resolveModulePath(root, "")
		if err == nil || !strings.Contains(err.Error(), "gonew") {
			t.Fatalf("expected error mentioning template/gonew, got %v", err)
		}
	})

	t.Run("reads non-template module from go.mod", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		const want = "github.com/example/newsvc"
		// Minimal valid go.mod: Parse only needs the module line for Path.
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+want+"\n"), 0644); err != nil {
			t.Fatal(err)
		}

		got, err := resolveModulePath(root, "")
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})

	t.Run("missing go.mod", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		_, err := resolveModulePath(root, "")
		if err == nil {
			t.Fatal("expected error")
		}
	})
}
