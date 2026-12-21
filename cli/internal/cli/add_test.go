package cli

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

// addFake is installFake without its pack: a catalog, pinned files and
// claude on PATH with nothing installed.
func addFake(t *testing.T) (*fake, string) {
	t.Helper()
	f, root := packFake(t)
	f.onPath["pnpm"] = true
	f.results["pnpm --ve"] = result{"12.16.1\n", nil}
	write(t, filepath.Join(cacheOf(root), "catalog", "agents.jsonl"), `{"id":"agent:o/r:p/agents/rev.md","type":"agent","name":"reviewer","repo":"o/r","commit":"c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1c1","path":"p/agents/rev.md","plugins":["plugin:o/r:p"]}`+"\n")
	write(t, filepath.Join(pinnedRepo(f, "o--r", installSHA), "p", "skills", "s1", "SKILL.md"), "---\nname: s1\n---\n")
	write(t, filepath.Join(pinnedRepo(f, "o--r", installSHA), "p", "agents", "rev.md"), "---\nname: reviewer\n---\n")
	f.onPath["claude"] = true
	f.full = map[string]result{
		"claude plugin marketplace list --json": {"[]", nil},
		"claude plugin list --json":             {"[]", nil},
	}
	return f, root
}

func TestAddCreatesBuildsAndInstalls(t *testing.T) {
	f, root := addFake(t)
	if err := f.run("add", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	packs, _ := project.LoadPacks(root)
	want := project.Install{Target: "claude", Path: ".", Scope: "project"}
	if len(packs) != 1 || packs[0].Name != "work" || !reflect.DeepEqual(packs[0].Items, []string{"skill:o/r:p/skills/s1"}) ||
		len(packs[0].Installs) != 1 || packs[0].Installs[0] != want {
		t.Errorf("a pack named after the folder, holding the item and its install: %+v", packs)
	}
	if _, err := os.Stat(filepath.Join(root, ".ipm", "plugins", "work", "skills", "s1", "SKILL.md")); err != nil {
		t.Error("the pack is built")
	}
	if out := f.out.String(); !strings.Contains(out, "$ claude plugin install work@work-ipm --scope project") || !strings.Contains(out, "✓ installed work (project "+root+")") {
		t.Errorf("installed into Claude Code at project scope:\n%s", out)
	}
}

func TestAddReinstallsWhereRecorded(t *testing.T) {
	f, root := addFake(t)
	f.run("pack", "new", "kit")
	f.run("pack", "add", "kit", "skill:o/r:p/skills/s1")
	if err := f.run("install", "claude", "kit", "--scope", "local", "--path", root); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.calls = nil
	f.out.Reset()
	if err := f.run("add", "agent:o/r:p/agents/rev.md"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if runs := claudeRuns(f); len(runs) == 0 || !strings.Contains(strings.Join(runs, "\n"), "--scope local") || strings.Contains(strings.Join(runs, "\n"), "--scope project") {
		t.Errorf("reinstalled at the recorded scope only: %v", runs)
	}
	if _, err := os.Stat(filepath.Join(root, ".ipm", "plugins", "kit", "agents", "reviewer.md")); err != nil {
		t.Error("the new item is built")
	}
	if packs, _ := project.LoadPacks(root); len(packs[0].Installs) != 1 {
		t.Errorf("no second install record: %+v", packs[0].Installs)
	}
}

func TestAddRefusesBeforeWriting(t *testing.T) {
	f, root := addFake(t)
	if err := f.run("add", "skill:o/r:nope"); err == nil || !strings.Contains(err.Error(), "no item skill:o/r:nope") {
		t.Errorf("unknown ID: %v", err)
	}
	if err := f.run("add", "hook:o/r:p/hooks/hooks.json"); err == nil || !strings.Contains(err.Error(), "ipm pack add work plugin:o/r:p") {
		t.Errorf("an unpickable item names its plugin and the pack: %v", err)
	}
	f.onPath["claude"] = false
	if err := f.run("add", "skill:o/r:p/skills/s1"); err == nil || !strings.Contains(err.Error(), "--no-install") {
		t.Errorf("no claude and nowhere recorded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, project.File)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refusal writes no ipm.toml")
	}
	f.run("pack", "new", "a")
	f.run("pack", "new", "b")
	var usage *UsageError
	if err := f.run("add", "skill:o/r:p/skills/s1"); !errors.As(err, &usage) || !strings.Contains(err.Error(), "(a, b)") {
		t.Errorf("several packs and no --pack: %v", err)
	}
	if err := f.run("add", "-p", "Bad Name", "skill:o/r:p/skills/s1", "--no-install"); !errors.As(err, &usage) {
		t.Errorf("a pack name that isn't kebab-case: %v", err)
	}
	if packs, _ := project.LoadPacks(root); len(packs) != 2 || len(packs[0].Items)+len(packs[1].Items) != 0 {
		t.Errorf("nothing added: %+v", packs)
	}
}

func TestAddNoInstallOnlyBuilds(t *testing.T) {
	f, root := addFake(t)
	f.onPath["claude"] = false
	if err := f.run("add", "-p", "kit", "--no-install", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	packs, _ := project.LoadPacks(root)
	if len(packs) != 1 || packs[0].Name != "kit" || len(packs[0].Installs) != 0 || builds(f) != 1 {
		t.Errorf("built once, installed nowhere: %+v, %d builds", packs, builds(f))
	}
}

func TestAddGlobalPackName(t *testing.T) {
	f, _ := addFake(t)
	if err := f.run("add", "-g", "--no-install", "skill:o/r:p/skills/s1"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	scope, _ := currentScope(f.system(), true)
	if packs, _ := project.LoadPacks(scope.Root); len(packs) != 1 || packs[0].Name != "global" {
		t.Errorf("the user scope's first pack is global: %+v", packs)
	}
}
