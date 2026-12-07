// Integration tests copy the template into a temp directory; the real tree is never modified.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstantiateEndToEnd copies the module to a temp directory, checks that template
// markers are present, runs the same steps as the CLI, then checks that those markers
// are gone everywhere except inside this tool (which is not rewritten).
func TestInstantiateEndToEnd(t *testing.T) {
	// Locate the real module root (directory that contains go.mod for this module).
	modRoot, err := moduleRootDir()
	if err != nil {
		t.Fatalf("module root: %v", err)
	}

	modBytes, err := os.ReadFile(filepath.Join(modRoot, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}

	// Only run when this checkout is still the template (so the copy starts from a known state).
	if !strings.Contains(string(modBytes), templateModule) {
		t.Skip("not a template checkout (go.mod does not contain the template module path)")
	}

	// Full tree copy — keeps template markers intact until Run mutates dst only.
	dst := t.TempDir()
	if err := copyRepoTree(modRoot, dst); err != nil {
		t.Fatalf("copy: %v", err)
	}

	// Confirm the copy still looks like the template before we run instantiate.
	if err := assertTemplateMarkersPresent(dst); err != nil {
		t.Fatalf("before run: %v", err)
	}

	// github.com path exercises parseGitHubModule-derived owner/repo defaults.
	opts := Options{
		Root:          dst,
		Module:        "github.com/instantiate/integrationtest",
		Version:       "0.0.1",
		NoGolangTools: true,
	}
	if _, err := Run(opts); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Expect cmd renamed and old template cmd dir removed.
	mainGo := filepath.Join(dst, "cmd", "integrationtest", "main.go")
	if _, err := os.Stat(mainGo); err != nil {
		t.Fatalf("expected renamed command at %s: %v", mainGo, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "cmd", templateCmdDir)); !os.IsNotExist(err) {
		t.Fatalf("old cmd directory %q should be gone", templateCmdDir)
	}

	// go.mod should list the new module and must not still list the template module.
	modAfter, err := os.ReadFile(filepath.Join(dst, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(modAfter), "github.com/instantiate/integrationtest") {
		t.Fatal("go.mod should list the new module path")
	}

	if strings.Contains(string(modAfter), templateModule) {
		t.Fatal("go.mod should not list the template module path")
	}

	testInstantiateInferModuleFromGoMod(t, modRoot)
	testInstantiateDeleteSelfReplacesReadme(t, modRoot)
}

// testInstantiateInferModuleFromGoMod repeats the end-to-end scenario after rewriting only
// go.mod’s module line (simulating gonew): resolveModulePath(dst, "") must match, Run must succeed,
// and cmd/ must be renamed to the new last path segment.
func testInstantiateInferModuleFromGoMod(t *testing.T, modRoot string) {
	t.Helper()

	dst := t.TempDir()
	if err := copyRepoTree(modRoot, dst); err != nil {
		t.Fatalf("copy: %v", err)
	}

	modPath := filepath.Join(dst, "go.mod")
	b, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatal(err)
	}

	// Like gonew: only the module directive changes before instantiate runs.
	const inferred = "github.com/instantiate/gonewsandbox"
	s := strings.Replace(string(b), templateModule, inferred, 1)
	if err := os.WriteFile(modPath, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}

	// Same resolution path as main when -module is unset.
	modResolved, err := resolveModulePath(dst, "")
	if err != nil {
		t.Fatalf("resolveModulePath: %v", err)
	}
	if modResolved != inferred {
		t.Fatalf("got module %q want %q", modResolved, inferred)
	}

	opts := Options{
		Root:          dst,
		Module:        modResolved,
		Version:       "0.0.1",
		NoGolangTools: true,
	}
	if _, err := Run(opts); err != nil {
		t.Fatalf("Run (inferred module): %v", err)
	}

	// Last path segment of inferred → cmd folder name.
	gonewMain := filepath.Join(dst, "cmd", "gonewsandbox", "main.go")
	if _, err := os.Stat(gonewMain); err != nil {
		t.Fatalf("expected renamed command at %s: %v", gonewMain, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "cmd", templateCmdDir)); !os.IsNotExist(err) {
		t.Fatalf("old cmd directory %q should be gone", templateCmdDir)
	}

	modAfter, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(modAfter), inferred) {
		t.Fatal("go.mod should list the inferred module path")
	}
	if strings.Contains(string(modAfter), templateModule) {
		t.Fatal("go.mod should not list the template module path")
	}
}

// testInstantiateDeleteSelfReplacesReadme checks that -delete-self promotes README.md.template and drops tools/instantiate.
func testInstantiateDeleteSelfReplacesReadme(t *testing.T, modRoot string) {
	t.Helper()

	dst := t.TempDir()
	if err := copyRepoTree(modRoot, dst); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if err := assertTemplateMarkersPresent(dst); err != nil {
		t.Fatalf("before run: %v", err)
	}

	opts := Options{
		Root:          dst,
		Module:        "github.com/instantiate/deleteselftest",
		Version:       "0.0.1",
		NoGolangTools: true,
		DeleteSelf:    true,
	}
	if _, err := Run(opts); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dst, "tools", "instantiate")); !os.IsNotExist(err) {
		t.Fatal("expected tools/instantiate to be removed when DeleteSelf is set")
	}
	if _, err := os.Stat(filepath.Join(dst, readmeTemplateRel)); !os.IsNotExist(err) {
		t.Fatal("expected README.md.template to be removed after promotion")
	}
	readme, err := os.ReadFile(filepath.Join(dst, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(readme), "Creating a new service from this template") {
		t.Fatal("README.md should come from README.md.template, not the template’s long how-to README")
	}
	if !strings.Contains(string(readme), "Local development") {
		t.Fatal("promoted README should contain the stub from README.md.template")
	}
}
