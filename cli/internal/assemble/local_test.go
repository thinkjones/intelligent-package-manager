package assemble

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

// localProject is a project root with a Gas City agent, a Claude Code agent
// and two skills in a pack's local folders.
func localProject(t *testing.T) (string, project.Pack) {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		"p/agents/architect/agent.toml":         "description = \"plans: \\\"well\\\"\"\ninject_assigned_skills = true\n[option_defaults]\nmodel = \"opus\"\n",
		"p/agents/architect/prompt.template.md": "You are the architect.\n",
		"p/agents/designer.agent.md":            "---\nname: Designer\ndescription: draws\n---\nDraw.\n",
		"p/agents/plain.md":                     "No frontmatter.\n",
		"p/agents/README.md":                    "not an agent\n",
		"p/agents/notes/readme.txt":             "not an agent\n",
		"p/skills/alpha/SKILL.md":               "---\nname: alpha-skill\ndescription: a\n---\nA.\n",
		"p/skills/alpha/ref/x.txt":              "x\n",
		"p/skills/beta/SKILL.md":                "no frontmatter\n",
		"p/skills/empty/notes.md":               "not a skill\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, project.Pack{Name: "kit", Agents: []string{"p/agents"}, Skills: []string{"p/skills"}}
}

func TestScanLocal(t *testing.T) {
	root, p := localProject(t)
	items, warns, err := ScanLocal(root, p)
	if err != nil || len(warns) != 0 {
		t.Fatalf("%v %v", err, warns)
	}
	var got []string
	for _, it := range items {
		if !IsLocal(it) || it.SHA != "" {
			t.Errorf("%+v is not a local item", it)
		}
		got = append(got, it.ID+" "+it.Name)
	}
	want := []string{
		"agent:local:p/agents/architect architect",
		"agent:local:p/agents/designer.agent.md Designer",
		"agent:local:p/agents/plain.md plain",
		"skill:local:p/skills/alpha alpha-skill",
		"skill:local:p/skills/beta beta",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	os.WriteFile(filepath.Join(root, "p/agents/architect/prompt.template.md"), []byte(`{{ template "x" }}`), 0o644)
	if _, warns, _ := ScanLocal(root, p); len(warns) != 1 || !strings.Contains(warns[0], "template directives") {
		t.Errorf("warns %q", warns)
	}
	for _, bad := range []project.Pack{{Name: "kit", Skills: []string{"missing"}}, {Name: "kit", Agents: []string{"../out"}}} {
		if _, _, err := ScanLocal(root, bad); err == nil {
			t.Errorf("%+v must be refused", bad)
		}
	}
}

func TestWithLocalPutsLocalItemsFirstAndOutOfTheLock(t *testing.T) {
	root, p := localProject(t)
	p.Items = []string{"skill:o/r:s"}
	lock := map[string]project.LockItem{
		"skill:o/r:s":           {ID: "skill:o/r:s", Repo: "o/r"},
		"skill:local:../secret": {ID: "skill:local:../secret", Repo: LocalRepo, Path: "../secret"},
	}
	packs, _, err := WithLocal(root, []project.Pack{p}, lock)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(packs[0].Items); n != 6 || packs[0].Items[5] != "skill:o/r:s" || len(p.Items) != 1 {
		t.Errorf("items %q (the input pack's: %q)", packs[0].Items, p.Items)
	}
	if _, stale := lock["skill:local:../secret"]; stale {
		t.Error("a local item only the lock names must be dropped")
	}
	if kept := WithoutLocal(lock); len(kept) != 1 || kept["skill:o/r:s"].Repo != "o/r" {
		t.Errorf("WithoutLocal: %+v", kept)
	}
}

func TestBuildAndPlaceLocalItems(t *testing.T) {
	root, p := localProject(t)
	lock := map[string]project.LockItem{}
	packs, _, err := WithLocal(root, []project.Pack{p}, lock)
	if err != nil {
		t.Fatal(err)
	}
	items, err := Resolve(packs, lock, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Build(packs, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Repos) != 0 {
		t.Errorf("a local item must not be fetched: %v", plan.Repos)
	}
	out := filepath.Join(t.TempDir(), "kit")
	linked := 0
	link := func(a, b string) error { linked++; return os.Link(a, b) }
	if err := Place(plan.Packs[0], map[string]string{LocalRepo: root}, out, link); err != nil {
		t.Fatal(err)
	}
	if linked != 0 {
		t.Error("local files must be copied, not linked into the working tree")
	}
	agent, _ := os.ReadFile(filepath.Join(out, "agents", "architect.md"))
	if want := "---\nname: \"architect\"\ndescription: \"plans: \\\"well\\\"\"\nmodel: \"opus\"\n---\n\nYou are the architect.\n"; string(agent) != want {
		t.Errorf("architect.md:\n%s", agent)
	}
	for _, rel := range []string{"agents/designer.md", "agents/plain.md", "skills/alpha-skill/SKILL.md", "skills/alpha-skill/ref/x.txt", "skills/beta/SKILL.md"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(rel))); err != nil {
			t.Errorf("missing %s", rel)
		}
	}
}

func TestGascityKeepsALocalGasCityAgentAsIs(t *testing.T) {
	root, p := localProject(t)
	lock := map[string]project.LockItem{}
	packs, _, err := WithLocal(root, []project.Pack{p}, lock)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanGascity(packs[0], "kit", lock)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Repos()) != 0 {
		t.Errorf("a local item must not be fetched: %v", plan.Repos())
	}
	files, _, err := RenderGascity(plan, map[string]string{LocalRepo: root})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range files {
		got[f.Path] = string(f.Data)
	}
	if !strings.Contains(got["agents/architect/agent.toml"], "inject_assigned_skills = true") || got["agents/architect/prompt.template.md"] != "You are the architect.\n" {
		t.Errorf("the Gas City agent's folder must be copied unchanged: %q", got["agents/architect/agent.toml"])
	}
	if got["agents/designer/prompt.md"] != "Draw.\n" || got["skills/alpha-skill/ref/x.txt"] != "x\n" {
		t.Errorf("files: %v", reflect.ValueOf(got).MapKeys())
	}
}

func TestLocalDigestFollowsTheFiles(t *testing.T) {
	root, p := localProject(t)
	digest := func() string {
		d, err := LocalDigest(root, []project.Pack{p})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	before := digest()
	if digest() != before {
		t.Error("the digest must be stable")
	}
	os.WriteFile(filepath.Join(root, "p/skills/alpha/ref/x.txt"), []byte("y\n"), 0o644)
	edited := digest()
	if edited == before {
		t.Error("an edit must change the digest")
	}
	os.MkdirAll(filepath.Join(root, "p/skills/gamma"), 0o755)
	os.WriteFile(filepath.Join(root, "p/skills/gamma/SKILL.md"), []byte("g\n"), 0o644)
	if digest() == edited {
		t.Error("a new skill must change the digest")
	}
}
