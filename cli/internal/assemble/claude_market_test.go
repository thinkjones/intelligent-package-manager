package assemble

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/marketplace"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

// marketPack is a pack plan of items at paths in repo o/r (alias o--r) or,
// with the local: prefix, in the scope's root.
func marketPack(paths ...string) PackPlan {
	pp := PackPlan{Name: "kit", Description: "Kit"}
	for _, p := range paths {
		typ := "skill"
		switch {
		case strings.HasSuffix(p, ".md") && strings.Contains(p, "commands/"):
			typ = "command"
		case strings.Contains(p, "agents/"):
			typ = "agent"
		}
		it := project.LockItem{ID: typ + ":o/r:" + p, Type: typ, Repo: "o/r", Path: p, SHA: shaA}
		if rest, ok := strings.CutPrefix(p, "local:"); ok {
			it = project.LockItem{ID: typ + ":local:" + rest, Type: typ, Repo: LocalRepo, Path: rest}
		}
		pp.Files = append(pp.Files, Placed{Alias: map[bool]string{true: LocalRepo, false: "o--r"}[it.Repo == LocalRepo], From: it.Path, Item: it})
	}
	return pp
}

func entriesOf(t *testing.T, got []any) []marketplace.Entry {
	t.Helper()
	var out []marketplace.Entry
	for _, e := range got {
		out = append(out, e.(marketplace.Entry))
	}
	return out
}

func TestClaudeEntriesSharedFolder(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{
		"p/skills/a/SKILL.md": "a", "p/skills/b/SKILL.md": "b", "p/agents/x.md": "x", "p/commands/sub/c.md": "c",
	})
	got, warns, err := ClaudeEntries(marketPack("p/skills/a", "p/skills/b", "p/agents/x.md", "p/commands/sub/c.md"), map[string]string{"o--r": repo})
	if err != nil || len(warns) != 0 {
		t.Fatal(err, warns)
	}
	es := entriesOf(t, got)
	if len(es) != 2 || es[0].Name != "kit" || es[0].Source != PackSource || !reflect.DeepEqual(es[0].Dependencies, []string{"kit-r"}) {
		t.Fatalf("pack entry %+v", es)
	}
	dep := es[1]
	if dep.Source != (marketplace.Source{Source: "git-subdir", URL: "o/r", Path: "p", SHA: shaA}) || *dep.Strict ||
		!reflect.DeepEqual(dep.Skills, []string{"./skills/a", "./skills/b"}) || !reflect.DeepEqual(*dep.Agents, []string{"./agents/x.md"}) || !reflect.DeepEqual(*dep.Commands, []string{"./commands/sub/c.md"}) {
		t.Errorf("dep %+v", dep)
	}
}

func TestClaudeEntriesSplitsAFolderThatLoadsMore(t *testing.T) {
	repo := t.TempDir()
	// p/skills/b isn't picked, so p would load it: each parent is its own
	// entry instead.
	writeTree(t, repo, map[string]string{"p/skills/a/SKILL.md": "a", "p/skills/b/SKILL.md": "b", "p/agents/x.md": "x"})
	got, warns, err := ClaudeEntries(marketPack("p/skills/a", "p/agents/x.md"), map[string]string{"o--r": repo})
	if err != nil || len(warns) != 0 {
		t.Fatal(err, warns)
	}
	es := entriesOf(t, got)
	var names, srcs []string
	for _, e := range es[1:] {
		names = append(names, e.Name)
		srcs = append(srcs, e.Source.(marketplace.Source).Path)
	}
	if !reflect.DeepEqual(names, []string{"kit-r", "kit-r-agents"}) || !reflect.DeepEqual(srcs, []string{"p/skills", "p/agents"}) {
		t.Errorf("names %v sources %v", names, srcs)
	}
	if !reflect.DeepEqual(es[1].Skills, []string{"./a"}) || !reflect.DeepEqual(*es[2].Agents, []string{"./x.md"}) || !reflect.DeepEqual(es[0].Dependencies, names) {
		t.Errorf("entries %+v", es)
	}

	// A folder that still loads more leaves its items out.
	writeTree(t, repo, map[string]string{"p/skills/.mcp.json": "{}"})
	got, warns, _ = ClaudeEntries(marketPack("p/skills/a", "p/agents/x.md"), map[string]string{"o--r": repo})
	if len(warns) != 1 || !strings.Contains(warns[0], "left out p/skills/a of o/r from the Claude marketplace") || len(got) != 2 {
		t.Errorf("warns %v, entries %+v", warns, got)
	}
}

