package cli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/assemble"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/catalog"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/catgraph"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/pack"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/search"

	"github.com/spf13/cobra"
)

func newPackCmd(sys System) *cobra.Command {
	var global bool
	var description, sourceFolder string
	var agents, skills []string
	cmd := verbs(&cobra.Command{
		Use:   "pack",
		Short: "create, edit and build packs (new, add, remove, list, show, build, install)",
	}, "new, add, remove, list, show, build or install")
	cmd.PersistentFlags().BoolVarP(&global, "global", "g", false, "use your user scope ($IPM_HOME/global) instead of the project")
	// inScope runs f in the project's scope, or the user's with -g.
	inScope := func(f func(project.Scope, []string) error) func(*cobra.Command, []string) error {
		return func(_ *cobra.Command, args []string) error {
			scope, err := currentScope(sys, global)
			if err != nil {
				return err
			}
			return f(scope, args)
		}
	}
	// folders adds the flags naming a pack's local folders.
	folders := func(c *cobra.Command, verb string) {
		c.Flags().StringArrayVar(&agents, "agents", nil, verb+" a local folder of agents (repeatable)")
		c.Flags().StringArrayVar(&skills, "skills", nil, verb+" a local folder of skills (repeatable)")
	}
	newCmd := &cobra.Command{
		Use:   "new <name>",
		Short: "create a pack (creates ipm.toml here if no folder above has one)",
		Args:  exactArgs(1, "one pack name"),
		RunE: inScope(func(s project.Scope, args []string) error {
			return packNew(sys, s, args[0], description, sourceFolder, agents, skills)
		}),
	}
	newCmd.Flags().StringVar(&description, "description", "", "pack description")
	newCmd.Flags().StringVar(&sourceFolder, "source-folder", "", "a local folder whose agents/ and skills/ folders the pack takes")
	folders(newCmd, "take")
	edit := func(verb, short string) *cobra.Command {
		c := &cobra.Command{
			Use:   verb + " <pack> [<id>...] [--agents <folder>] [--skills <folder>]",
			Short: short,
			Args: func(cmd *cobra.Command, args []string) error {
				// Flags are parsed by now: a folder stands in for an item ID.
				if len(args) < 1 || (len(args) == 1 && len(agents)+len(skills) == 0) {
					return usagef("%s: give a pack name and at least one item ID, --agents <folder> or --skills <folder>. Try `%s`.", cmd.CommandPath(), helpFor(cmd))
				}
				return nil
			},
			RunE: inScope(func(s project.Scope, args []string) error {
				return packEdit(sys, s, verb, args[0], args[1:], agents, skills)
			}),
		}
		folders(c, verb)
		return c
	}
	cmd.AddCommand(
		newCmd,
		edit("add", "add catalog items (skills, agents, file commands, plugins, Copilot plugins) or local folders of agents and skills"),
		edit("remove", "remove items or local folders"),
		&cobra.Command{
			Use:   "list",
			Short: "every pack in the scope: name, item count, description",
			Args:  noArgs,
			RunE:  inScope(func(s project.Scope, _ []string) error { return packList(sys, s) }),
		},
		&cobra.Command{
			Use:   "show <pack>",
			Short: "a pack's items: type, name, repo, stars and ID",
			Args:  exactArgs(1, "one pack name"),
			RunE:  inScope(func(s project.Scope, args []string) error { return packShow(sys, s, args[0]) }),
		},
		newPackBuildCmd(sys, &global),
		newInstallCmd(sys),
	)
	return cmd
}

// currentScope is the project around the working directory, or with global
// the user scope.
func currentScope(sys System, global bool) (project.Scope, error) {
	p, err := ipmPaths(sys)
	if err != nil {
		return project.Scope{}, err
	}
	cwd := ""
	if sys.Getwd != nil {
		if cwd, err = sys.Getwd(); err != nil {
			return project.Scope{}, err
		}
	}
	s, _, err := project.Find(cwd, global, p.Home)
	return s, err
}

func findPack(packs []project.Pack, name string) int {
	return slices.IndexFunc(packs, func(p project.Pack) bool { return p.Name == name })
}

