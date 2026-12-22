package assemble

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/catalog"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/marketplace"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

// PackSource is the source of a pack's entry when none of its files are
// local: the folder holding the marketplace file, where Claude Code finds no
// skill, agent, command, hook or server, so the entry loads only its
// dependencies.
const PackSource = "./.claude-plugin"

// ClaudeEntries is pack pp as marketplace entries that point at its files
// where they already are, copying nothing; repos maps each alias in the plan
// to the folder holding it at its pinned commit (LocalRepo: the scope's
// root, whose paths the entries use as they are).
//
// The pack's entry, named after it, lists its local skills and agents in
// place, or loads nothing (PackSource) when it has none, and depends on the
// others: one entry per repo it picks skills, agents or commands from,
// `<pack>-<repo name>`, pinned to the locked commit, then its whole
// plugins. Every entry is strict: false, listing its items.
//
// Claude Code also loads whatever an entry's source holds in its default
// places (skills/*, agents/*.md, commands/**.md, hooks, .mcp.json, .lsp.json),
// whatever the entry lists. So a source is the folder its items share only
// when everything there is picked and it holds no hooks, servers or
// plugin.json; otherwise each folder holding items is an entry of its own,
// and items in a folder that still loads more are left out with a warning.
// An item in a default place (skills/<name>, agents/<name>.md, commands/…)
// counts from the folder above it when that folder loads only picks, so the
// source keeps the plugin layout that harnesses which ignore an entry's
// lists (omp) discover by.
// A local Gas City agent (a folder) has no Claude agent file to point at, and
// is left out too.
func ClaudeEntries(pp PackPlan, repos map[string]string) (entries []any, warns []string, err error) {
	type group struct {
		alias string
		item  project.LockItem // the first: repo and commit
		root  string           // the repo's folder, symlinks resolved
		rels  []string
		types map[string]string // rel → item type
	}
	var groups []*group
	byAlias := map[string]*group{}
	for _, f := range pp.Files {
		src, err := source(repos, f)
		if err != nil {
			return nil, nil, err
		}
		root, _ := filepath.EvalSymlinks(repos[f.Alias])
		rel, _ := filepath.Rel(root, src)
		rel = filepath.ToSlash(rel)
		if info, err := os.Stat(src); err == nil && info.IsDir() && f.Item.Type == catalog.TypeAgent {
			warns = append(warns, fmt.Sprintf("left out %s from the Claude marketplace: a Gas City agent has no Claude agent file to point at", f.Item.ID))
			continue
		}
		g := byAlias[f.Alias]
		if g == nil {
			g = &group{alias: f.Alias, item: f.Item, root: root, types: map[string]string{}}
			byAlias[f.Alias] = g
			groups = append(groups, g)
		}
		if _, dup := g.types[rel]; dup {
			continue
		}
		g.rels = append(g.rels, rel)
		g.types[rel] = f.Item.Type
	}

	names := map[string]bool{pp.Name: true}
	unique := func(base string) string {
		name := base
		for i := 2; names[name]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		names[name] = true
		return name
	}
	tags := []string{marketplace.OwnerTag, pp.Name}
	var pack *marketplace.Entry
	var deps []any
	for _, g := range groups {
		local := g.alias == LocalRepo
		for i, part := range splitByDefaults(g.root, g.rels, g.types, &warns, g.item.Repo) {
			e := marketplace.Entry{Strict: new(bool), Tags: tags}
			if local {
				e.Source = "./" + part.dir
				if part.dir == "." {
					e.Source = "./"
				}
			} else {
				dir := part.dir
				if dir == "." {
					dir = ""
				}
				e.Source = marketplace.SourceFor(g.item.Repo, dir, "", g.item.SHA)
			}
			listed := map[string]bool{} // agent and command names, which must differ
			for _, rel := range part.rels {
				p := "./" + rel
				if part.dir != "." {
					p = "./" + strings.TrimPrefix(rel, part.dir+"/")
				}
				switch g.types[rel] {
				case catalog.TypeSkill:
					e.Skills = append(e.Skills, p)
				case catalog.TypeAgent, catalog.TypeCommand:
					key := g.types[rel] + "/" + path.Base(rel)
					if listed[key] {
						warns = append(warns, fmt.Sprintf("left out %s from the Claude marketplace: %s already has a %s named %s", rel, g.item.Repo, g.types[rel], path.Base(rel)))
						continue
					}
					listed[key] = true
					list := &e.Agents
					if g.types[rel] == catalog.TypeCommand {
						list = &e.Commands
					}
					if *list == nil {
						*list = &[]string{}
					}
					**list = append(**list, p)
				}
			}
			n := len(e.Skills)
			if e.Agents != nil {
				n += len(*e.Agents)
			}
			if e.Commands != nil {
				n += len(*e.Commands)
			}
			if local && pack == nil {
				e.Name, e.Description = pp.Name, pp.Description
				pack = &e
				continue
			}
			base := pp.Name + "-" + entrySlug(repoName(g.item.Repo))
			if local {
				base = pp.Name + "-" + entrySlug(path.Base(part.dir))
			} else if i > 0 {
				base += "-" + entrySlug(path.Base(part.dir))
			}
			e.Name = unique(base)
			from := g.item.Repo
			if local {
				from = part.dir
			}
			e.Description = fmt.Sprintf("%d item(s) from %s, for pack %s", n, from, pp.Name)
			deps = append(deps, e)
		}
	}
	if pack == nil {
		pack = &marketplace.Entry{Name: pp.Name, Description: pp.Description, Source: PackSource, Strict: new(bool), Tags: tags}
	}
	deps = append(deps, pp.Deps...)
	for _, d := range deps {
		switch e := d.(type) {
		case marketplace.Entry:
			pack.Dependencies = append(pack.Dependencies, e.Name)
		case map[string]any:
			pack.Dependencies = append(pack.Dependencies, fmt.Sprint(e["name"]))
		}
	}
	return append([]any{*pack}, deps...), warns, nil
}

