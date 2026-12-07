// Package main implements instantiate: literal-string replacement across this template
// repository so a fork matches your module path, binary name, GitHub URLs, container
// images, and environment-variable prefix. main.go parses flags; when -module is omitted,
// resolveModulePath reads the target module path from go.mod (e.g. after gonew).
package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/mod/modfile"
)

// Constants mirror strings baked into the committed template tree (go.mod, Dockerfile,
// workflows, HTML). instantiate replaces these with values derived from Options.
const (
	templateModule      = "go.rtnl.ai/go-service-template"
	templatePrefix      = "svc"
	templateCmdDir      = "go-service-template"
	templateServiceSlug = "go-service-template"
	templateGitHubOwner = "rotationalio"
	templateGitHubRepo  = "go-service-template"
	templateDockerHub   = "rotationalio/go-service-template"
	templateGCRImage    = "gcr.io/rotationalio-habanero/go-service-template"
	templateEnvUpper    = "SVC"
	instantiateToolRel  = "tools/instantiate"
)

// goFixIterations is how many times we run "go fix ./..." (successive fixers can apply in passes).
const goFixIterations = 3

// readmeTemplateRel is the project-level README stub; with -delete-self its content becomes README.md.
const readmeTemplateRel = "README.md.template"

// textExtensions lists file suffixes we treat as UTF-8 text for replacement.
var textExtensions = map[string]bool{
	".go": true, ".mod": true, ".sum": true, ".yaml": true, ".yml": true,
	".md": true, ".toml": true, ".html": true, ".txt": true, ".env": true,
}

// Options configures one Run invocation (normally built from CLI flags in main).
type Options struct {
	Root                string // Directory to rewrite (usually ".").
	Module              string // Target Go module path (CLI sets from go.mod when -module is omitted after gonew).
	Service             string // Binary and CLI name; empty uses last segment of Module.
	Prefix              string // confire env prefix; empty uses letters/digits from Service.
	GitHubOwner         string // GitHub org/user for badges and Docker Hub; filled from Module if possible.
	GitHubRepo          string // Repository name for badges and Docker Hub; filled from Module if possible.
	ContainerRepository string // Second registry image line (registry + path, no tag); empty uses GCR-style default.
	Version             string // If set, overwrites semver constants in pkg/version.go.
	Prerelease          string // Extra prerelease info when Version has no dash suffix.
	PrereleaseNum       int    // Numeric prerelease segment used with Prerelease.
	DryRun              bool   // Plan only; no writes and no post-edit Go toolchain.
	NoGolangTools       bool   // Skip go mod tidy, go fix, go vet, and go test after edits (default is to run them).
	SkipVerify          bool   // Skip scanning for leftover template substrings.
	DeleteSelf          bool   // Replace README.md from readmeTemplateRel, remove tools/instantiate when not DryRun.
}

// templateMarkerSubstrings returns distinctive strings that should exist in a
// fresh template checkout (used by tests before running replacements).
func templateMarkerSubstrings() []string {
	return []string{
		templateModule,
		`cmd/` + templateCmdDir,
		templateDockerHub,
		templateGCRImage,
		templateEnvUpper + "_",
	}
}

// resolveModulePath returns moduleFromFlag if non-empty. Otherwise it reads root/go.mod
// and returns the module path when that line no longer names the template (for example after
// gonew). If go.mod is missing, invalid, or still contains the template module, it returns an error.
func resolveModulePath(root, moduleFromFlag string) (string, error) {
	// Explicit -module always wins so callers can override go.mod.
	if t := strings.TrimSpace(moduleFromFlag); t != "" {
		return t, nil
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}

	// Module root is where go.mod lives (-root).
	gm := filepath.Join(absRoot, "go.mod")
	data, err := os.ReadFile(gm)
	if err != nil {
		return "", fmt.Errorf("read go.mod: %w (set -module, or run gonew so go.mod names your module)", err)
	}

	f, err := modfile.Parse(gm, data, nil)
	if err != nil {
		return "", fmt.Errorf("parse go.mod: %w", err)
	}
	if f.Module == nil {
		return "", fmt.Errorf("go.mod has no module directive; set -module")
	}
	p := strings.TrimSpace(f.Module.Mod.Path)
	if p == "" {
		return "", fmt.Errorf("go.mod has an empty module path; set -module")
	}

	// Fresh GitHub-template clones still say templateModule; refuse so we never partially rename.
	if p == templateModule {
		return "", fmt.Errorf("go.mod still names the template module %q; run gonew with your module path first, or set -module", templateModule)
	}
	return p, nil
}

