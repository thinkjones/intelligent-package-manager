package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

const newSHA = "c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2"

// moveCatalog points the catalog's skill s1 and agent rev at newSHA, with
// their files in the pin store, as `ipm catalog sync --upgrade` would.
func moveCatalog(t *testing.T, f *fake, root string) {
	t.Helper()
	dir := filepath.Join(cacheOf(root), "catalog")
	write(t, filepath.Join(dir, "skills.jsonl"), `{"id":"skill:o/r:p/skills/s1","type":"skill","name":"s1","description":"Test first","tags":["testing"],"repo":"o/r","commit":"`+newSHA+`","path":"p/skills/s1","plugins":["plugin:o/r:p"]}`+"\n")
	write(t, filepath.Join(dir, "agents.jsonl"), `{"id":"agent:o/r:p/agents/rev.md","type":"agent","name":"reviewer","repo":"o/r","commit":"`+newSHA+`","path":"p/agents/rev.md","plugins":["plugin:o/r:p"]}`+"\n")
	write(t, filepath.Join(pinnedRepo(f, "o--r", newSHA), "p", "skills", "s1", "SKILL.md"), "---\nname: s1\n---\n")
	write(t, filepath.Join(pinnedRepo(f, "o--r", newSHA), "p", "agents", "rev.md"), "---\nname: reviewer\n---\n")
}

func lockSHA(t *testing.T, root, id string) string {
	t.Helper()
	lock, err := project.LoadLock(filepath.Join(root, ".ipm"))
	if err != nil {
		t.Fatal(err)
	}
	return lock[id].SHA
}