func packNew(sys System, scope project.Scope, name, description, sourceFolder string, agents, skills []string) error {
	// Every folder is checked before the pack is created, so a refusal
	// writes nothing.
	var err error
	if agents, err = localFolders(sys, scope, "agents", agents); err != nil {
		return err
	}
	if skills, err = localFolders(sys, scope, "skills", skills); err != nil {
		return err
	}
	if sourceFolder != "" {
		found := 0
		for _, sub := range []struct {
			name string
			list *[]string
		}{{"agents", &agents}, {"skills", &skills}} {
			got, err := localFolders(sys, scope, sub.name, []string{filepath.Join(sourceFolder, sub.name)})
			if err != nil {
				continue
			}
			found++
			if !slices.Contains(*sub.list, got[0]) {
				*sub.list = append(*sub.list, got[0])
			}
		}
		if found == 0 {
			return usagef("%s has no agents or skills folder — name the folders with --agents and --skills", sourceFolder)
		}
	}
	if err := createPack(scope, name, description); err != nil {
		return err
	}
	file := scope.Root + "/" + project.File
	if len(agents)+len(skills) == 0 {
		fmt.Fprintf(sys.Stdout, "%s pack %s created in %s\n\nNext: ipm pack add %s <item id>…  (find IDs with `ipm search`)\n", ok, name, file, name)
		return nil
	}
	p, err := editPack(scope, name, func(p *project.Pack) error {
		p.Agents, p.Skills = agents, skills
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(sys.Stdout, "%s pack %s created in %s: %s\n\nNext: ipm pack build\n", ok, name, file, localSummary(scope, p))
	return nil
}

// localFolders turns folders named on the command line (absolute, or
// relative to the working directory) into the form ipm.toml holds:
// slash-separated and relative to the scope's root. Each must be a folder
// inside the root.
func localFolders(sys System, scope project.Scope, kind string, args []string) ([]string, error) {
	var out []string
	for _, arg := range args {
		abs := arg
		if !filepath.IsAbs(abs) {
			cwd := scope.Root
			if sys.Getwd != nil {
				var err error
				if cwd, err = sys.Getwd(); err != nil {
					return nil, err
				}
			}
			abs = filepath.Join(cwd, arg)
		}
		rel, err := filepath.Rel(scope.Root, abs)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, usagef("--%s %s is outside %s: a pack's local folders must be inside the folder holding %s", kind, arg, scope.Root, project.File)
		}
		if info, err := os.Stat(abs); err != nil || !info.IsDir() {
			return nil, usagef("--%s %s is not a folder", kind, arg)
		}
		if rel = filepath.ToSlash(rel); !slices.Contains(out, rel) {
			out = append(out, rel)
		}
	}
	return out, nil
}

// localSummary counts what a pack's local folders hold now, as "2 agent(s)
// and 9 skill(s) from 2 local folder(s)".
func localSummary(scope project.Scope, p project.Pack) string {
	items, _, err := assemble.ScanLocal(scope.Root, p)
	if err != nil {
		return fmt.Sprintf("%d local folder(s)", len(p.Agents)+len(p.Skills))
	}
	n := map[string]int{}
	for _, it := range items {
		n[it.Type]++
	}
	return fmt.Sprintf("%d agent(s) and %d skill(s) from %d local folder(s)", n[catalog.TypeAgent], n[catalog.TypeSkill], len(p.Agents)+len(p.Skills))
}

// createPack adds an empty pack to the scope's ipm.toml, with the default
// description when none is given. ipm pack new and the TUI share it. A name
// that isn't kebab-case (which claude plugin validate --strict wants) is a
// usage error; ipm.toml can still hold other valid names by hand.
func createPack(scope project.Scope, name, description string) error {
	if !pack.Kebab(name) || pack.Reserved(name) {
		like := ""
		if k := pack.KebabOf(name); k != "" && k != name && !pack.Reserved(k) {
			like = fmt.Sprintf(", like %q", k)
		}
		return usagef("%q can't be a pack name: use lowercase letters, digits and single hyphens%s, and avoid names Claude Code reserves (claude-…, anthropic-…, \"official\" beside claude or anthropic)", name, like)
	}
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return err
	}
	if findPack(packs, name) >= 0 {
		return fmt.Errorf("pack %s already exists", name)
	}
	if description == "" {
		description = defaultDescription(name)
	}
	packs = append(packs, project.Pack{Name: name, Description: description})
	return project.SavePacks(scope.Root, packs)
}

