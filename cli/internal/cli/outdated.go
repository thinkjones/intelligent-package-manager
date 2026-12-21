package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/thinkjones/intelligent-package-manager/cli/internal/assemble"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/catgraph"
	"github.com/thinkjones/intelligent-package-manager/cli/internal/project"
)

func newOutdatedCmd(sys System) *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "outdated",
		Short: "pack items whose pin differs from your catalog — exits 1 when any does",
		Long: `List the pack items whose pin in .ipm/ipm.lock differs from your catalog,
or that are not built yet, or that left the catalog. Exits 1 when any does.

It reads only the lock and the catalog. Run ` + "`ipm catalog sync --upgrade`" + ` first
to fetch newer upstream commits, and ` + "`ipm update`" + ` to move the pins.`,
		Args: noArgs,
		RunE: func(*cobra.Command, []string) error { return runOutdated(sys, global) },
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "check your user scope ($IPM_HOME/global)")
	return cmd
}

func newUpdateCmd(sys System) *cobra.Command {
	var global bool
	cmd := &cobra.Command{
		Use:   "update [pack]...",
		Short: "re-pin packs to your catalog, rebuild and reinstall them where recorded",
		Long: `Re-pin every item of the named packs (every pack, without names) to the
commit in your catalog, rebuild, print each pin that moved, and install
those packs again wherever their recorded installs say.

A repo has one pin in a lock, so items of other packs from the same repos
move too, and those packs are reinstalled as well. Run
` + "`ipm catalog sync --upgrade`" + ` first to fetch newer upstream commits.`,
		RunE: func(_ *cobra.Command, names []string) error { return runUpdate(sys, global, names) },
	}
	cmd.Flags().BoolVarP(&global, "global", "g", false, "update your user scope ($IPM_HOME/global)")
	return cmd
}

// scopePacksOrFail is the scope's packs, or the error a build gives when
// there are none.
func scopePacksOrFail(scope project.Scope) ([]project.Pack, error) {
	packs, err := project.LoadPacks(scope.Root)
	if err != nil {
		return nil, err
	}
	if len(packs) == 0 {
		return nil, fmt.Errorf("no packs in %s — create one with `ipm pack new <name>`", filepath.Join(scope.Root, project.File))
	}
	return packs, nil
}

// shortPin is a pin as a table shows it: 7 characters of its commit, "entry"
// for an external plugin pinned by its upstream entry, "—" for none.
func shortPin(it project.LockItem, known bool) string {
	switch {
	case !known:
		return "—"
	case it.SHA == "":
		return "entry"
	}
	return it.SHA[:min(7, len(it.SHA))]
}

// samePin reports whether two pins are the same commit and upstream entry.
func samePin(a, b project.LockItem) bool { return a.SHA == b.SHA && a.Source == b.Source }

func runOutdated(sys System, global bool) error {
	scope, err := currentScope(sys, global)
	if err != nil {
		return err
	}
	packs, err := scopePacksOrFail(scope)
	if err != nil {
		return err
	}
	lock, err := project.LoadLock(scope.IPMDir())
	if err != nil {
		return err
	}
	p, err := ipmPaths(sys)
	if err != nil {
		return err
	}
	g, err := catgraph.Load(p.Catalog())
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(sys.Stdout, 0, 0, 2, ' ', 0)
	rows, items := 0, 0
	for _, pk := range packs {
		for _, id := range pk.Items {
			items++
			pinned, locked := lock[id]
			rec, inCatalog := g.Node(id)
			var fresh project.LockItem
			if inCatalog {
				fresh = assemble.Pin(id, rec)
			}
			status := ""
			switch {
			case !locked:
				status = "not built"
			case !inCatalog:
				status = "gone from catalog"
			case !samePin(pinned, fresh):
				status = "behind"
			default:
				continue
			}
			if rows == 0 {
				fmt.Fprintln(tw, "PACK\tSTATUS\tPINNED\tCATALOG\tITEM")
			}
			rows++
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", pk.Name, status, shortPin(pinned, locked), shortPin(fresh, inCatalog), id)
		}
	}
	if rows == 0 {
		fmt.Fprintf(sys.Stdout, "%s every pin matches your catalog (%d item(s) in %d pack(s))\n", ok, items, len(packs))
		fmt.Fprintln(sys.Stdout, "`ipm catalog sync --upgrade` fetches newer upstream commits")
		return nil
	}
	tw.Flush()
	fmt.Fprintf(sys.Stdout, "\n%d of %d item(s) differ from your catalog. `ipm update` re-pins, rebuilds and reinstalls; `ipm catalog sync --upgrade` first fetches newer upstream commits.\n", rows, items)
	return &ExitError{Code: 1}
}