// resolveContext derives the service slug, env prefix, GitHub and image labels from Module
// and optional overrides. Defaults come from templateGitHub* when parsing does not fill a value.
func resolveContext(opts Options) (svc, pfx, owner, repo, dockerHub, containerRepo, newEnvUpper string, err error) {
	if opts.Module == "" {
		return "", "", "", "", "", "", "", fmt.Errorf("module path is required")
	}
	// Command name and config prefix.
	svc = opts.Service
	if svc == "" {
		svc = lastPathElement(opts.Module)
	}
	if svc == "" {
		return "", "", "", "", "", "", "", fmt.Errorf("could not derive service name from module path")
	}
	pfx = opts.Prefix
	if pfx == "" {
		pfx = sanitizePrefix(svc)
	}
	if pfx == "" {
		return "", "", "", "", "", "", "", fmt.Errorf("invalid empty prefix after sanitization")
	}

	// README, CI, and Docker Hub: owner/repo for hub, and registry second line for workflows.
	owner = opts.GitHubOwner
	repo = opts.GitHubRepo
	if owner == "" || repo == "" {
		o, r, ok := parseGitHubModule(opts.Module)
		if ok {
			if owner == "" {
				owner = o
			}
			if repo == "" {
				repo = r
			}
		}
	}
	// Non-GitHub module paths cannot parse owner/repo; keep template placeholders for badges.
	if owner == "" {
		owner = templateGitHubOwner
	}
	if repo == "" {
		repo = templateGitHubRepo
	}
	dockerHub = owner + "/" + repo
	containerRepo = opts.ContainerRepository
	if containerRepo == "" {
		containerRepo = "gcr.io/" + owner + "-habanero/" + repo
	}

	// Confire turns PREFIX_LOG_LEVEL into PREFIX_FIELD_NAME env vars.
	newEnvUpper = strings.ReplaceAll(strings.ToUpper(pfx), "-", "_")
	return svc, pfx, owner, repo, dockerHub, containerRepo, newEnvUpper, nil
}

// Run applies template substitutions end-to-end: text rewrite, cmd dir rename, optional
// version.go rewrite, default post-edit Go toolchain (unless NoGolangTools), optional leftover
// scan, optional README promotion plus deletion of this tool when DeleteSelf is set.
// It returns human-readable step labels (printed by main).
func Run(opts Options) ([]string, error) {
	svc, pfx, owner, repo, dockerHub, containerRepo, newEnvUpper, err := resolveContext(opts)
	if err != nil {
		return nil, err
	}

	repls := buildReplacementPairs(opts.Module, svc, pfx, owner, repo, dockerHub, containerRepo, newEnvUpper)

	absRoot, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, err
	}

	// 1) Sweep the tree and replace literals (skip tools/instantiate); edits lists changed paths.
	edits, err := applyReplacementsToFiles(absRoot, repls, opts.DryRun)
	if err != nil {
		return nil, err
	}

	// 2) Rename cmd/<templateCmdDir> → cmd/<svc> so imports and paths match replacements.
	if r, err := renameCmdDir(absRoot, svc, opts.DryRun); err != nil {
		return nil, err
	} else if r != "" {
		edits = append(edits, r)
	}

	// 3) Optional: rewrite semver constants in pkg/version.go and gofmt that file only.
	if opts.Version != "" {
		edits = append(edits, "rewrite: pkg/version.go (semver constants)")
		if !opts.DryRun {
			vpath := filepath.Join(absRoot, "pkg", "version.go")
			if err := rewriteVersion(vpath, opts.Version, opts.Prerelease, opts.PrereleaseNum); err != nil {
				return nil, err
			}

			gfmt := exec.Command("gofmt", "-w", vpath)
			gfmt.Dir = absRoot
			_ = gfmt.Run() // formatting failure is unlikely after regexp edits; ignore exit status
		}
	}

	// 4) By default: go mod tidy, repeated go fix, go vet, go test (warnings only if a step fails).
	if !opts.NoGolangTools && !opts.DryRun {
		toolEdits := runPostEditGolangTools(absRoot)
		edits = append(edits, toolEdits...)
	}

	// 5) Ensure every repl “from” string is gone outside tools/instantiate (unless skipped).
	// Dry run leaves the disk unchanged, so verification would always fail against the template.
	if !opts.DryRun && !opts.SkipVerify {
		if err := verifyNoReplacementLeftovers(absRoot, repls); err != nil {
			return nil, err
		}
	}

	// 6) Optional: replace README.md from README.md.template (already rewritten in step 1), then remove tools/instantiate.
	if opts.DeleteSelf && !opts.DryRun {
		msg, err := promoteReadmeFromTemplate(absRoot)
		if err != nil {
			return nil, err
		}
		edits = append(edits, msg)

		toolDir := filepath.Join(absRoot, instantiateToolRel)
		if err := os.RemoveAll(toolDir); err != nil {
			return nil, fmt.Errorf("remove instantiate tool: %w", err)
		}
		edits = append(edits, "removed scaffold at "+instantiateToolRel)
	}

	return edits, nil
}