// defaultDescription is a pack's description when it has none: claude plugin
// validate --strict refuses a plugin without one.
func defaultDescription(name string) string { return "ipm pack " + name }

// pickable checks that an item exists and can be picked on its own; when it
// can't, the error says what to pick instead.
func pickable(g *catgraph.Graph, packName, id string) error {
	n, found := g.Node(id)
	if !found {
		return fmt.Errorf("no item %s in the catalog — find IDs with `ipm search`", id)
	}
	typ, _ := n["type"].(string)
	switch typ {
	case catalog.TypeSkill, catalog.TypeAgent, catalog.TypePlugin, catalog.TypeCopilotPlugin:
		return nil
	case catalog.TypeCommand:
		if !strings.Contains(id, "#") {
			return nil
		}
	case catalog.TypeRepo, catalog.TypeMarketplace:
		return fmt.Errorf("%s is a %s — pick the plugins, skills, agents or commands it holds (see `ipm show tree %s`)", id, typ, id)
	}
	var owners []string
	if l, ok := n["plugins"].([]any); ok {
		for _, o := range l {
			owners = append(owners, fmt.Sprint(o))
		}
	}
	if len(owners) == 0 {
		return fmt.Errorf("%s can't be picked on its own, and no plugin in the catalog owns it", id)
	}
	return fmt.Errorf("%s comes only with its plugin: `ipm pack add %s %s`", id, packName, strings.Join(owners, " "))
}

func packEdit(sys System, scope project.Scope, verb, name string, ids, agents, skills []string) error {
	var p project.Pack
	var err error
	if len(agents)+len(skills) > 0 {
		if p, err = editLocal(sys, scope, verb, name, agents, skills); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		if verb == "add" {
			p, err = addToPack(sys, scope, name, ids)
		} else {
			p, err = removeFromPack(scope, name, ids)
		}
		if err != nil {
			return err
		}
	}
	line := fmt.Sprintf("%d item(s)", len(p.Items))
	if len(p.Agents)+len(p.Skills) > 0 {
		line += ", " + localSummary(scope, p)
	}
	fmt.Fprintf(sys.Stdout, "%s pack %s: %s\n\nNext: ipm pack build\n", ok, name, line)
	return nil
}

// editLocal adds local folders to a pack or removes them. Added folders must
// exist inside the project; a folder to remove is matched as ipm.toml holds
// it, so one that has since been deleted can still be dropped.
func editLocal(sys System, scope project.Scope, verb, name string, agents, skills []string) (project.Pack, error) {
	if verb == "add" {
		var err error
		if agents, err = localFolders(sys, scope, "agents", agents); err != nil {
			return project.Pack{}, err
		}
		if skills, err = localFolders(sys, scope, "skills", skills); err != nil {
			return project.Pack{}, err
		}
	}
	return editPack(scope, name, func(p *project.Pack) error {
		for _, l := range []struct {
			kind string
			args []string
			have *[]string
		}{{"agents", agents, &p.Agents}, {"skills", skills, &p.Skills}} {
			for _, f := range l.args {
				if verb == "add" {
					if !slices.Contains(*l.have, f) {
						*l.have = append(*l.have, f)
					}
					continue
				}
				j := slices.Index(*l.have, filepath.ToSlash(filepath.Clean(f)))
				if j < 0 {
					if rel, err := localFolders(sys, scope, l.kind, []string{f}); err == nil {
						j = slices.Index(*l.have, rel[0])
					}
				}
				if j < 0 {
					return fmt.Errorf("%s is not a local %s folder of pack %s", f, l.kind, name)
				}
				*l.have = slices.Delete(*l.have, j, j+1)
			}
		}
		return nil
	})
}

// addToPack adds catalog items to a pack: every ID is checked first, so a
// refusal writes nothing; IDs already in the pack are skipped. ipm pack add
// and the TUI share it.
func addToPack(sys System, scope project.Scope, name string, ids []string) (project.Pack, error) {
	return editPack(scope, name, func(p *project.Pack) error {
		paths, err := ipmPaths(sys)
		if err != nil {
			return err
		}
		g, err := catgraph.Load(paths.Catalog())
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := pickable(g, name, id); err != nil {
				return err
			}
		}
		for _, id := range ids {
			if !slices.Contains(p.Items, id) {
				p.Items = append(p.Items, id)
			}
		}
		return nil
	})
}