func runUpdate(sys System, global bool, names []string) error {
	scope, err := currentScope(sys, global)
	if err != nil {
		return err
	}
	packs, err := scopePacksOrFail(scope)
	if err != nil {
		return err
	}
	for _, name := range names {
		if findPack(packs, name) < 0 {
			return fmt.Errorf("no pack %s — `ipm pack list` shows the packs here", name)
		}
	}
	before, err := project.LoadLock(scope.IPMDir())
	if err != nil {
		return err
	}
	drop, affected := repinScope(packs, names, before)
	all, err := loadInstalls(sys, scope)
	if err != nil {
		return err
	}
	var recs []installRecord
	for _, rec := range all {
		if !affected[rec.Pack] {
			continue
		}
		if _, found := installers[rec.Target]; !found {
			file, _ := installsFileName(sys, scope)
			return fmt.Errorf("%s: unknown target %q (use %s)\nnothing was updated; remove the stale record from %s or upgrade ipm", describeRecord(rec), rec.Target, targetNames(), file)
		}
		recs = append(recs, rec)
	}
	// Every pack re-pins everything, as pack build --update does, which
	// also reads no lock; named packs re-pin only their repos.
	if err := buildDropping(sys, global, len(names) == 0, drop, false, false); err != nil {
		return err
	}
	after, err := project.LoadLock(scope.IPMDir())
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(drop))
	for id := range drop {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	moved := 0
	for _, id := range ids {
		old, had := before[id]
		now, has := after[id]
		if had && has && samePin(old, now) {
			continue
		}
		moved++
		fmt.Fprintf(sys.Stdout, "%s %s  %s → %s\n", ok, id, shortPin(old, had), shortPin(now, has))
	}
	if moved == 0 {
		fmt.Fprintf(sys.Stdout, "%s every pin already matched your catalog\n", ok)
	}
	if len(recs) == 0 {
		fmt.Fprintln(sys.Stdout, "no recorded installs to update — install with `ipm install <target> <pack>`")
		return nil
	}
	if failed := installRecords(sys, scope, global, recs); failed > 0 {
		fmt.Fprintf(sys.Stdout, "%s %d of %d installs failed; the new pins are built, so rerun `ipm install` once it is fixed\n", bad, failed, len(recs))
		return &ExitError{Code: 1}
	}
	return nil
}

// repinScope is what ipm update re-pins: with no names, every pack's items
// and every pin; with names, every pin from a repo those packs' items are
// pinned in (a repo has one pin in a lock), plus their items and a Copilot
// plugin's skills. affected is the packs holding any of them.
func repinScope(packs []project.Pack, names []string, lock map[string]project.LockItem) (drop, affected map[string]bool) {
	drop, affected = map[string]bool{}, map[string]bool{}
	repos := map[string]bool{}
	for _, pk := range packs {
		if len(names) > 0 && !slices.Contains(names, pk.Name) {
			continue
		}
		for _, id := range pk.Items {
			drop[id] = true
			if l, ok := lock[id]; ok {
				repos[l.Repo] = true
				for _, skill := range assemble.CopilotSkills(l) {
					drop[skill] = true
				}
			}
		}
	}
	for id, l := range lock {
		if len(names) == 0 || repos[l.Repo] {
			drop[id] = true
		}
	}
	for _, pk := range packs {
		if slices.ContainsFunc(pk.Items, func(id string) bool { return drop[id] }) {
			affected[pk.Name] = true
		}
	}
	return drop, affected
}

// installRecords installs each record again through its target's installer,
// printing what each did, and returns how many failed. Every target must be
// known.
func installRecords(sys System, scope project.Scope, global bool, recs []installRecord) int {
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
	return failed
}