// promoteReadmeFromTemplate copies README.md.template over README.md and deletes the template file.
// Both paths should already contain substitutes from applyReplacementsToFiles (step 1).
func promoteReadmeFromTemplate(absRoot string) (string, error) {
	src := filepath.Join(absRoot, readmeTemplateRel)
	b, err := os.ReadFile(src)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", readmeTemplateRel, err)
	}
	dst := filepath.Join(absRoot, "README.md")
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		return "", fmt.Errorf("write README.md: %w", err)
	}
	if err := os.Remove(src); err != nil {
		return "", fmt.Errorf("remove %s: %w", readmeTemplateRel, err)
	}
	return fmt.Sprintf("replaced README.md using %s", readmeTemplateRel), nil
}

// runPostEditGolangTools runs go mod tidy, go fix (goFixIterations times), go vet ./..., and
// go test ./... from absRoot. It returns one log line per successful step. If a step fails, it
// writes a warning to stderr and continues with the rest (non-fatal for Run).
func runPostEditGolangTools(absRoot string) []string {
	var edits []string

	runGo := func(args []string, logLine string) {
		cmd := exec.Command("go", args...)
		cmd.Dir = absRoot
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "instantiate: warning: %s failed: %v\n", logLine, err)
			return
		}
		edits = append(edits, logLine)
	}

	runGo([]string{"mod", "tidy"}, "post-edit: go mod tidy")
	for i := range goFixIterations {
		runGo([]string{"fix", "./..."}, fmt.Sprintf("post-edit: go fix ./... (%d/%d)", i+1, goFixIterations))
	}
	runGo([]string{"vet", "./..."}, "post-edit: go vet ./...")
	runGo([]string{"test", "./..."}, "post-edit: go test ./...")

	return edits
}

