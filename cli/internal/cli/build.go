package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/assemble"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/marketplace"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"

	"github.com/spf13/cobra"
)

func newPackBuildCmd(sys System, global *bool) *cobra.Command {
	var update, noValidate bool
	cmd := &cobra.Command{
		Use:   "build",
		Short: "build each pack in ipm.toml into a Claude Code plugin under .ipm/ (-g for your user scope)",
		Args:  noArgs,
		RunE:  func(*cobra.Command, []string) error { return runBuild(sys, *global, update, noValidate) },
	}
	cmd.Flags().BoolVar(&update, "update", false, "re-pin every item to the commit in your current catalog")
	cmd.Flags().BoolVar(&noValidate, "no-validate", false, "skip claude plugin validate --strict")
	return cmd
}

// buildFormat changes when what a build writes changes shape, so a build by
// an older ipm is stale even when the version doesn't say so (every build
// from a checkout is "dev"). 2: the marketplace points at files in place.
const buildFormat = "2"

// buildStamp is a hex SHA-256 over the packs, the lock, ipm's version and the
// build format: what a build is made from.
func buildStamp(scope project.Scope, version string) (string, error) {
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return "", err
	}
	lock, err := os.ReadFile(filepath.Join(scope.IPMDir(), project.LockFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(project.PacksDigest(packs)))
	h.Write([]byte{0})
	h.Write(lock)
	h.Write([]byte{0})
	h.Write([]byte(version))
	h.Write([]byte{0})
	h.Write([]byte(buildFormat))
	// Local folders have no commit to pin, so their files are hashed: an
	// edit, a new skill or a deleted one makes the build stale. Packs
	// without any keep the stamp they had.
	if slices.ContainsFunc(packs, func(p project.Pack) bool { return len(p.Agents)+len(p.Skills) > 0 }) {
		local, err := assemble.LocalDigest(scope.Root, packs)
		if err != nil {
			return "", err
		}
		h.Write([]byte{0})
		h.Write([]byte(local))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// scopePacks is the scope's packs with their local agents and skills ahead
// of their picked items, and its lock with those local items added: what a
// planner takes. warns is for a build into Claude Code to print.
func scopePacks(scope project.Scope, lock map[string]project.LockItem) ([]project.Pack, []string, error) {
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return nil, nil, err
	}
	return assemble.WithLocal(scope.Root, packs, lock)
}

// scopeRepoFolders is repoFolders plus the scope's root, where local items
// are read from.
func scopeRepoFolders(sys System, scope project.Scope, repos map[string]string) (map[string]string, error) {
	out, err := repoFolders(sys, repos)
	if err != nil {
		return nil, err
	}
	out[assemble.LocalRepo] = scope.Root
	return out, nil
}

// buildCurrent reports whether scope's .ipm holds a build made from its
// current packs, lock and ipm version.
func buildCurrent(sys System, scope project.Scope) bool {
	dir := scope.IPMDir()
	for _, p := range []string{filepath.Join(dir, "plugins"), marketplace.Path(scope.Root)} {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	have, err := os.ReadFile(filepath.Join(dir, project.StampFile))
	if err != nil {
		return false
	}
	want, err := buildStamp(scope, sys.Version)
	return err == nil && strings.TrimSpace(string(have)) == want
}

// pluginJSON is a built pack's manifest, fields in a fixed order.
type pluginJSON struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
	Author      struct {
		Name string `json:"name"`
	} `json:"author"`
	Dependencies []string `json:"dependencies,omitempty"`
	Metadata     struct {
		IPM struct {
			Items []map[string]string `json:"items"`
		} `json:"ipm"`
	} `json:"metadata"`
}

var unsafeName = regexp.MustCompile(`[^a-z0-9._-]+`)

// runBuild builds every pack in the scope's ipm.toml into a plugin under
// .ipm/plugins (git-ignored: Muse Code installs from it) and writes the
// marketplace beside ipm.toml, in .claude-plugin/marketplace.json, pointing
// at every file where it is, so the folder (a repo, once committed) is the
// marketplace. Nothing is written until every
// item resolves.
func runBuild(sys System, global, update, noValidate bool) error {
	return build(sys, global, update, noValidate, true)
}

// build is ipm pack build; hints adds the commands to install the result in
// Claude Code, which install claude runs itself instead.
func build(sys System, global, update, noValidate, hints bool) error {
	return buildDropping(sys, global, update, nil, noValidate, hints)
}

// buildDropping is build that first drops the pins of the IDs in drop from
// the lock it reads, so they resolve again from the catalog. The lock on
// disk changes only when the build succeeds.
func buildDropping(sys System, global, update bool, drop map[string]bool, noValidate, hints bool) error {
	scope, err := currentScope(sys, global)
	if err != nil {
		return err
	}
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return err
	}
	if len(packs) == 0 {
		return fmt.Errorf("no packs in %s — create one with `ipm pack new <name>`", filepath.Join(scope.Root, project.File))
	}
	p, err := ipmPaths(sys)
	if err != nil {
		return err
	}
	dir := scope.IPMDir()
	lock := map[string]project.LockItem{}
	if !update {
		if lock, err = project.LoadLock(dir); err != nil {
			return err
		}
		for id := range drop {
			delete(lock, id)
		}
	}
	packs, localWarns, err := assemble.WithLocal(scope.Root, packs, lock)
	if err != nil {
		return err
	}
	for _, w := range localWarns {
		fmt.Fprintf(sys.Stdout, "%s %s\n", warn, w)
	}
	items, err := assemble.Resolve(packs, lock, p.Catalog())
	if err != nil {
		return err
	}
	plan, err := assemble.Build(packs, items)
	if err != nil {
		return err
	}
	for _, w := range plan.Warnings {
		fmt.Fprintf(sys.Stdout, "%s %s\n", warn, w)
	}

	mpPath := marketplace.Path(scope.Root)
	if _, err := os.Stat(mpPath); err == nil && !marketplace.IsOurs(mpPath) {
		return fmt.Errorf("%s exists and was not written by ipm — ipm pack build writes the packs' marketplace there; move that file, or keep ipm.toml in another folder", mpPath)
	}
	repos, err := scopeRepoFolders(sys, scope, plan.Repos)
	if err != nil {
		return err
	}
	// Older builds fetched repos into .ipm itself, and wrote the marketplace
	// there.
	for _, old := range []string{"package.json", "pnpm-lock.yaml", ".pnpmfile.cjs", "node_modules", ".claude-plugin"} {
		if err := os.RemoveAll(filepath.Join(dir, old)); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(project.StampFile+"\nplugins/\nplugins.tmp/\n.gascity/\nmuse/\n"), 0o644); err != nil {
		return err
	}

	owner := "ipm"
	if out, err := sys.Output(scope.Root, "git", "config", "user.name"); err == nil && strings.TrimSpace(out) != "" {
		owner = strings.TrimSpace(out)
	}
	// Build into plugins.tmp and swap it in, so a failure keeps the last
	// good build; the lock is written only once the build is in place.
	plugins, staging := filepath.Join(dir, "plugins"), filepath.Join(dir, "plugins.tmp")
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	var entries []any
	var names []string
	published := map[string]string{} // marketplace entry name → its pack
	for _, pp := range plan.Packs {
		if pp.Description == "" {
			pp.Description = defaultDescription(pp.Name)
		}
		pluginDir := filepath.Join(staging, pp.Name)
		if err := assemble.Place(pp, repos, pluginDir, os.Link); err != nil {
			return err
		}
		var pj pluginJSON
		pj.Name, pj.Description, pj.Version, pj.Dependencies = pp.Name, pp.Description, "0.0.0-ipm", pp.DepNames()
		pj.Author.Name = owner
		pj.Metadata.IPM.Items = pp.Items()
		if pj.Metadata.IPM.Items == nil {
			pj.Metadata.IPM.Items = []map[string]string{}
		}
		if err := writeJSON(filepath.Join(pluginDir, ".claude-plugin", "plugin.json"), pj); err != nil {
			return err
		}
		// The marketplace points at each file where it is, never at
		// .ipm, which is git-ignored: a clone of the project is the
		// marketplace.
		packEntries, warns, err := assemble.ClaudeEntries(pp, repos)
		if err != nil {
			return err
		}
		for _, w := range warns {
			fmt.Fprintf(sys.Stdout, "%s %s: %s\n", warn, pp.Name, w)
		}
		for _, e := range packEntries {
			name := entryName(e)
			if prev, clash := published[name]; clash {
				return fmt.Errorf("pack %s would publish %q, already published by pack %s — rename a pack", pp.Name, name, prev)
			}
			published[name] = pp.Name
		}
		entries = append(entries, packEntries...)
		names = append(names, pp.Name)
		fmt.Fprintf(sys.Stdout, "%s %s: %d item(s), %d plugin dependency(ies)\n", ok, pp.Name, len(pp.Files), len(pp.Deps))
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	if err := os.RemoveAll(plugins); err != nil {
		return err
	}
	if err := os.Rename(staging, plugins); err != nil {
		return err
	}
	name := marketName(scope)
	m := marketplace.Build(entries, names, marketplace.Options{Name: name, Owner: owner, Description: "ipm packs: " + strings.Join(names, ", ")})
	if err := marketplace.Write(mpPath, m); err != nil {
		return err
	}
	if err := project.SaveLock(dir, assemble.WithoutLocal(items)); err != nil {
		return err
	}

	if noValidate {
		fmt.Fprintln(sys.Stdout, "validate: skipped (--no-validate)")
	} else if _, err := sys.LookPath("claude"); err != nil {
		fmt.Fprintln(sys.Stdout, "validate: skipped (claude not on PATH)")
	} else if out, err := sys.Output(scope.Root, "claude", "plugin", "validate", "--strict", mpPath); err != nil {
		fmt.Fprintln(sys.Stdout, strings.TrimSpace(out))
		fmt.Fprintf(sys.Stdout, "%s claude plugin validate --strict failed\n", bad)
		return &ExitError{Code: 1}
	} else {
		fmt.Fprintln(sys.Stdout, "validate: ok")
	}
	stamp, err := buildStamp(scope, sys.Version)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, project.StampFile), []byte(stamp+"\n"), 0o644); err != nil {
		return err
	}
	if !hints {
		return nil
	}
	fmt.Fprintf(sys.Stdout, "\nInstall in Claude Code: ipm install claude\nOr wire it yourself:\n  claude plugin marketplace add %s\n", scope.Root)
	return nil
}

// entryName is a marketplace entry's name: an Entry, or an upstream entry
// kept as a map.
func entryName(e any) string {
	if m, ok := e.(map[string]any); ok {
		return fmt.Sprint(m["name"])
	}
	return e.(marketplace.Entry).Name
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// marketName is the name of the marketplace ipm pack build builds for scope:
// <project folder>-ipm, or ipm-global for the user scope.
func marketName(scope project.Scope) string {
	if scope.Global {
		return "ipm-global"
	}
	return strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(filepath.Base(scope.Root)), "-"), "-.") + "-ipm"
}
