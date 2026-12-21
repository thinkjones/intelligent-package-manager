package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/catgraph"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/pack"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

// newAddCmd is ipm add: pack add, build and install in one step.
func newAddCmd(sys System) *cobra.Command {
	var packName string
	var global, noInstall bool
	cmd := &cobra.Command{
		Use:   "add <id>...",
		Short: "add items to a pack, build it and install it, in one step",
		Long: `Add catalog items to a pack, build it and install it, in one step.

The pack is --pack, else the scope's only pack, else a new one named after
the project folder ("global" with -g). It is installed wherever its recorded
installs say, else into Claude Code (project scope; user scope with -g).
Find IDs with ` + "`ipm search`" + `.`,
		Args: minArgs(1, "at least one item ID"),
		RunE: func(_ *cobra.Command, ids []string) error {
			return runAdd(sys, global, packName, ids, noInstall)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&packName, "pack", "p", "", "the pack to add to (created if missing)")
	f.BoolVarP(&global, "global", "g", false, "use your user scope ($IPM_HOME/global) instead of the project")
	f.BoolVar(&noInstall, "no-install", false, "add and build only")
	return cmd
}

// runAdd adds ids to a pack, creating it if needed, then builds it and
// installs it again wherever it is recorded, or into Claude Code. Every ID,
// the recorded targets and claude (when it will be needed) are checked
// before anything is written.
func runAdd(sys System, global bool, packName string, ids []string, noInstall bool) error {
	scope, err := currentScope(sys, global)
	if err != nil {
		return err
	}
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return err
	}
	name, err := addTarget(scope, packs, packName)
	if err != nil {
		return err
	}
	if err := checkPickable(sys, name, ids); err != nil {
		return err
	}
	var recs []installRecord
	if !noInstall {
		all, err := loadInstalls(sys, scope)
		if err != nil {
			return err
		}
		for _, rec := range all {
			if rec.Pack != name {
				continue
			}
			if _, found := installers[rec.Target]; !found {
				file, _ := installsFileName(sys, scope)
				return fmt.Errorf("%s: unknown target %q (use %s)\nnothing was added; remove the stale record from %s or upgrade ipm", describeRecord(rec), rec.Target, targetNames(), file)
			}
			recs = append(recs, rec)
		}
		if len(recs) == 0 {
			if err := needClaude(sys); err != nil {
				return fmt.Errorf("%v — or add with --no-install", err)
			}
		}
	}
	if findPack(packs, name) < 0 {
		if err := createPack(scope, name, ""); err != nil {
			return err
		}
		fmt.Fprintf(sys.Stdout, "%s pack %s created in %s\n", ok, name, filepath.Join(scope.Root, project.File))
	}
	p, err := editPack(scope, name, func(p *project.Pack) error {
		appendItems(p, ids)
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(sys.Stdout, "%s pack %s: %d item(s)\n", ok, name, len(p.Items))

	if noInstall {
		return build(sys, global, false, false, true)
	}
	if len(recs) == 0 {
		done, err := installClaude(sys, scope, name, project.Install{}, installOpts{Global: global}, sys.Stdout)
		if err != nil {
			return err
		}
		fmt.Fprintf(sys.Stdout, "%s installed %s\n", ok, done)
		return nil
	}
	failed := 0
	for _, rec := range recs {
		done, err := installers[rec.Target](sys, scope, rec.Pack, rec.Install, installOpts{Global: global}, sys.Stdout)
		if err != nil {
			failed++
			fmt.Fprintf(sys.Stdout, "%s %s: %v\n", bad, describeRecord(rec), err)
			continue
		}
		fmt.Fprintf(sys.Stdout, "%s installed %s\n", ok, done)
	}
	if failed > 0 {
		fmt.Fprintf(sys.Stdout, "%s %d of %d installs of %s failed; the items are in the pack, so rerun `ipm install` once it is fixed\n", bad, failed, len(recs), name)
		return &ExitError{Code: 1}
	}
	return nil
}

// addTarget is the pack ipm add adds to: the one named, else the scope's
// only pack, else (with none) one named after the project folder, or
// "global" in the user scope.
func addTarget(scope project.Scope, packs []project.Pack, named string) (string, error) {
	if named != "" {
		return named, nil
	}
	switch len(packs) {
	case 0:
		if scope.Global {
			return "global", nil
		}
		name := pack.KebabOf(filepath.Base(scope.Root))
		if name == "" || pack.Reserved(name) {
			return "", usagef("add: name the pack to create with --pack — %q can't be a pack name", filepath.Base(scope.Root))
		}
		return name, nil
	case 1:
		return packs[0].Name, nil
	}
	names := make([]string, len(packs))
	for i, p := range packs {
		names[i] = p.Name
	}
	return "", usagef("add: this scope has %d packs (%s) — name one with --pack", len(packs), strings.Join(names, ", "))
}

// checkPickable checks every ID can be picked into the pack, so a refusal
// writes nothing.
func checkPickable(sys System, packName string, ids []string) error {
	paths, err := ipmPaths(sys)
	if err != nil {
		return err
	}
	g, err := catgraph.Load(paths.Catalog())
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := pickable(g, packName, id); err != nil {
			return err
		}
	}
	return nil
}

// appendItems adds the IDs the pack doesn't hold yet, in order.
func appendItems(p *project.Pack, ids []string) {
	for _, id := range ids {
		if !slices.Contains(p.Items, id) {
			p.Items = append(p.Items, id)
		}
	}
}