// buildReplacementPairs returns every old→new literal pair for applyReplacementsToFiles.
// Order within the slice does not matter; Run sorts by descending old-string length before apply.
func buildReplacementPairs(modulePath, svc, pfx, owner, repo, dockerHub, containerRepo, newEnvUpper string) []struct{ old, new string } {
	repls := []struct{ old, new string }{
		// Module path and GOPATH-style slashes (Dockerfile, CI paths).
		{templateModule, modulePath},
		{filepath.ToSlash(templateModule), filepath.ToSlash(modulePath)},
		// Command binary paths and air/tmp outputs.
		{"cmd/" + templateCmdDir, "cmd/" + svc},
		{`./cmd/` + templateCmdDir, `./cmd/` + svc},
		{`./tmp/bin/` + templateServiceSlug, `./tmp/bin/` + svc},
		{`/go/bin/` + templateServiceSlug, `/go/bin/` + svc},
		{`/usr/local/bin/` + templateServiceSlug, `/usr/local/bin/` + svc},
		// Server and telemetry identifiers.
		{`Prefix = "` + templatePrefix + `"`, `Prefix = "` + pfx + `"`},
		{templateServiceSlug + ` server started`, svc + ` server started`},
		{`ServiceName       = "` + templateServiceSlug + `"`, `ServiceName       = "` + svc + `"`},
		{`DefaultServiceName = "` + templateServiceSlug + `"`, `DefaultServiceName = "` + svc + `"`},
		{`Name:    "` + templateServiceSlug + `"`, `Name:    "` + svc + `"`},
		{`OTEL_SERVICE_NAME=` + templateServiceSlug, `OTEL_SERVICE_NAME=` + svc},
		{"\"OTEL_SERVICE_NAME\":     \"" + templateServiceSlug + "\"", "\"OTEL_SERVICE_NAME\":     \"" + svc + "\""},
		{`ServiceName: "` + templateServiceSlug + `"`, `ServiceName: "` + svc + `"`},
		// Registry and README URLs.
		{templateDockerHub, dockerHub},
		{templateGCRImage, containerRepo},
		{`github.com/` + templateGitHubOwner + `/` + templateGitHubRepo, `github.com/` + owner + `/` + repo},
		{`https://github.com/` + templateGitHubOwner + `/` + templateGitHubRepo + `/`, `https://github.com/` + owner + `/` + repo + `/`},
		// Docs and templates (CLI usage, Docker labels, HTML).
		{`Usage:   "HTTP service built from ` + templateServiceSlug + `."`, `Usage:   "HTTP service ` + svc + `."`},
		{`LABEL maintainer="` + templateServiceSlug + `"`, `LABEL maintainer="` + svc + `"`},
		{`<meta name="author" content="` + templateServiceSlug + `">`, `<meta name="author" content="` + svc + `">`},
		{`&copy; {{ currentYear }} ` + templateServiceSlug, `&copy; {{ currentYear }} ` + svc},
		{"  " + templateServiceSlug + ":\n", "  " + svc + ":\n"},
		{"    name: " + templateServiceSlug + "\n", "    name: " + svc + "\n"},
		{"# " + templateServiceSlug + "\n", "# " + repo + "\n"},
		{"./bin/go-service-template", "./bin/" + svc},
	}
	// Line-style environment variable prefix (e.g. SVC_ → MYAPP_).
	if templateEnvUpper+"_" != newEnvUpper+"_" {
		repls = append(repls, struct{ old, new string }{templateEnvUpper + "_", newEnvUpper + "_"})
	}
	// Longer patterns first so shorter overlapping fragments do not truncate matches early.
	sort.Slice(repls, func(i, j int) bool { return len(repls[i].old) > len(repls[j].old) })
	return repls
}

// applyReplacementsToFiles walks absRoot depth-first, applies repls to each candidate text file,
// and records relative paths whose contents changed. It skips .git and tools/instantiate.
func applyReplacementsToFiles(absRoot string, repls []struct{ old, new string }, dryRun bool) ([]string, error) {
	var edits []string // relative paths with a short "substitutions in …" prefix for stdout

	err := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(absRoot, path)
		if rel == "." {
			return nil
		}

		if d.IsDir() {
			// Never mutate VCS metadata.
			if filepath.Base(path) == ".git" {
				return fs.SkipDir
			}
			return nil
		}

		// Leave this tool’s sources untouched so template constants remain matchable / debuggable.
		if strings.HasPrefix(rel, instantiateToolRel+string(os.PathSeparator)) {
			return nil
		}
		if !shouldProcessFile(path) {
			return nil
		}

		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		orig := string(b)
		out := orig

		// Order matches buildReplacementPairs (longest keys first).
		for _, r := range repls {
			out = strings.ReplaceAll(out, r.old, r.new)
		}

		if out != orig {
			edits = append(edits, "substitutions in "+rel)

			if !dryRun {
				if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
					return err
				}
			}
		}

		return nil
	})
	return edits, err
}

// renameCmdDir performs cmd/templateCmdDir → cmd/svc when svc differs from the template folder name.
func renameCmdDir(absRoot, svc string, dryRun bool) (string, error) {
	oldCmd := filepath.Join(absRoot, "cmd", templateCmdDir)
	newCmd := filepath.Join(absRoot, "cmd", svc)

	if oldCmd == newCmd {
		return "", nil
	}

	if dryRun {
		return fmt.Sprintf("would rename directory cmd/%s -> cmd/%s", templateCmdDir, svc), nil
	}

	if _, err := os.Stat(newCmd); err == nil {
		return "", fmt.Errorf("target cmd directory already exists: %s", newCmd)
	}

	if err := os.Rename(oldCmd, newCmd); err != nil {
		return "", err
	}
	return fmt.Sprintf("renamed directory cmd/%s -> cmd/%s", templateCmdDir, svc), nil
}

