// Package assemble turns packs of picked items into plugins: it resolves each
// item (from ipm.lock, else the catalog), plans where every file goes and
// which whole plugins become marketplace dependencies, and places the files
// by hard link (copy across volumes).
package assemble

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/catalog"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/marketplace"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/sources"
)

var ownerRepo = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)

// Pin is the lock item a build pins for catalog record r: its repo, path
// and commit, and for an external plugin its upstream entry, for a Copilot
// plugin its skills, for a local whole plugin its parts.
func Pin(id string, r map[string]any) project.LockItem {
	it := project.LockItem{ID: id, Type: str(r, "type"), Name: str(r, "name"), Repo: str(r, "repo"), Path: str(r, "path"), SHA: str(r, "commit")}
	switch it.Type {
	case catalog.TypePlugin:
		if it.Path != "" {
			it.Parts = pluginParts(r)
		}
		if entry, ok := r["entry"].(map[string]any); ok && strings.Contains(id, "#") {
			b, _ := json.Marshal(entry)
			it.Source = string(b)
		}
	case catalog.TypeCopilotPlugin:
		skills := strs(r["skills"])
		b, _ := json.Marshal(skills)
		it.Source = string(b)
	}
	return it
}

// CopilotSkills is the skill IDs a Copilot plugin's lock item pins.
func CopilotSkills(it project.LockItem) []string {
	if it.Type != catalog.TypeCopilotPlugin {
		return nil
	}
	skills, _ := copilotSkills(it)
	return skills
}

