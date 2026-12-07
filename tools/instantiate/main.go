// Command-line entry for instantiate. All library behavior and string-replacement rules
// live in instantiate.go; this file only binds flag names to Options and prints Run’s log lines.
package main

import (
	"flag"
	"fmt"
	"os"
)

// main parses flags, resolves the module path (explicit or from go.mod), validates
// incompatible flag pairs, runs Run, prints one line per completed step, and on -dry-run notes dry run.
func main() {
	root := flag.String("root", ".", "repository root")
	modulePath := flag.String("module", "", "Go module path (required unless go.mod already names your module, e.g. after gonew)")
	service := flag.String("service", "", "command and service name (default: last segment of -module)")
	prefix := flag.String("prefix", "", "lowercase prefix for environment variables (default: letters and digits from -service)")
	githubOwner := flag.String("github-owner", "", "GitHub user or org for README badges and Docker Hub image (default: from -module if host is github.com, else template default)")
	githubRepo := flag.String("github-repo", "", "GitHub repository name for badges and images (default: from -module if host is github.com, else template default)")
	containerRepository := flag.String("container-repository", "", "full container image repository (registry + path, no tag), e.g. ghcr.io/myorg/my-service (default: gcr.io/<github-owner>-habanero/<github-repo>)")
	version := flag.String("version", "", "if set, rewrite pkg/version.go (e.g. 0.1.0 or 1.0.0-beta.2)")
	prerelease := flag.String("prerelease", "", "with -version: release level if the version string has no prerelease part (e.g. alpha); omit for a final release")
	prereleaseNum := flag.Int("prerelease-number", 0, "with -version and -prerelease: number after the level (0 to omit)")
	dryRun := flag.Bool("dry-run", false, "print planned edits only; no writes and no post-edit go toolchain")
	noGolangTools := flag.Bool("no-golang-tools", false, "skip go mod tidy, go fix, go vet, and go test after edits (they run by default)")
	skipVerify := flag.Bool("skip-verify", false, "skip the scan for leftover template text")
	deleteSelf := flag.Bool("delete-self", false, "replace README.md from README.md.template, then remove tools/instantiate (cannot be used with -dry-run)")

	flag.Parse()

	// Target module: -module if set; otherwise first non-template line in <root>/go.mod.
	mod, err := resolveModulePath(*root, *modulePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "instantiate:", err)
		os.Exit(2)
	}

	// Deleting the tool implies a real run; dry run never removes files.
	if *deleteSelf && *dryRun {
		fmt.Fprintln(os.Stderr, "instantiate: -delete-self cannot be used with -dry-run")
		os.Exit(2)
	}

	opts := Options{
		Root:                *root,
		Module:              mod,
		Service:             *service,
		Prefix:              *prefix,
		GitHubOwner:         *githubOwner,
		GitHubRepo:          *githubRepo,
		ContainerRepository: *containerRepository,
		Version:             *version,
		Prerelease:          *prerelease,
		PrereleaseNum:       *prereleaseNum,
		DryRun:              *dryRun,
		NoGolangTools:       *noGolangTools,
		SkipVerify:          *skipVerify,
		DeleteSelf:          *deleteSelf,
	}

	edits, err := Run(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "instantiate:", err)
		os.Exit(1)
	}

	// Human-readable audit trail (paths touched, post-edit go steps, etc.).
	for _, e := range edits {
		fmt.Println(e)
	}
	if *dryRun {
		fmt.Println("(dry run: nothing written; lines above are planned changes only)")
	}
}