// repoName is the last part of a repo: "o/skills" or a URL ending in
// "skills.git" gives "skills".
func repoName(repo string) string {
	return path.Base(strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git"))
}

// part is the items of one entry and the folder (repo-relative, "." for the
// root) its source is.
type part struct {
	dir  string
	rels []string
}

// splitByDefaults is the entries rels (repo-relative items in root, of types)
// need: one at the folder their homes share when Claude Code would load
// nothing else there, else one per home; the items of a home that would
// still load more are left out, with a warning naming repo. An item's home is
// its plugin root (layoutRoot) when that loads only picks, else its parent.
func splitByDefaults(root string, rels []string, types map[string]string, warns *[]string, repo string) []part {
	picked := map[string]bool{}
	for _, r := range rels {
		picked[r] = true
	}
	only := map[string]bool{} // folder → loadsOnly, each checked once
	loads := func(dir string) bool {
		v, seen := only[dir]
		if !seen {
			v = loadsOnly(root, dir, picked)
			only[dir] = v
		}
		return v
	}
	home := map[string]string{}
	var homes []string
	for _, r := range rels {
		h := path.Dir(r)
		if l, ok := layoutRoot(r, types[r]); ok && loads(l) {
			h = l
		}
		home[r] = h
		if !slices.Contains(homes, h) {
			homes = append(homes, h)
		}
	}
	shared := homes[0]
	for _, h := range homes[1:] {
		shared = commonDir(shared, h)
	}
	if loads(shared) {
		return []part{{shared, rels}}
	}
	var out []part
	for _, p := range homes {
		var mine []string
		for _, r := range rels {
			if home[r] == p {
				mine = append(mine, r)
			}
		}
		if !loads(p) {
			*warns = append(*warns, fmt.Sprintf("left out %s of %s from the Claude marketplace: Claude Code would also load the skills, agents, commands, hooks or servers there that the pack doesn't pick", strings.Join(mine, ", "), repo))
			continue
		}
		out = append(out, part{p, mine})
	}
	return out
}

// layoutRoot is the plugin root that holds rel (repo-relative, of type typ)
// in its default place: the folder above skills/ for a skill at
// skills/<name>, above agents/ for an agent at agents/<name>.md, above the
// nearest commands/ for a command under it. ok is false for an item
// elsewhere.
func layoutRoot(rel, typ string) (dir string, ok bool) {
	parent := path.Dir(rel)
	switch typ {
	case catalog.TypeSkill:
		if path.Base(parent) == "skills" {
			return path.Dir(parent), true
		}
	case catalog.TypeAgent:
		if path.Base(parent) == "agents" && strings.HasSuffix(rel, ".md") {
			return path.Dir(parent), true
		}
	case catalog.TypeCommand:
		for d := parent; d != "." && d != "/"; d = path.Dir(d) {
			if path.Base(d) == "commands" {
				return path.Dir(d), true
			}
		}
	}
	return "", false
}

// commonDir is the deepest folder holding both a and b ("." for the root).
func commonDir(a, b string) string {
	as, bs := strings.Split(a, "/"), strings.Split(b, "/")
	var out []string
	for i := 0; i < len(as) && i < len(bs) && as[i] == bs[i]; i++ {
		out = append(out, as[i])
	}
	if len(out) == 0 {
		return "."
	}
	return strings.Join(out, "/")
}

// loadsOnly reports whether Claude Code, given dir (repo-relative) in root as
// a plugin's source, would load nothing by default but items in picked: no
// hooks, servers or plugin.json, and every skill in skills/, agent .md in
// agents/ and command .md under commands/ picked.
func loadsOnly(root, dir string, picked map[string]bool) bool {
	base := filepath.Join(root, filepath.FromSlash(dir))
	for _, f := range []string{"hooks/hooks.json", ".mcp.json", ".lsp.json", ".claude-plugin/plugin.json"} {
		if _, err := os.Lstat(filepath.Join(base, filepath.FromSlash(f))); err == nil {
			return false
		}
	}
	rel := func(parts ...string) string { return path.Clean(path.Join(append([]string{dir}, parts...)...)) }
	if ents, err := os.ReadDir(filepath.Join(base, "skills")); err == nil {
		for _, e := range ents {
			if _, err := os.Stat(filepath.Join(base, "skills", e.Name(), "SKILL.md")); err == nil && !picked[rel("skills", e.Name())] {
				return false
			}
		}
	}
	if ents, err := os.ReadDir(filepath.Join(base, "agents")); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && !picked[rel("agents", e.Name())] {
				return false
			}
		}
	}
	clean := true
	_ = filepath.WalkDir(filepath.Join(base, "commands"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		r, _ := filepath.Rel(root, p)
		if !picked[filepath.ToSlash(r)] {
			clean = false
			return filepath.SkipAll
		}
		return nil
	})
	return clean
}