// verifyNoReplacementLeftovers fails if any replacement "from" text still appears
// outside the instantiate tool folder (means a file was missed or only partly updated).
func verifyNoReplacementLeftovers(absRoot string, repls []struct{ old, new string }) error {
	seen := make(map[string]bool)
	var leftovers []string
	for _, r := range repls {
		// Identity pairs are no-ops; dedupe so we scan each distinct old string once.
		if r.old == r.new || seen[r.old] {
			continue
		}
		seen[r.old] = true

		// One repo-wide grep per distinct “from” string (same visibility rules as applyReplacementsToFiles).
		hits, err := findSubstringInRepo(absRoot, r.old)
		if err != nil {
			return err
		}
		if len(hits) > 0 {
			leftovers = append(leftovers, fmt.Sprintf("%q still in: %s", r.old, strings.Join(hits, ", ")))
		}
	}

	if len(leftovers) > 0 {
		return fmt.Errorf("verification failed — template text was not fully replaced:\n%s", strings.Join(leftovers, "\n"))
	}
	return nil
}

// findSubstringInRepo lists relative paths under absRoot where needle appears in processed text files,
// excluding tools/instantiate (mirrors applyReplacementsToFiles).
func findSubstringInRepo(absRoot, needle string) ([]string, error) {
	if needle == "" {
		return nil, nil
	}

	var hits []string
	err := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(absRoot, path)

		if d.IsDir() {
			if filepath.Base(path) == ".git" {
				return fs.SkipDir
			}
			return nil
		}

		if strings.HasPrefix(rel, instantiateToolRel+string(os.PathSeparator)) {
			return nil
		}
		if !shouldProcessFile(path) {
			return nil
		}

		// Whole-file scan; paths stay small enough that repeated reads are acceptable.
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		if strings.Contains(string(b), needle) {
			hits = append(hits, rel)
		}

		return nil
	})

	return hits, err
}

// lastPathElement returns the segment after the last slash in a module path.
func lastPathElement(mod string) string {
	mod = strings.TrimSpace(mod)
	mod = strings.TrimSuffix(mod, "/")
	if mod == "" {
		return ""
	}
	if i := strings.LastIndex(mod, "/"); i >= 0 {
		return mod[i+1:]
	}
	return mod
}

// parseGitHubModule reads owner and repo from a github.com/… module path.
func parseGitHubModule(mod string) (owner, repo string, ok bool) {
	const p = "github.com/"
	if !strings.HasPrefix(mod, p) {
		return "", "", false
	}
	rest := strings.TrimPrefix(mod, p)
	parts := strings.Split(rest, "/")
	if len(parts) < 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// sanitizePrefix builds a safe lowercase prefix for environment variables from a service name.
func sanitizePrefix(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if b.Len() > 0 {
		return b.String()
	}
	return "app"
}

// shouldProcessFile reports whether a path is a text file we rewrite.
func shouldProcessFile(path string) bool {
	base := filepath.Base(path)
	if base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(path))
	if base == ".env.template" || strings.HasSuffix(base, ".env.template") {
		return true
	}
	if base == readmeTemplateRel {
		return true
	}
	return textExtensions[ext]
}