func TestOutdatedThenUpdate(t *testing.T) {
	f, root := claudeFake(t)
	if err := f.run("install", "claude", "kit"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("outdated"); err != nil || !strings.Contains(f.out.String(), "every pin matches your catalog (3 item(s) in 1 pack(s))") {
		t.Fatalf("current: %v\n%s", err, f.out.String())
	}
	moveCatalog(t, f, root)
	f.out.Reset()
	var exit *ExitError
	if err := f.run("outdated"); !errors.As(err, &exit) || exit.Code != 1 {
		t.Errorf("behind exits 1: %v", err)
	}
	out := f.out.String()
	if !regexpMatch(`kit\s+behind\s+c1c1c1c\s+c2c2c2c\s+skill:o/r:p/skills/s1`, out) || !regexpMatch(`kit\s+behind\s+c1c1c1c\s+c2c2c2c\s+agent:o/r:p/agents/rev.md`, out) ||
		strings.Contains(out, "plugin:o/r#e") || !strings.Contains(out, "2 of 3 item(s) differ") {
		t.Errorf("outdated:\n%s", out)
	}

	f.out.Reset()
	f.calls = nil
	if err := f.run("update"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	out = f.out.String()
	if !strings.Contains(out, "✓ skill:o/r:p/skills/s1  c1c1c1c → c2c2c2c") || strings.Contains(out, "plugin:o/r#e  ") {
		t.Errorf("each moved pin, once:\n%s", out)
	}
	if !strings.Contains(out, "✓ installed kit (project "+root+")") || builds(f) != 1 {
		t.Errorf("rebuilt once and reinstalled where recorded (%d builds):\n%s", builds(f), out)
	}
	if lockSHA(t, root, "skill:o/r:p/skills/s1") != newSHA {
		t.Error("the lock holds the new pin")
	}
	f.out.Reset()
	if err := f.run("outdated"); err != nil {
		t.Errorf("current after update: %v\n%s", err, f.out.String())
	}
	f.out.Reset()
	if err := f.run("update"); err != nil || !strings.Contains(f.out.String(), "every pin already matched your catalog") {
		t.Errorf("nothing to move: %v\n%s", err, f.out.String())
	}
}

func TestUpdateNamedPackMovesItsRepos(t *testing.T) {
	f, root := claudeFake(t)
	// A second repo, x/y, in its own pack.
	skills := filepath.Join(cacheOf(root), "catalog", "skills.jsonl")
	xy := func(sha string) string {
		return `{"id":"skill:x/y:sk","type":"skill","name":"sk","repo":"x/y","commit":"` + sha + `","path":"sk"}` + "\n"
	}
	data, _ := os.ReadFile(skills)
	write(t, skills, string(data)+xy(installSHA))
	write(t, filepath.Join(pinnedRepo(f, "x--y", installSHA), "sk", "SKILL.md"), "---\nname: sk\n---\n")
	f.run("pack", "new", "other")
	f.run("pack", "add", "other", "skill:x/y:sk")
	f.run("pack", "new", "solo")
	f.run("pack", "add", "solo", "agent:o/r:p/agents/rev.md")
	if err := f.run("pack", "build"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	moveCatalog(t, f, root)
	data, _ = os.ReadFile(skills)
	write(t, skills, string(data)+xy(newSHA))
	f.out.Reset()
	if err := f.run("update", "solo"); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if lockSHA(t, root, "agent:o/r:p/agents/rev.md") != newSHA || lockSHA(t, root, "skill:o/r:p/skills/s1") != newSHA {
		t.Errorf("solo's repo o/r moves whole, kit's skill in it too:\n%s", f.out.String())
	}
	if lockSHA(t, root, "skill:x/y:sk") != installSHA {
		t.Errorf("x/y, in no named pack, stays:\n%s", f.out.String())
	}
	if !strings.Contains(f.out.String(), "no recorded installs to update") {
		t.Errorf("nothing recorded:\n%s", f.out.String())
	}
	if err := f.run("update", "nope"); err == nil || !strings.Contains(err.Error(), "no pack nope") {
		t.Errorf("unknown pack: %v", err)
	}
}

func TestRepinScope(t *testing.T) {
	packs := []project.Pack{{Name: "a", Items: []string{"skill:o/r:s"}}, {Name: "b", Items: []string{"skill:o/r:t"}}, {Name: "c", Items: []string{"skill:x/y:u"}}}
	lock := map[string]project.LockItem{
		"skill:o/r:s": {ID: "skill:o/r:s", Repo: "o/r"}, "skill:o/r:t": {ID: "skill:o/r:t", Repo: "o/r"}, "skill:x/y:u": {ID: "skill:x/y:u", Repo: "x/y"},
	}
	drop, affected := repinScope(packs, []string{"a"}, lock)
	if !drop["skill:o/r:s"] || !drop["skill:o/r:t"] || drop["skill:x/y:u"] || !affected["a"] || !affected["b"] || affected["c"] {
		t.Errorf("a's repo, and b which shares it: drop %v affected %v", drop, affected)
	}
	if drop, affected := repinScope(packs, nil, lock); len(drop) != 3 || len(affected) != 3 {
		t.Errorf("no names: everything: drop %v affected %v", drop, affected)
	}
}

func TestUpdateRefusesUnknownTargetBeforeBuilding(t *testing.T) {
	f, root := claudeFake(t)
	data, _ := os.ReadFile(filepath.Join(root, project.File))
	write(t, filepath.Join(root, project.File), string(data)+"\n[[packs.kit.installs]]\ntarget = \"vim\"\n")
	moveCatalog(t, f, root)
	f.calls = nil
	if err := f.run("update"); err == nil || !strings.Contains(err.Error(), `unknown target "vim"`) || builds(f) != 0 {
		t.Errorf("refused before building: %v, %d builds", err, builds(f))
	}
	if lockSHA(t, root, "skill:o/r:p/skills/s1") != installSHA {
		t.Error("the lock is unchanged")
	}
}

func TestOutdatedNotBuiltAndGone(t *testing.T) {
	f, root := claudeFake(t)
	f.run("pack", "new", "more")
	f.run("pack", "add", "more", "plugin:o/r:p")
	write(t, filepath.Join(cacheOf(root), "catalog", "agents.jsonl"), "")
	f.out.Reset()
	if err := f.run("outdated"); err == nil {
		t.Error("want exit 1")
	}
	out := f.out.String()
	if !regexpMatch(`more\s+not built\s+—\s+c1c1c1c\s+plugin:o/r:p`, out) || !regexpMatch(`kit\s+gone from catalog\s+c1c1c1c\s+—\s+agent:o/r:p/agents/rev.md`, out) {
		t.Errorf("outdated:\n%s", out)
	}
}

func TestOutdatedNeedsPacks(t *testing.T) {
	f, _ := packFake(t)
	if err := f.run("outdated"); err == nil || !strings.Contains(err.Error(), "no packs in") {
		t.Errorf("got %v", err)
	}
}