// Resolve finds every item the packs name — in lock first, then the catalog
// — keyed by ID. A copilot plugin's skills are resolved too; its Source
// lists their IDs (JSON). External and inline plugins carry their upstream
// marketplace entry as Source (JSON).
func Resolve(packs []project.Pack, lock map[string]project.LockItem, catalogDir string) (map[string]project.LockItem, error) {
	out := map[string]project.LockItem{}
	var records map[string]map[string]any
	lookup := func(id string) (map[string]any, error) {
		if records == nil {
			records = map[string]map[string]any{}
			for _, typ := range catalog.Types {
				recs, err := catalog.Load(catalogDir, typ)
				if err != nil {
					return nil, err
				}
				for _, r := range recs {
					records[str(r, "id")] = r
				}
			}
		}
		return records[id], nil
	}
	var resolve func(packName, id string) error
	resolve = func(packName, id string) error {
		if _, done := out[id]; done {
			return nil
		}
		if l, ok := lock[id]; ok {
			if err := check(l); err != nil {
				return fmt.Errorf("%s in ipm.lock: %v — fix it, or run `ipm pack build --update` to re-resolve from the catalog", id, err)
			}
			if l.Type == catalog.TypePlugin && l.Path != "" && l.Parts == nil {
				// A lock from before parts were recorded: read them from
				// the catalog, but only when it is at the locked commit —
				// part IDs from a newer commit may not exist at the pin.
				// Without a catalog the plugin stays whole-only.
				if r, err := lookup(id); err == nil && r != nil && str(r, "commit") == l.SHA {
					l.Parts = pluginParts(r)
				}
			}
			out[id] = l
			if l.Type == catalog.TypeCopilotPlugin {
				skills, _ := copilotSkills(l)
				for _, s := range skills {
					if err := resolve(packName, s); err != nil {
						return err
					}
				}
			}
			return nil
		}
		r, err := lookup(id)
		if err != nil {
			return fmt.Errorf("can't resolve %s without the catalog: %v", id, err)
		}
		if r == nil {
			return fmt.Errorf("%s is not in the catalog or ipm.lock — drop it with `ipm pack remove %s %s`, or run `ipm catalog sync` if it's new upstream", id, packName, id)
		}
		it := Pin(id, r)
		if err := check(it); err != nil {
			return fmt.Errorf("%s in the catalog: %v", id, err)
		}
		out[id] = it
		if it.Type == catalog.TypeCopilotPlugin {
			skills, _ := copilotSkills(it)
			for _, s := range skills {
				if err := resolve(packName, s); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, p := range packs {
		for _, id := range p.Items {
			if err := resolve(p.Name, id); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

var commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// check refuses an item that would read outside its repo or can't be
// pinned: ipm.lock is committed, so a teammate's copy is untrusted input.
func check(it project.LockItem) error {
	if it.Repo == "" {
		return fmt.Errorf("no repo")
	}
	if it.Path != "" && it.Path != "." && (strings.Contains(it.Path, `\`) || !filepath.IsLocal(filepath.FromSlash(it.Path))) {
		return fmt.Errorf("path %q is outside its repo", it.Path)
	}
	if IsLocal(it) {
		// Read from the project's own folders: there is no commit to pin.
		return nil
	}
	// An external plugin is pinned by its upstream entry, not a commit here.
	external := it.Type == catalog.TypePlugin && it.Path == "" && strings.Contains(it.ID, "#")
	if (it.SHA != "" || !external) && !commitRE.MatchString(it.SHA) {
		return fmt.Errorf("sha %q is not a full commit", it.SHA)
	}
	for _, p := range it.Parts {
		// A part is an item of the plugin's own repo.
		if _, rest, _ := strings.Cut(p, ":"); !strings.HasPrefix(rest, it.Repo+":") {
			return fmt.Errorf("part %q is not in %s", p, it.Repo)
		}
	}
	switch {
	case it.Type == catalog.TypeCopilotPlugin:
		if _, err := copilotSkills(it); err != nil {
			return err
		}
	case it.Type == catalog.TypePlugin && strings.Contains(it.ID, "#"):
		if _, err := upstreamEntry(it); err != nil {
			return err
		}
	}
	return nil
}

// pluginParts is a plugin record's child item IDs (skills, agents, commands,
// hooks, MCP servers), sorted and deduplicated.
func pluginParts(r map[string]any) []string {
	parts := []string{} // non-nil: "recorded, none" differs from "not recorded"
	for _, k := range []string{"skills", "agents", "commands", "hooks", "mcp"} {
		parts = append(parts, strs(r[k])...)
	}
	sort.Strings(parts)
	return slices.Compact(parts)
}

// copilotSkills is a copilot plugin's skill IDs, from its Source.
func copilotSkills(it project.LockItem) ([]string, error) {
	var skills []string
	if err := json.Unmarshal([]byte(it.Source), &skills); err != nil {
		return nil, fmt.Errorf("source is not a list of skill IDs: %v", err)
	}
	return skills, nil
}

// upstreamEntry is an inline or external plugin's marketplace entry, from
// its Source.
func upstreamEntry(it project.LockItem) (map[string]any, error) {
	var entry map[string]any
	if err := json.Unmarshal([]byte(it.Source), &entry); err != nil || entry == nil {
		return nil, fmt.Errorf("source is not a marketplace entry (JSON object): %s", it.Source)
	}
	return entry, nil
}

// pinned reports whether an upstream entry's source names a commit.
func pinned(entry map[string]any) bool {
	src, ok := entry["source"].(map[string]any)
	if !ok {
		return false
	}
	sha, _ := src["sha"].(string)
	ref, _ := src["ref"].(string)
	return commitRE.MatchString(sha) || commitRE.MatchString(ref)
}

// Placed is one file or folder copied into a plugin: From is repo-relative in
// the repo installed as Alias; To is plugin-relative.
type Placed struct {
	Alias, From, To string
	Dir             bool
	Item            project.LockItem
}

// PackPlan is one pack's plugin: files to place, and whole-plugin
// marketplace entries (marketplace.Entry or a map for upstream entries).
type PackPlan struct {
	Name, Description string
	Files             []Placed
	Deps              []any
}

// DepNames are the dependency entries' names, in order.
func (p PackPlan) DepNames() []string {
	var out []string
	for _, d := range p.Deps {
		switch e := d.(type) {
		case marketplace.Entry:
			out = append(out, e.Name)
		case map[string]any:
			out = append(out, fmt.Sprint(e["name"]))
		}
	}
	return out
}

// Plan is every pack's plugin plus the repos to fetch: alias → pnpm spec
// pinned to a commit.
type Plan struct {
	Repos    map[string]string
	Packs    []PackPlan
	Warnings []string
}

var unsafe = regexp.MustCompile(`[^a-z0-9._-]+`)

// slug is a name as a safe file or entry name.
func slug(s string) string {
	return strings.Trim(unsafe.ReplaceAllString(strings.ToLower(s), "-"), "-.")
}

// entrySlug is s as the part of a marketplace entry name ipm adds after a
// pack's name, without the words claude and anthropic: `claude plugin
// validate` fails a name holding either, as passing for one of Anthropic's
// own ("claude-seo" gives "seo").
func entrySlug(s string) string {
	var words []string
	for _, w := range strings.Split(slug(s), "-") {
		if w != "" && w != "claude" && w != "anthropic" && w != "anthropics" {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return "plugin"
	}
	return strings.Join(words, "-")
}

// PinSpec is the pnpm specifier for an item's repo at its commit.
func PinSpec(it project.LockItem) string {
	if ownerRepo.MatchString(it.Repo) {
		return "github:" + it.Repo + "#" + it.SHA
	}
	return "git+" + it.Repo + "#" + it.SHA
}

// Build plans each pack. File names are the items' names; a clash within a
// type gets -<repo owner>, then -2, -3. Skills are the exception: a runtime
// knows a skill by its name, so a pack keeps the first skill of a name in
// ipm.toml order and skips the rest with a warning.
func Build(packs []project.Pack, items map[string]project.LockItem) (Plan, error) {
	plan := Plan{Repos: map[string]string{}}
	pin := func(it project.LockItem) error {
		spec := PinSpec(it)
		a := sources.Alias(it.Repo)
		if prev, ok := plan.Repos[a]; ok && prev != spec {
			return fmt.Errorf("%s is pinned at two commits in ipm.lock — run `ipm pack build --update`", it.Repo)
		}
		plan.Repos[a] = spec
		return nil
	}
	// Every pack and dependency is one marketplace entry; names must differ.
	entries := map[string]string{}
	for _, p := range packs {
		entries[p.Name] = "pack " + p.Name
	}
	for _, p := range packs {
		pp := PackPlan{Name: p.Name, Description: p.Description}
		used := map[string]bool{}
		placed := map[string]bool{}
		skills := map[string]string{} // skill name → the first item ID with it
		place := func(it project.LockItem) error {
			if placed[it.ID] {
				return nil
			}
			placed[it.ID] = true
			base := FileName(it)
			if base == "" {
				return fmt.Errorf("%s has no name usable as a file name", it.ID)
			}
			if it.Type == catalog.TypeSkill {
				if first, dup := skills[base]; dup {
					plan.Warnings = append(plan.Warnings, p.Name+": "+DuplicateSkill(p.Name, it.ID, base, first))
					return nil
				}
				skills[base] = it.ID
			}
			if !IsLocal(it) {
				if err := pin(it); err != nil {
					return err
				}
			}
			dir, ext := map[string]string{catalog.TypeSkill: "skills", catalog.TypeAgent: "agents", catalog.TypeCommand: "commands"}[it.Type], ".md"
			if it.Type == catalog.TypeSkill {
				ext = ""
			}
			name := uniqueName(used, dir, base, it.Repo, slug)
			pp.Files = append(pp.Files, Placed{Alias: sources.Alias(it.Repo), From: it.Path, To: dir + "/" + name + ext, Dir: it.Type == catalog.TypeSkill, Item: it})
			return nil
		}
		for _, id := range p.Items {
			it, ok := items[id]
			if !ok {
				return Plan{}, fmt.Errorf("%s is not resolved", id)
			}
			switch it.Type {
			case catalog.TypeSkill, catalog.TypeAgent, catalog.TypeCommand:
				if err := place(it); err != nil {
					return Plan{}, err
				}
			case catalog.TypeCopilotPlugin:
				skills, err := copilotSkills(it)
				if err != nil {
					return Plan{}, fmt.Errorf("%s: %v", id, err)
				}
				for _, s := range skills {
					sk, ok := items[s]
					if !ok || sk.Type != catalog.TypeSkill {
						return Plan{}, fmt.Errorf("%s lists %s, which is not a resolved skill", id, s)
					}
					if err := place(sk); err != nil {
						return Plan{}, err
					}
				}
			case catalog.TypePlugin:
				dep, err := wholePlugin(p.Name, it)
				if err != nil {
					return Plan{}, fmt.Errorf("%s: %v", id, err)
				}
				if it.Path != "" {
					if err := pin(it); err != nil {
						return Plan{}, err
					}
				}
				pp.Deps = append(pp.Deps, dep)
				name := pp.DepNames()[len(pp.DepNames())-1]
				if prev, clash := entries[name]; clash {
					return Plan{}, fmt.Errorf("%s would be published as %q, already used by %s — rename a pack", id, name, prev)
				}
				entries[name] = id
				if m, ok := dep.(map[string]any); ok && it.Path == "" && !pinned(m) {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s is not pinned upstream: its entry installs whatever its source points at when installed", id))
				}
			default:
				return Plan{}, fmt.Errorf("%s is a %s; only skills, agents, commands and whole plugins can be picked — hooks and MCP servers come with their plugin", id, it.Type)
			}
		}
		plan.Packs = append(plan.Packs, pp)
	}
	return plan, nil
}

// FileName is the name an item is placed under before clashes: its name, or
// its file's, lowercased into a file name; empty when neither gives one.
func FileName(it project.LockItem) string {
	if base := slug(it.Name); base != "" {
		return base
	}
	return slug(strings.TrimSuffix(path.Base(it.Path), ".md"))
}

// DuplicateSkill says why pack skips skill id: an earlier item, first, is a
// skill named name.
func DuplicateSkill(pack, id, name, first string) string {
	return fmt.Sprintf("skipped %s: the pack already has a skill named %q (%s), and the first one listed wins — remove one with ipm pack remove %s <id>", id, name, first, pack)
}

// wholePlugin is a whole-plugin pick as a marketplace entry named
// <pack>-<slug>: a local plugin pinned by git-subdir; an inline or external
// one as its upstream entry, with an inline one's relative source pinned.
func wholePlugin(packName string, it project.LockItem) (any, error) {
	name := packName + "-" + entrySlug(it.Name)
	tags := []string{marketplace.OwnerTag, packName}
	if it.Source == "" {
		p := it.Path
		if p == "." {
			p = ""
		}
		return marketplace.Entry{Name: name, Source: marketplace.SourceFor(it.Repo, p, "", it.SHA), Tags: tags}, nil
	}
	entry, err := upstreamEntry(it)
	if err != nil {
		return nil, err
	}
	entry["name"], entry["tags"] = name, tags
	if it.Path != "" {
		entry["source"] = marketplace.SourceFor(it.Repo, it.Path, "", it.SHA)
	}
	return entry, nil
}

// Place clears pluginDir and puts each planned file there from its repo's
// folder in repos (alias → folder holding the repo at its pinned commit),
// linking with link (os.Link in production) and copying when linking fails.
// A local item is always copied, and a local Gas City agent folder is written
// as the Claude Code agent file it stands for.
func Place(p PackPlan, repos map[string]string, pluginDir string, link func(oldname, newname string) error) error {
	if err := os.RemoveAll(pluginDir); err != nil {
		return err
	}
	for _, f := range p.Files {
		src, err := source(repos, f)
		if err != nil {
			return err
		}
		dst := filepath.Join(pluginDir, filepath.FromSlash(f.To))
		link := link
		if IsLocal(f.Item) {
			link = noLink
		}
		if info, err := os.Stat(src); err == nil && info.IsDir() && !f.Dir {
			data, err := claudeAgent(src, strings.TrimSuffix(path.Base(f.To), ".md"))
			if err != nil {
				return fmt.Errorf("%s: %v", f.Item.ID, err)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return err
			}
			continue
		}
		if !f.Dir {
			if err := put(src, dst, link); err != nil {
				return err
			}
			continue
		}
		err = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			return put(p, filepath.Join(dst, rel), link)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// source is the file or folder f names inside its installed repo, with
// symlinks resolved; it refuses a path that leads outside the repo.
func source(repos map[string]string, f Placed) (string, error) {
	dir, ok := repos[f.Alias]
	if !ok {
		return "", fmt.Errorf("%s at %s is not fetched", f.Item.Repo, f.Item.SHA)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("%s is not installed in %s: %v", f.Item.Repo, dir, err)
	}
	from := filepath.FromSlash(f.From)
	if !filepath.IsLocal(from) {
		return "", fmt.Errorf("%s: %s is outside its repo", f.Item.ID, f.From)
	}
	// Resolve symlinks so neither the item nor a link inside it can
	// reach outside the repo.
	src, err := filepath.EvalSymlinks(filepath.Join(root, from))
	if err != nil {
		return "", fmt.Errorf("%s: %v", f.Item.ID, err)
	}
	if rel, err := filepath.Rel(root, src); err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%s: %s leads outside its repo", f.Item.ID, f.From)
	}
	return src, nil
}

func put(src, dst string, link func(string, string) error) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if link(src, dst) == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if err := out.Chmod(info.Mode().Perm()); err != nil {
		out.Close()
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Items is every placed file's item with its plugin-relative file, sorted by
// ID — the provenance written to plugin.json.
func (p PackPlan) Items() []map[string]string {
	var out []map[string]string
	for _, f := range p.Files {
		out = append(out, map[string]string{"id": f.Item.ID, "type": f.Item.Type, "name": f.Item.Name, "repo": f.Item.Repo, "path": f.Item.Path, "sha": f.Item.SHA, "file": f.To})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["id"] < out[j]["id"] })
	return out
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func strs(v any) []string {
	var out []string
	if l, ok := v.([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