// removeFromPack removes items from a pack; an ID not in it is an error and
// nothing is written.
func removeFromPack(scope project.Scope, name string, ids []string) (project.Pack, error) {
	return editPack(scope, name, func(p *project.Pack) error {
		for _, id := range ids {
			j := slices.Index(p.Items, id)
			if j < 0 {
				return fmt.Errorf("%s is not in pack %s", id, name)
			}
			p.Items = slices.Delete(p.Items, j, j+1)
		}
		return nil
	})
}

// editPack loads the scope's packs, applies change to the named one and saves
// them all, unless change fails.
func editPack(scope project.Scope, name string, change func(*project.Pack) error) (project.Pack, error) {
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return project.Pack{}, err
	}
	i := findPack(packs, name)
	if i < 0 {
		return project.Pack{}, fmt.Errorf("no pack %s — create it with `ipm pack new %s`", name, name)
	}
	if err := change(&packs[i]); err != nil {
		return project.Pack{}, err
	}
	return packs[i], project.SavePacks(scope.Root, packs)
}

func packList(sys System, scope project.Scope) error {
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return err
	}
	if len(packs) == 0 {
		fmt.Fprintf(sys.Stdout, "no packs in %s — create one with `ipm pack new <name>`\n", scope.Root)
		return nil
	}
	tw := tabwriter.NewWriter(sys.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "PACK\tITEMS\tDESCRIPTION")
	// The count includes what each pack's local folders hold now.
	if all, _, err := assemble.WithLocal(scope.Root, packs, map[string]project.LockItem{}); err == nil {
		packs = all
	}
	for _, p := range packs {
		fmt.Fprintf(tw, "%s\t%d\t%s\n", p.Name, len(p.Items), p.Description)
	}
	return tw.Flush()
}

func packShow(sys System, scope project.Scope, name string) error {
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return err
	}
	i := findPack(packs, name)
	if i < 0 {
		return fmt.Errorf("no pack %s — `ipm pack list` shows the packs here", name)
	}
	p, err := ipmPaths(sys)
	if err != nil {
		return err
	}
	g, _ := catgraph.Load(p.Catalog())
	lock, _ := project.LoadLock(scope.IPMDir())
	if lock == nil {
		lock = map[string]project.LockItem{}
	}
	if packs, _, err = assemble.WithLocal(scope.Root, packs, lock); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(sys.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TYPE\tNAME\tREPO\t★\tID")
	skills := map[string]string{} // skill name → the first item ID with it
	var dups []string
	for _, id := range packs[i].Items {
		typ, nm, repo, stars := "?", "", "", ""
		if g != nil {
			if n, found := g.Node(id); found {
				typ, _ = n["type"].(string)
				nm, _ = n["name"].(string)
				repo, _ = n["repo"].(string)
				if s, ok := g.Stars(repo); ok {
					stars = search.Stars(s)
				}
			}
		}
		if typ == "?" {
			if l, found := lock[id]; found {
				typ, nm, repo = l.Type, l.Name, l.Repo
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", typ, nm, repo, stars, id)
		if base := assemble.FileName(project.LockItem{Name: nm}); typ == catalog.TypeSkill && base != "" {
			if first, dup := skills[base]; dup {
				dups = append(dups, assemble.DuplicateSkill(name, id, base, first))
			} else {
				skills[base] = id
			}
		}
	}
	tw.Flush()
	for _, d := range dups {
		fmt.Fprintf(sys.Stdout, "%s %s\n", warn, d)
	}
	fmt.Fprintf(sys.Stdout, "\n%s — %d item(s)\n", packs[i].Description, len(packs[i].Items))
	for _, f := range packs[i].Agents {
		fmt.Fprintln(sys.Stdout, "local agents: "+f)
	}
	for _, f := range packs[i].Skills {
		fmt.Fprintln(sys.Stdout, "local skills: "+f)
	}
	installs, err := loadInstalls(sys, scope)
	if err != nil {
		return err
	}
	for _, in := range installs {
		if in.Pack != name {
			continue
		}
		line := "installed: " + in.Target
		if label := cmp.Or(in.Scope, in.Name); label != "" {
			line += " " + label
		}
		if in.Path != "" {
			line += " " + in.Path
		}
		fmt.Fprintln(sys.Stdout, line)
	}
	return nil
}