// rewriteVersion replaces VersionMajor/Minor/Patch, VersionReleaseLevel, and VersionReleaseNumber
// in pkg/version.go using regexp edits; the caller runs gofmt afterward.
func rewriteVersion(path, ver, preLevel string, preNum int) error {
	// Phase A — Parse semver string into major.minor.patch and optional -tail prerelease.
	main := ver
	var tail string
	if before, after, ok := strings.Cut(ver, "-"); ok {
		main = before
		tail = after
	}
	parts := strings.Split(main, ".")
	if len(parts) != 3 {
		return fmt.Errorf("version must be major.minor.patch, got %q", ver)
	}

	maj, err := parseUint(parts[0])
	if err != nil {
		return fmt.Errorf("version: %w", err)
	}
	min, err := parseUint(parts[1])
	if err != nil {
		return fmt.Errorf("version: %w", err)
	}
	pat, err := parseUint(parts[2])
	if err != nil {
		return fmt.Errorf("version: %w", err)
	}

	// Phase B — Resolve prerelease level/number from ver’s hyphen suffix or CLI flags.
	var level string
	var num int
	if tail != "" {
		// Examples: "beta.3" → level beta, num 3; "alpha" → level alpha, num 0.
		if i := strings.LastIndex(tail, "."); i >= 0 {
			level = tail[:i]
			num, err = parseInt(tail[i+1:])
			if err != nil {
				return fmt.Errorf("prerelease in version: %w", err)
			}
		} else {
			level = tail
			num = 0
		}
	} else if preLevel != "" {
		level = preLevel
		num = preNum
	} else {
		level = "final"
		num = 0
	}

	// Phase C — Read version.go, substitute const values, write back.
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := string(b)

	// Match const lines in pkg/version.go by name (regex); caller formats with gofmt.
	s = replaceConstInt(s, "VersionMajor", maj)
	s = replaceConstInt(s, "VersionMinor", min)
	s = replaceConstInt(s, "VersionPatch", pat)
	s = replaceConstString(s, "VersionReleaseLevel", level)
	s = replaceConstInt(s, "VersionReleaseNumber", num)

	return os.WriteFile(path, []byte(s), 0o644)
}

// replaceConstInt sets a Go const int line by name.
func replaceConstInt(src, name string, v int) string {
	re := regexp.MustCompile(fmt.Sprintf(`(%s\s*=\s*)\d+`, regexp.QuoteMeta(name)))
	return re.ReplaceAllString(src, fmt.Sprintf("${1}%d", v))
}

// replaceConstString sets a Go const string line by name.
func replaceConstString(src, name, v string) string {
	re := regexp.MustCompile(regexp.QuoteMeta(name) + `\s*=\s*"[^"]*"`)
	return re.ReplaceAllStringFunc(src, func(_ string) string {
		return name + " = " + strconv.Quote(v)
	})
}

// parseUint parses a non-negative decimal integer string.
func parseUint(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("empty number")
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid digit in %q", s)
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}

// parseInt parses a signed decimal integer string.
func parseInt(s string) (int, error) {
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	n, err := parseUint(s)
	if err != nil {
		return 0, err
	}
	if neg {
		n = -n
	}
	return n, nil
}

// moduleRootDir runs “go list -m” from cwd and returns the main module directory (tests only).
func moduleRootDir() (string, error) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// copyRepoTree mirrors src into dst for integration tests: dirs mkdir’d, files streamed,
// skipping .git, tmp, and vendor.
func copyRepoTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		base := filepath.Base(path)

		if d.IsDir() {
			// Avoid cloning noise and huge trees into temp workspaces.
			switch base {
			case ".git", "tmp", "vendor":
				return fs.SkipDir
			}
			dstDir := filepath.Join(dst, rel)
			return os.MkdirAll(dstDir, 0o755)
		}

		// Regular file: stream bytes (preserve metadata loosely enough for tests).
		return copyOneFile(path, filepath.Join(dst, rel))
	})
}

// copyOneFile copies a single regular file, creating parent directories as needed.
func copyOneFile(srcPath, dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}

	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

// assertTemplateMarkersPresent checks go.mod and scans for templateMarkerSubstrings before Run (tests).
func assertTemplateMarkersPresent(root string) error {
	modPath := filepath.Join(root, "go.mod")
	b, err := os.ReadFile(modPath)
	if err != nil {
		return fmt.Errorf("read go.mod: %w", err)
	}

	// Quick sanity: copy still identifies as this template module.
	if !strings.Contains(string(b), templateModule) {
		return fmt.Errorf("%s: expected module line containing %q", modPath, templateModule)
	}

	// Broader check: distinctive strings still appear somewhere outside tools/instantiate.
	for _, marker := range templateMarkerSubstrings() {
		found, err := findSubstringInRepo(root, marker)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return fmt.Errorf("expected template marker %q somewhere under %s", marker, root)
		}
	}
	return nil
}
