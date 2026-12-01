package assemble

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/catalog"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

// LocalRepo is the repo of an item read from a pack's own agents and skills
// folders, and its key in the folder lookup Place takes: the scope's root. A
// real repo is owner/name or a URL, so the two can't meet.
const LocalRepo = "local"

// IsLocal reports whether an item comes from a pack's local folders.
func IsLocal(it project.LockItem) bool { return it.Repo == LocalRepo }

// gasPrompts are the files a Gas City agent folder keeps its prompt in.
var gasPrompts = []string{"prompt.template.md", "prompt.md"}

// ScanLocal lists the agents and skills in p's local folders under root,
// agents first, each list in folder then name order. A skill is a folder
// holding SKILL.md. An agent is an .md file (README.md aside) or a folder
// holding agent.toml, the Gas City form. Only a folder's own entries count:
// nothing deeper is read. warns names agents whose prompt Claude Code would
// show template directives of.
func ScanLocal(root string, p project.Pack) (items []project.LockItem, warns []string, err error) {
	entries := func(kind, folder string) ([]os.DirEntry, error) {
		if folder == "" || strings.Contains(folder, `\`) || !filepath.IsLocal(filepath.FromSlash(folder)) {
			return nil, fmt.Errorf("pack %s: %s folder %q must be a relative path inside %s", p.Name, kind, folder, root)
		}
		list, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(folder)))
		if err != nil {
			return nil, fmt.Errorf("pack %s: %s folder %s can't be read: %v — fix the path, or drop it with `ipm pack remove %s --%s %s`", p.Name, kind, folder, errors.Unwrap(err), p.Name, kind, folder)
		}
		return list, nil
	}
	// isDir and isFile follow a symlink; source() later refuses one that
	// leads outside root.
	stat := func(rel string) (fs.FileInfo, bool) {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		return info, err == nil
	}
	isFile := func(rel string) bool {
		info, ok := stat(rel)
		return ok && info.Mode().IsRegular()
	}
	name := func(file, fallback string) string {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
		if err != nil {
			return fallback
		}
		if fm, found, err := catalog.Frontmatter(data); err == nil && found {
			if n, _ := fm["name"].(string); strings.TrimSpace(n) != "" {
				return n
			}
		}
		return fallback
	}
	add := func(typ, rel, nm string) {
		items = append(items, project.LockItem{ID: typ + ":" + LocalRepo + ":" + rel, Type: typ, Name: nm, Repo: LocalRepo, Path: rel})
	}
	for _, folder := range p.Agents {
		list, err := entries("agents", folder)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range list {
			rel := path.Join(folder, e.Name())
			info, ok := stat(rel)
			switch {
			case !ok:
			case info.IsDir() && isFile(rel+"/agent.toml"):
				add(catalog.TypeAgent, rel, e.Name())
				for _, f := range gasPrompts {
					if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel), f)); err == nil {
						if bytes.Contains(data, []byte("{{")) {
							warns = append(warns, fmt.Sprintf("%s: agent %s is a Gas City agent whose prompt holds template directives ({{ … }}); Claude Code reads them as plain text", p.Name, rel))
						}
						break
					}
				}
			case info.Mode().IsRegular() && strings.HasSuffix(e.Name(), ".md") && !strings.EqualFold(e.Name(), "README.md"):
				add(catalog.TypeAgent, rel, name(rel, strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".md"), ".agent")))
			}
		}
	}
	for _, folder := range p.Skills {
		list, err := entries("skills", folder)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range list {
			rel := path.Join(folder, e.Name())
			if info, ok := stat(rel); ok && info.IsDir() && isFile(rel+"/SKILL.md") {
				add(catalog.TypeSkill, rel, name(rel+"/SKILL.md", e.Name()))
			}
		}
	}
	return items, warns, nil
}

// WithLocal returns packs with each one's local agents and skills ahead of
// its picked items, so a local skill wins a name clash, and puts those items
// in lock, where a planner looks an item up. Local items are never saved to
// ipm.lock: any already in lock are dropped first, so an ID written into
// ipm.toml by hand resolves to nothing.
func WithLocal(root string, packs []project.Pack, lock map[string]project.LockItem) ([]project.Pack, []string, error) {
	for id, it := range lock {
		if IsLocal(it) {
			delete(lock, id)
		}
	}
	out := make([]project.Pack, len(packs))
	var warns []string
	for i, p := range packs {
		items, w, err := ScanLocal(root, p)
		if err != nil {
			return nil, nil, err
		}
		warns = append(warns, w...)
		var ids []string
		for _, it := range items {
			if _, dup := lock[it.ID]; !dup {
				lock[it.ID] = it
			}
			ids = append(ids, it.ID)
		}
		p.Items = append(ids, p.Items...)
		out[i] = p
	}
	return out, warns, nil
}

// WithoutLocal is items less the local ones: what ipm.lock holds.
func WithoutLocal(items map[string]project.LockItem) map[string]project.LockItem {
	out := map[string]project.LockItem{}
	for id, it := range items {
		if !IsLocal(it) {
			out[id] = it
		}
	}
	return out
}

// LocalDigest is a hex SHA-256 over every file of the packs' local agents
// and skills (path, mode and content), so a build made before one changed
// is stale. Packs without local folders give the digest of nothing.
func LocalDigest(root string, packs []project.Pack) (string, error) {
	h := sha256.New()
	sorted := append([]project.Pack(nil), packs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, p := range sorted {
		items, _, err := ScanLocal(root, p)
		if err != nil {
			return "", err
		}
		for _, it := range items {
			fmt.Fprintf(h, "item %q %q %q\n", p.Name, it.ID, it.Name)
			src := filepath.Join(root, filepath.FromSlash(it.Path))
			err := filepath.WalkDir(src, func(f string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || !d.Type().IsRegular() {
					return err
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				data, err := os.ReadFile(f)
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(src, f)
				sum := sha256.Sum256(data)
				fmt.Fprintf(h, "file %q %o %x\n", filepath.ToSlash(rel), info.Mode().Perm(), sum)
				return nil
			})
			if err != nil {
				return "", err
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// claudeAgent is a Gas City agent folder as a Claude Code agent file: name
// and agent.toml's description (and model) as frontmatter, the prompt as the
// body.
func claudeAgent(dir, name string) ([]byte, error) {
	var cfg struct {
		Description    string            `toml:"description"`
		OptionDefaults map[string]string `toml:"option_defaults"`
	}
	if _, err := toml.DecodeFile(filepath.Join(dir, "agent.toml"), &cfg); err != nil {
		return nil, err
	}
	var prompt []byte
	found := false
	for _, f := range gasPrompts {
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err == nil {
			prompt, found = data, true
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if !found {
		return nil, fmt.Errorf("no %s in the agent's folder", strings.Join(gasPrompts, " or "))
	}
	// A JSON string is a YAML double-quoted scalar.
	quote := func(s string) string {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(s)
		return strings.TrimSpace(b.String())
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "---\nname: %s\ndescription: %s\n", quote(name), quote(cfg.Description))
	if m := cfg.OptionDefaults["model"]; m != "" {
		fmt.Fprintf(&b, "model: %s\n", quote(m))
	}
	b.WriteString("---\n\n")
	b.Write(prompt)
	return b.Bytes(), nil
}

// noLink makes put copy: a local item's built file must not share an inode
// with the working tree, where an edit would change the build behind
// build.stamp's back.
func noLink(string, string) error { return errors.New("copy") }