func TestClaudeEntriesKeepsThePluginLayout(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"packs/kit/skills/a/SKILL.md": "a", "packs/kit/skills/b/SKILL.md": "b", "packs/kit/pack.toml": "",
		"packs/gc/agents/x.md":        "x",
		"packs/cmd/skills/c/SKILL.md": "c", "packs/cmd/commands/gh/prompt.md": "p",
	})
	// Skills alone: the pack folder, not its skills/, is the source.
	got, _, err := ClaudeEntries(marketPack("local:packs/kit/skills/a", "local:packs/kit/skills/b"), map[string]string{LocalRepo: root})
	if err != nil {
		t.Fatal(err)
	}
	if es := entriesOf(t, got); es[0].Source != "./packs/kit" || !reflect.DeepEqual(es[0].Skills, []string{"./skills/a", "./skills/b"}) {
		t.Errorf("skills %+v", es[0])
	}
	// Agents alone: the folder above agents/.
	got, _, _ = ClaudeEntries(marketPack("local:packs/gc/agents/x.md"), map[string]string{LocalRepo: root})
	if es := entriesOf(t, got); es[0].Source != "./packs/gc" || !reflect.DeepEqual(*es[0].Agents, []string{"./agents/x.md"}) {
		t.Errorf("agents %+v", es[0])
	}
	// The pack folder would load an unpicked command: skills/ stays the source.
	got, warns, _ := ClaudeEntries(marketPack("local:packs/cmd/skills/c"), map[string]string{LocalRepo: root})
	if es := entriesOf(t, got); len(warns) != 0 || es[0].Source != "./packs/cmd/skills" || !reflect.DeepEqual(es[0].Skills, []string{"./c"}) {
		t.Errorf("command blocks the layout %+v %v", es[0], warns)
	}
}

func TestEntrySlug(t *testing.T) {
	for in, want := range map[string]string{"claude-skills": "skills", "Claude SEO": "seo", "anthropic": "plugin", "ui-design": "ui-design", "claudette": "claudette"} {
		if got := entrySlug(in); got != want {
			t.Errorf("entrySlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClaudeEntriesRootLoadsOnlyPicks(t *testing.T) {
	repo := t.TempDir()
	// Nothing in the root's own skills/, agents/ or commands/: the repo is
	// the source, and p/skills/b, deeper, isn't loaded.
	writeTree(t, repo, map[string]string{"p/skills/a/SKILL.md": "a", "p/skills/b/SKILL.md": "b", "q/agents/y.md": "y"})
	got, _, err := ClaudeEntries(marketPack("p/skills/a", "q/agents/y.md"), map[string]string{"o--r": repo})
	if err != nil {
		t.Fatal(err)
	}
	if dep := entriesOf(t, got)[1]; dep.Source != (marketplace.Source{Source: "github", Repo: "o/r", SHA: shaA}) || !reflect.DeepEqual(dep.Skills, []string{"./p/skills/a"}) {
		t.Errorf("dep %+v", dep)
	}
}

func TestClaudeEntriesLocal(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"packs/kit/skills/a/SKILL.md": "a", "packs/kit/agents/x.md": "x",
		"packs/kit/agents/gc/agent.toml": "", "packs/kit/agents/gc/prompt.template.md": "p",
	})
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{"skills/s/SKILL.md": "s"})
	pp := marketPack("local:packs/kit/skills/a", "local:packs/kit/agents/x.md", "local:packs/kit/agents/gc", "skills/s")
	got, warns, err := ClaudeEntries(pp, map[string]string{LocalRepo: root, "o--r": repo})
	if err != nil {
		t.Fatal(err)
	}
	es := entriesOf(t, got)
	if len(es) != 2 || es[0].Name != "kit" || es[0].Source != "./packs/kit" || es[0].Description != "Kit" ||
		!reflect.DeepEqual(es[0].Skills, []string{"./skills/a"}) || !reflect.DeepEqual(*es[0].Agents, []string{"./agents/x.md"}) || !reflect.DeepEqual(es[0].Dependencies, []string{"kit-r"}) {
		t.Fatalf("entries %+v", es)
	}
	// skills/s is the repo's only skill: the source is the repo, keeping
	// skills/ for harnesses that ignore the entry's lists.
	if es[1].Source != (marketplace.Source{Source: "github", Repo: "o/r", SHA: shaA}) || !reflect.DeepEqual(es[1].Skills, []string{"./skills/s"}) {
		t.Errorf("dep %+v", es[1])
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "left out agent:local:packs/kit/agents/gc from the Claude marketplace: a Gas City agent") {
		t.Errorf("warns %v", warns)
	}
}

func TestClaudeEntriesFollowsSymlinksInsideTheRepo(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{"packs/a/skills/s/SKILL.md": "s"})
	if err := os.MkdirAll(filepath.Join(repo, "plug"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "packs", "a", "skills"), filepath.Join(repo, "plug", "skills")); err != nil {
		t.Fatal(err)
	}
	got, _, err := ClaudeEntries(marketPack("plug/skills/s"), map[string]string{"o--r": repo})
	if err != nil {
		t.Fatal(err)
	}
	if dep := entriesOf(t, got)[1]; dep.Source.(marketplace.Source).Path != "packs/a" || !reflect.DeepEqual(dep.Skills, []string{"./skills/s"}) {
		t.Errorf("dep %+v", dep)
	}
}

func TestClaudeEntriesRepoRoot(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{"x.md": "x", "commands/c.md": "c"})
	pp := marketPack("commands/c.md")
	pp.Files = append(pp.Files, Placed{Alias: "o--r", From: "x.md", Item: project.LockItem{ID: "agent:o/r:x.md", Type: "agent", Repo: "o/r", Path: "x.md", SHA: shaA}})
	got, _, err := ClaudeEntries(pp, map[string]string{"o--r": repo})
	if err != nil {
		t.Fatal(err)
	}
	if dep := entriesOf(t, got)[1]; dep.Source != (marketplace.Source{Source: "github", Repo: "o/r", SHA: shaA}) || !reflect.DeepEqual(*dep.Commands, []string{"./commands/c.md"}) || !reflect.DeepEqual(*dep.Agents, []string{"./x.md"}) {
		t.Errorf("dep %+v", dep)
	}
}
