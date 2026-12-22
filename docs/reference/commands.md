---
title: Commands
parent: Reference
nav_order: 1
---

# Commands
{: .no_toc }

Every `ipm` command and flag, in the order of the workflow: onboard → marketplace → catalog → search → pack → install. `ipm help <command>` prints the same from the CLI.
{: .fs-6 .fw-300 }

1. TOC
{:toc}

Flags may come before or after positional arguments. Long flags take two dashes (`--update`); `-g` is short for `--global`. `ipm <command> --help` and `ipm help <command>` print a command's usage and flags, and a mistyped command gets a suggestion.

## Getting started

### `ipm onboard`

```text
ipm onboard [--list <path|url>] [--lists <name>]… [--keep|--fresh] [--yes]
```

Takes you from nothing to a searchable library. It first prints the four concepts, one line each (marketplace, catalog, pack, install), then picks sources from the marketplace's curated list, adds them, and runs `ipm catalog sync`, `ipm marketplace stats` and `ipm catalog serve`, printing `✓` or `✗` for each step. Stats are skipped when `gh` is missing or not logged in; search is skipped when Docker isn't running (`start Docker, then ipm catalog serve`). Stats are optional, so if some repos' stats can't be fetched it prints `! stats · N fetched, N skipped, N failed — carrying on; rerun: ipm marketplace stats` and goes on. Any other failed step prints `rerun: <command>` and exits 1. It ends with `✓ library ready — N sources, M artifacts` and `try: ipm search … · ipm tui`.

If `ipm` already has sources or a catalog, it prints, for example, `found existing ipm data: 26 sources · 3,280 artifacts · synced 2026-10-09` and asks `[u]se it · [b]ack it up and start fresh · [q]uit`. Backing up renames the home and cache folders to `<folder>.backup-YYYYMMDD-HHMM` and prints how to undo it: `to restore: rm -rf <home> <cache> && mv <home>.backup-… <home> && mv <cache>.backup-… <cache> && ipm catalog serve`. If you then quit the checklist, it says `no sources added; your data was backed up to …` and prints the same line. With sources you already follow, `enter` with nothing new ticked continues with those (`0 new repos — y continue with the N you follow`), so rerunning `ipm onboard` after a failed step resumes it. While filtering, space on a list ticks only the repos shown.

The curated list is fetched each time and cached under the cache folder's `curated/`; offline, the cached copy is used. In a terminal it shows a checklist of the lists, which expand into their repos; see [Getting started](../getting-started.md#onboard) for the keys. The line above the key hints shows the highlighted repo's topics and homepage. On a fresh start "AI · Agentic Engineering Methods" and "AI · Skills, Plugins & Registries" are ticked; repos you already follow show `✓` and nothing is ticked. Rerunning `ipm onboard` adds only what is new.

| Flag | Does |
| --- | --- |
| `--list L` | The curated list: a URL or a file; a GitHub `blob/` link is read as the raw file. Default `https://raw.githubusercontent.com/thinkjones/intelligent-package-manager/main/source-packs.toml`. The format is in [Curated lists](../guides/sources.md#curated-lists). |
| `--lists NAME` | Follow every repo in this list, by exact name (repeatable). Skips the checklist. |
| `--yes` | Follow the pre-ticked lists without showing the checklist. |
| `--keep` | Use existing ipm data without asking. |
| `--fresh` | Back up existing ipm data and start fresh without asking. |

When not in a terminal, `--lists` or `--yes` is required, and so is `--keep` or `--fresh` if data exists. `--keep` and `--fresh` together are a usage error.

It then runs five steps: add the sources, `ipm catalog sync`, `ipm marketplace stats`, starting the search server and loading the search index. In a terminal, one line is redrawn while they run:

```text
[████████░░░░░░░░░░░░] 3/5 stats · 17/42 anthropics/skills · 0:48
```

The bar covers all five steps and moves inside `stats` (per repo) and `load` (per 500 documents); after the step comes the last line it printed or its count, then the time since the steps began. The steps' own output is not shown. Each finished step leaves one line, such as `✓ sync · catalog: 3280 record(s), 2 warning(s)`; run `ipm catalog rebuild` to read the warnings. If a step fails, everything it printed is shown, then `✗ <step>` and `rerun: <command>`. When stdout is not a terminal there is no bar and each step prints what it prints on its own.

## Marketplace

The marketplace is the curated list of repos worth following (by default this repo's `source-packs.toml`). Following a repo makes it a source: `ipm` fetches, pins and catalogs it.

### `ipm marketplace`

```text
ipm marketplace [--list <path|url>] [--lists <name>]… [--followed]
ipm marketplace add <repo>…
ipm marketplace remove <repo>…
ipm marketplace import <path/to/manifest.toml>
ipm marketplace stats
```

Run alone, it shows the curated repos grouped by list, each with a `✓` when you follow it, its stars and its description, then the repos you follow that no list holds under `Other`, and ends with `✓ follows N of the repos shown`. The curated list is fetched each time and cached under the cache folder's `curated/`; offline, the cached copy is used.

| Flag | Does |
| --- | --- |
| `--list L` | The curated list: a URL or a file. Default `https://raw.githubusercontent.com/thinkjones/intelligent-package-manager/main/source-packs.toml`. |
| `--lists NAME` | Show only this list, by exact name (repeatable). |
| `--followed` | Show only the repos you follow, grouped by list, each with its alias, repo, stars, ref and pinned commit (`not synced` until `ipm catalog sync`), then its description, topics and homepage. See [List and remove](../guides/sources.md#list-and-remove). |

| Subcommand | Does |
| --- | --- |
| `add` | Follow repos: `owner/repo[@ref]`, a git URL (`https://`, `ssh://`, `file://`, `git@`) with an optional `#ref`, or an external plugin ID (`plugin:<marketplace repo>#<name>`), which follows the repo the plugin lives in. A repo already followed, or two repos that would share an alias, is refused and nothing is written. |
| `remove` | Stop following repos. An unknown repo is an error and nothing is written. |
| `import` | One-time migration from an aihs-era `manifest.toml`. |
| `stats` | Fetch GitHub stars, forks, topics, licence, description and last push for every repo in the catalog into `github.jsonl`. Needs `gh`, logged in. A repo GitHub answers 404 for (deleted, renamed or private) is skipped with `- owner/repo  not found on GitHub (deleted, renamed or private), skipped`; a repo that fails otherwise keeps its previous stats, prints `✗` and makes it exit 1. It ends with `N fetched, N skipped, N failed — <path>`. |

`add`, `remove` and `import` only edit the source list; run `ipm catalog sync` after.

## Catalog

### `ipm catalog`

```text
ipm catalog
ipm catalog sync [--upgrade]
ipm catalog rebuild
ipm catalog serve [--stop]
ipm catalog scan [--paths] [owner/repo…]
ipm catalog search [flags] <query>
```

Run alone, it prints a summary: how many sources you follow and how many are synced, the items by type, when the catalog was last built, and the search server's state (`running, N document(s)`, or how to set it up).

```text
sources     0 followed, 0 synced
items       none
last index  never — run `ipm catalog sync`
search      no search server set up — run `ipm catalog serve`
```

### `ipm catalog sync`

```text
ipm catalog sync [--upgrade]
```

Has pnpm fetch and pin every source, then rebuilds the catalog and, when the search server is up, reloads the search index. With the server off it prints `- search not loaded: run ipm catalog serve, which loads it`. If pnpm fails, the catalog is unchanged and `ipm` exits 1.

| Flag | Does |
| --- | --- |
| `--upgrade` | Move every source to the latest commit of its branch or tag first. |

### `ipm catalog rebuild`

```text
ipm catalog rebuild
```

Rebuilds the catalog from your synced sources, without fetching, then reloads the search index when the server is up (the same hint otherwise). Use it after `ipm marketplace stats` to refresh the stars in search.

### `ipm catalog serve`

```text
ipm catalog serve [--stop]
```

Starts Typesense in Docker as container `ipm-typesense` on `127.0.0.1:8108`, with its data in your cache folder, then loads your catalog into it unless the index already holds it: it loads when the index is missing or empty, when its document count differs from the catalog's, or when the catalog changed since the last full load (new stars from `ipm marketplace stats`, say). Otherwise it prints `✓ search index current (N document(s))`. With no catalog yet it says to run `ipm catalog sync`, which loads search itself.

| Flag | Does |
| --- | --- |
| `--stop` | Stop the server. Its data is kept. |

### `ipm catalog scan`

```text
ipm catalog scan [--paths] [owner/repo…]
```

Reports each synced source's commit and its plugins, Copilot plugins, marketplaces, and `skills`, `hooks` and `agents` folders.

| Flag | Does |
| --- | --- |
| `--paths` | List every folder found, not only the counts. |

## Search

### `ipm search`

```text
ipm search [flags] <query>
ipm catalog search [flags] <query>
```

Hybrid keyword and semantic search; the two spellings are the same command. Semantic search needs `ipm catalog serve`, which loads the index. When the server can't answer (not set up, not running, no index, or an index from an older `ipm`), `ipm search` searches the catalog by keyword instead and prints one line on stderr saying why, for example `! keyword search over the catalog: the search server is not running — run ipm catalog serve`. Every flag works the same; `--explain`'s SEM column is `—`. Each hit's full ID is printed on the line under it. The table fits the terminal width (or `COLUMNS`), dropping DESCRIPTION, then PLUGINS, then REPO when narrow; piped output isn't cut.

| Flag | Does |
| --- | --- |
| `--type T` | Only this type (repeatable): `repo`, `marketplace`, `plugin`, `copilot-plugin`, `skill`, `agent`, `command`, `hook`, `mcp`. |
| `--repo R` | Only artifacts from this repo (repeatable). |
| `--tag T` | Only artifacts with this tag or topic (repeatable). |
| `--limit N` | Results to show, at most 250. Default 20. |
| `--page N` | Page of results, `--limit` per page. |
| `--all` | Every result, fetched 250 at a time. |
| `--keyword` | Keyword ranking only. |
| `--explain` | Add KW and SEM columns. |
| `--ids` | Only each hit's ID, one per line. Doesn't combine with `--json`. |
| `--json` | One JSON line per hit. |

### `ipm show`

```text
ipm show [--json] <id>
ipm show tree [flags] <id>
ipm show graph [flags] <id>
```

An artifact's fields, its repo's GitHub stats, and its neighbours: `up:` (what contains it, within its repo), `down:` (what it contains) and `used by:` (external entries in other repos that reference it — for a repo, anything in it). Reads the catalog; no search server needed.

| Flag | Does |
| --- | --- |
| `--json` | Print the catalog record as JSON. |

### `ipm show tree`

```text
ipm show tree [flags] <id>
```

An artifact's relationships as a tree. Reads the catalog.

| Flag | Does |
| --- | --- |
| `--up` | Walk to what contains the artifact, instead of what it contains. |
| `--depth N` | Levels to show. Default: 3 from a repo, otherwise all. |
| `--all` | Show every child, not the first 25. |

### `ipm show graph`

```text
ipm show graph [flags] <id>
```

An artifact's neighbourhood as a Mermaid or Graphviz graph. Reads the catalog.

| Flag | Does |
| --- | --- |
| `--format F` | `mermaid` (default) or `dot`. |
| `--depth N` | Levels to include. Default 2. |
| `--up` | Walk to what contains the artifact. |
| `--all` | Include every child, not the first 25. |

## Packs

### `ipm pack`

```text
ipm pack new <name> [--description …] [--source-folder <folder>] [--agents <folder>]… [--skills <folder>]… [-g]
ipm pack add <pack> [<id>…] [--agents <folder>]… [--skills <folder>]… [-g]
ipm pack remove <pack> [<id>…] [--agents <folder>]… [--skills <folder>]… [-g]
ipm pack list [-g]
ipm pack show <pack> [-g]
ipm pack build [-g] [--update] [--no-validate]
ipm pack install claude|gascity [pack] …      (same as ipm install claude|gascity)
```

| Subcommand | Does |
| --- | --- |
| `new` | Create a pack. Creates `ipm.toml` in the current folder if no folder above has one. The name must be kebab-case (lowercase letters, digits and single hyphens, as `claude plugin validate --strict` wants) and not one Claude Code reserves; otherwise it is a usage error (exit 2) that suggests the kebab form, e.g. `my-pack` for `my.pack`. With `--source-folder`, `--agents` or `--skills` the pack also takes [local folders](#local-folders); a folder that can't be used is a usage error and no pack is created. |
| `add` | Add catalog items, [local folders](#local-folders) or both; it needs at least one ID or folder. Every ID is checked first; if any is unknown or can't be picked, no item is added. Duplicates are ignored. |
| `remove` | Remove items or local folders. A folder is named as `ipm.toml` holds it (relative to the project), or by a path to it. |
| `list` | Every pack in the scope: name, item count (what its local folders hold now included), description. |
| `show` | A pack's items, local ones first with `local` as their repo: type, name, repo, stars and ID, then one `local agents:` or `local skills:` line per local folder, then a warning for each skill a build skips because an earlier skill has its name (see [`ipm pack build`](#ipm-pack-build)), then one `installed:` line for each place the pack is installed. |
| `build` | Build the scope's packs into plugins; see [`ipm pack build`](#ipm-pack-build). |
| `install` | The same as [`ipm install`](#ipm-install). |

| Flag | Does |
| --- | --- |
| `--description D` | The pack's description (`new`). Default: `ipm pack <name>`, since `claude plugin validate --strict` refuses a plugin without one. |
| `--source-folder F` | Take `F/agents` and `F/skills` as the pack's local folders, whichever exist (`new`). Neither existing is a usage error. |
| `--agents F` | A local folder of agents to take (`new`, `add`) or drop (`remove`). Repeatable. |
| `--skills F` | A local folder of skills to take (`new`, `add`) or drop (`remove`). Repeatable. |
| `-g` | Use your user scope (`$IPM_HOME/global`) instead of the project. |

#### Local folders

A pack can take the agents and skills in folders of your own project, with nothing to follow, sync or pin:

```sh
ipm pack new code-architecture --source-folder packs/code-architecture
# the same, naming each folder
ipm pack new code-architecture --agents packs/code-architecture/agents --skills packs/code-architecture/skills
# or on a pack you already have
ipm pack add code-architecture --agents packs/code-architecture/agents --skills packs/code-architecture/skills
```

A folder is given relative to where you run the command, or as an absolute path, and must be a folder inside the project (the folder holding `ipm.toml`); `ipm.toml` records it relative to the project. The pack holds the folder, not a list of what was in it: every build reads it again, so a skill you add to the folder later is in the next build without another `ipm pack add`.

What a folder gives the pack:

| Folder | Each of these directly inside it | Becomes |
| --- | --- | --- |
| `--skills` | A folder holding `SKILL.md` | A skill, named by the `name` in its frontmatter, else by its folder. |
| `--agents` | An `.md` file other than `README.md` | An agent, named by the `name` in its frontmatter, else by the file's name without `.md` or `.agent.md`. |
| `--agents` | A folder holding `agent.toml` (a Gas City agent) | An agent named by its folder. |

Nothing deeper in the folder is read. Local items come before the pack's catalog items, so a local skill wins a name clash with a picked one. Their IDs are `skill:local:<path>` and `agent:local:<path>`; they are shown by `ipm pack show` but are not written to `ipm.toml` or `.ipm/ipm.lock`, and one written into `items` by hand doesn't resolve.

A Gas City agent has no file Claude Code reads, so `ipm pack build` writes one: `agents/<name>.md` with the name, `agent.toml`'s `description` (and `option_defaults.model`, if set) as frontmatter and `prompt.template.md` (else `prompt.md`) as the body. A prompt holding template directives (`{{ … }}`) is built as it is, with a warning, since Claude Code reads them as plain text. `ipm install gascity` copies such an agent's folder unchanged.

### `ipm pack build`

```text
ipm pack build [-g] [--update] [--no-validate]
```

Builds every pack in the scope into a Claude Code plugin under `.ipm/plugins/`, makes sure the repos of any whole plugins you picked are fetched (so `ipm install gascity` can read their parts), writes the marketplace, `.claude-plugin/marketplace.json` beside `ipm.toml` (pointing at every file where it is, never into `.ipm/`, so the project, committed, is a marketplace anyone can add; see [the marketplace](files.md#the-marketplace)), and `.ipm/ipm.lock` (which records each whole plugin's `parts`), and validates the marketplace with `claude plugin validate --strict`. It refuses, writing nothing, when a `.claude-plugin/marketplace.json` that ipm didn't write is already there: `<path> exists and was not written by ipm — ipm pack build writes the packs' marketplace there; move that file, or keep ipm.toml in another folder`. Last, it writes `.ipm/build.stamp`, a hash of the packs, the lock and the ipm version, which lets `ipm install` skip a build that is already current. A failure leaves the previous build and lock in place. It only builds: it never touches your Claude Code configuration. A pack with no description gets `ipm pack <name>` in its plugin and marketplace entry.

A pack holds one skill per name, because Claude Code and Muse Code know a skill by the `name` in its `SKILL.md` (Muse refuses a plugin with two). When two skills in a pack have the same name, as when a repo keeps a copy of a skill under `skills/` and another under `plugins/…/skills/`, the one listed first in `ipm.toml` is built and the others are skipped with a warning: `<pack>: skipped <id>: the pack already has a skill named "<name>" (<first id>), and the first one listed wins — remove one with ipm pack remove <pack> <id>`. `ipm pack show` prints the same warnings. Agents and commands with the same name are both kept and renamed instead; see [the plugin's files](files.md).

Repos come from your home, not the project. A repo whose synced source (`$IPM_HOME/sources`) is at the pinned commit is read from there, with no pnpm and no network, so a project whose pins match your sources builds straight away. Any other pin is fetched into the pin store, `$IPM_HOME/pinned`, shared by every project: the build prints the pins it fetches and the pnpm command (`pnpm install … --store-dir $IPM_HOME/store --dir $IPM_HOME/pinned`), and a pin already there is never fetched again. If pnpm fails the build prints its output and `✗ pnpm failed`, exits 1 and changes nothing in `.ipm/`. Builds in several projects at once take turns on the pin store. `.ipm/` holds no pnpm files: the build removes `package.json`, `pnpm-lock.yaml`, `.pnpmfile.cjs` and `node_modules/` left there by older versions of ipm. The pin store is never pruned; `ipm uninstall --purge` deletes it with the rest of your home.

| Flag | Does |
| --- | --- |
| `-g` | Build your user scope's packs. |
| `--update` | Re-pin every item to the commit in your current catalog, instead of keeping the pins in `.ipm/ipm.lock`. |
| `--no-validate` | Skip `claude plugin validate --strict`. |

### `ipm add`

```text
ipm add <id>... [-p|--pack NAME] [-g] [--no-install]
```

`ipm pack add`, `ipm pack build` and `ipm install` in one step. The pack is `--pack` (created when missing), else the scope's only pack, else a new pack named after the project folder (`global` with `-g`); with several packs and no `--pack` it is a usage error listing them. After adding, it installs the pack again wherever its recorded installs say (each builds when stale), or, with none recorded, into Claude Code as `ipm install claude` does (project scope; user scope with `-g`) and records that install.

Every ID, the recorded targets and, when it will be needed, `claude` on PATH are checked before anything is written. A failed install leaves the items in the pack and exits 1; rerun `ipm install` once it is fixed.

| Flag | Does |
| --- | --- |
| `-p`, `--pack NAME` | The pack to add to; created if missing. |
| `-g` | Use your user scope. |
| `--no-install` | Add and build only. |

### `ipm outdated`

```text
ipm outdated [-g]
```

Lists the pack items whose pin in `.ipm/ipm.lock` differs from your catalog, one row each: `PACK`, `STATUS`, `PINNED`, `CATALOG` (7 characters of the commit, `entry` for an external plugin pinned by its upstream entry, `—` for none) and `ITEM`. The status is `behind` (the catalog has another commit or entry), `not built` (not in the lock yet) or `gone from catalog`. It reads only the lock and the catalog, never the network: run `ipm catalog sync --upgrade` first to fetch newer upstream commits. Exits 1 when any row is listed, so CI can use it; with none it prints `✓ every pin matches your catalog (N item(s) in M pack(s))` and exits 0.

### `ipm update`

```text
ipm update [pack]... [-g]
```

Re-pins every item of the named packs (every pack, without names; the same as `ipm pack build --update`) to your catalog, rebuilds, prints each pin that moved as `✓ <id>  <old> → <new>`, then installs the affected packs again wherever their recorded installs say. A repo has one pin in a lock, so naming a pack also moves the items of other packs from the same repos, and those packs are reinstalled too. Recorded targets are checked before anything is built; a failed install exits 1 with the new pins built, so rerun `ipm install` once it is fixed.

### `ipm install`

```text
ipm install claude [pack] [--scope user|project|local] [--path DIR] [-g] [--update] [--dry-run]
ipm install gascity [pack] [-C DIR] [--name NAME] [-g] [--force] [--update] [--dry-run]
ipm install muse [pack] [-g] [--force] [--update] [--dry-run]
ipm install agentskills [pack] [-C DIR] [-g] [--force] [--update] [--dry-run]
ipm install [-g]
```

#### `ipm install claude`

`ipm install claude` installs `pack` into Claude Code. `pack` may be left out when the scope has only one. It builds first when `.ipm/` is out of date (the build stamp no longer matches), printing `build is current` when it is not needed, then prints each `claude` command before running it and needs no confirmation: typing the command is the decision. Afterwards it records the install: in the pack's `[[packs.<name>.installs]]` table in `ipm.toml` for a project pack (a path inside the project is stored relative to it), or in `$IPM_HOME/installs.json` for a user-scope pack. Installing the same pack to the same target, path and scope again replaces its record; project and local scope at one folder are two records. `ipm pack install claude` is the same command.

| Flag | Does |
| --- | --- |
| `-s`, `--scope S` | `user` (every project, just you), `project` (a folder, shared through its `.claude/settings.json`) or `local` (a folder, just you). Default `project`; `user` with `-g`. |
| `-p`, `--path DIR` | The folder for project or local scope. Default: the pack's project. `~` and relative paths work. |
| `-g`, `--global` | Install a pack from your user scope. |
| `--update` | Re-pin every item to your current catalog and rebuild first. |
| `--dry-run` | Print the `claude` commands without building, running or recording anything. Can't be combined with `--update` (usage error, exit 2: `install claude: --dry-run and --update can't be used together`). |

The commands it runs: `claude plugin marketplace add <project> --scope S` (always — Claude Code accepts a repeat, and when it holds the marketplace from `<project>/.ipm`, where older builds wrote it, the add repoints it and the packs installed from it), `claude plugin marketplace update <name>` when Claude Code already knows the marketplace, then `claude plugin install <pack>@<name> --scope S`, or `claude plugin update …` when the pack is already installed there. Needs `claude` on your `PATH`.

#### `ipm install gascity`

`ipm install gascity` writes `pack` as a [Gas City](https://github.com/gastownhall/gascity) pack folder, `<DIR>/<NAME>`, that a city can import. Without `-C`, `DIR` is `./.ipm/.gascity` in the project you run it in (the nearest folder holding an `ipm.toml`, else the working directory), with `-g` too: your user-scope packs are written into the project, from the user scope's build. It is created when missing (and added to `.ipm/.gitignore` if that file lacks it); `ipm pack build` leaves it alone and git-ignores it. Like `install claude` it builds first unless the build is current. It reads no Gas City config and edits no city: it writes the folder, records the install and prints how to import it. `ipm pack install gascity` is the same command.

Without `pack` it installs every pack of the scope (with `-g`, every user-scope pack), in `ipm.toml` order, each into `<DIR>/<its name>`. It checks `-C` once, before building, so a bad `DIR` fails with one error and no build. It builds once first, then prints each pack's output and `✓ installed <pack> (gascity <folder>)`, or `✗ <pack>: <error>` for a pack that fails, which doesn't stop the rest. A pack whose name has a `.`, which a Gas City folder name can't, fails with `pack name "<pack>" isn't a valid Gas City folder name — install it alone with --name`. With more than one pack it ends with `✓ installed N packs` or `✗ N of M packs failed`; any failure exits 1. With no packs it fails with ``no packs in <path>/ipm.toml — create one with `ipm pack new <name>` ``.

| Flag | Does |
| --- | --- |
| `-C`, `--dir DIR` | The folder to write the pack folder into; it must exist. Default: `./.ipm/.gascity` in the project, with `-g` too (ipm creates it; a dry run doesn't). `~` and relative paths work. |
| `--name NAME` | The pack folder's name. Default: the pack's name. It must start with a letter or digit and use only letters, digits, `_` and `-`, else a usage error (exit 2). It names one folder, so it needs a pack: without one it is a usage error, `install gascity: --name needs a pack — it names one pack folder`. |
| `-g`, `--global` | Install packs from your user scope, into the project's `.ipm/.gascity`. The installs are recorded in `$IPM_HOME/installs.json` with the absolute folder, so `ipm install -g` replays them into that project from anywhere. |
| `--force` | Replace a folder ipm did not write, or take over another pack's install folder, removing that pack's record (for every pack, without `pack`). |
| `--update` | Re-pin every item to your current catalog and rebuild first. |
| `--dry-run` | List the files that would be written (for every pack, without `pack`), without building, writing or recording anything in the project (a repo missing from your home is still fetched into `$IPM_HOME/pinned`, to read it). Needs a current build: `--dry-run needs a current build — run ipm pack build first`. If the folder would be refused, it prints `would refuse: <message>` and exits 1. Can't be combined with `--update` (usage error, exit 2: `install gascity: --dry-run and --update can't be used together`). |

The folder holds `pack.toml`, `skills/<name>/` (each skill folder copied whole), `agents/<name>/prompt.md` with `agents/<name>/agent.toml`, and `mcp/<name>.toml`. Files are copied, not hard-linked, and two runs give byte-identical folders. Names are lowercased. For skills and agents `_` is kept and other characters become `-`; MCP server names also turn `_` into `-` (they use only `a-z 0-9 -`). Clashes within a kind get `-<owner>`, then `-2`, `-3`. An agent's prompt is its body without the frontmatter, as plain markdown (Gas City does not template it).

Gas City has no equivalent for some items, so ipm skips them and prints each as a warning:

| Message | Meaning |
| --- | --- |
| `skipped <id>: Gas City has no slash commands` | Commands, from a pack or from a whole plugin, are not written. |
| `skipped <id>: Gas City packs have no hooks` | A plugin's hooks are not written. |
| `skipped <id>: external plugin — its files live in another repo; add its skills and agents directly` | A plugin whose files are in another repo. Add its skills and agents to the pack instead. |
| `skipped <id>: its parts aren't recorded — run ipm pack build --update` | A whole plugin that the lock has no parts for; `ipm pack build --update` records them. |
| `skipped <id>: nothing Gas City can hold` | A whole plugin with no recorded parts (`parts = []` in `ipm.lock`). A plugin whose parts are all commands or hooks gets one skip line per part instead. |
| `agents/<name>: frontmatter is not valid YAML — wrote the body only` | The agent's frontmatter doesn't parse. ipm still writes `prompt.md` with the body and an `agent.toml` holding only `provider = "claude"`. |
| `agents/<name>: dropped tools, color — Gas City agents have no equivalent` | Agent frontmatter keys other than `name`, `description` and `model` are dropped, one warning per agent. |
| `mcp/<name>: dropped <keys>` | MCP server keys Gas City doesn't know (Claude's `type` is dropped silently). |
| `mcp/<name>: uses ${CLAUDE_PLUGIN_ROOT}, which Gas City does not set` | The server's command, arguments, environment or URL use Claude Code's plugin path, which won't resolve in a city. |

ipm writes into `<DIR>/.<NAME>.ipm-tmp` and swaps the result in, replacing a folder it wrote earlier completely, so items removed from a pack leave no files. A folder that exists, isn't empty and wasn't written by ipm (its `pack.toml` lacks ipm's header line) is refused with exit 1: `<path> exists and was not written by ipm — use --force to replace it`. A folder that a recorded install of another pack wrote, or of the same pack from the other scope (the project's `ipm.toml`, `$IPM_HOME/installs.json`, and the `ipm.toml` of the project whose `.ipm/.gascity` holds the folder are checked), is refused the same way: `<path> holds pack <other> (project|global) — use --name to pick another folder, or --force to replace it`. A user-scope pack and a project pack of the same name clash this way in `.ipm/.gascity`; installing the same pack from the same scope again is a reinstall. With `--force` the new install takes the folder over: ipm replaces it, removes the other pack's record from whichever file holds it, prints `replaced <other> (project|global)'s install at <path>`, and records the new install, so a replay never fights itself. It changes the records before writing the folder: if the write fails, the records already name the new pack, and a replay finishes the job. A dry run with `--force` only prints `would replace <other> (…)'s install at <path>`. The record counts even when its folder is gone. The checks run before any build when you name a pack; without one, the build comes first. Even with `--force`, ipm refuses a folder that is, or holds, the project (the one you run it in, with `-g`) or `$IPM_HOME`: `refusing to replace <path>: it holds the project` or `… it holds ipm's home`.

Afterwards it records the install (`target = "gascity"`, `path`, `name`), as for Claude Code, and prints:

```text
Import it into a city's pack.toml or city.toml:
  [imports.<name>]
  source = "<folder>"
```

#### `ipm install muse`

`ipm install muse` installs `pack` into [Muse Code](https://dev.meta.ai/docs/muse-code/extending). `pack` may be left out when the scope has only one. Like `install claude` it builds first unless the build is current, prints each `muse` command before running it, and records the install (`target = "muse"`, nothing else). Muse Code keeps one set of plugins per user, so there is no scope or folder: a project pack installed into Muse is in every project. `ipm pack install muse` is the same command. Needs `muse` on your `PATH`.

Muse Code reads the pack's plugin, `.ipm/plugins/<pack>`, as a Claude Code plugin, but it doesn't install plugin dependencies, which is how a pack carries the whole plugins you picked. So ipm installs each whole plugin itself, from its own folder: the repo at the commit in `.ipm/ipm.lock`, from your synced sources, else fetched into `$IPM_HOME/pinned`. A plugin defined in another repo (say `"source": {"source": "url", …}` in its marketplace entry) is fetched from the repo and commit that entry names. Muse checks plugins more strictly than Claude Code, so ipm doesn't install these folders as they are: it installs a Muse copy of each, `.ipm/muse/<pack>/<plugin>` (the pack's own copy is `.ipm/muse/<pack>/<pack>`), fixed where the two differ; see [Muse copies](#muse-copies). The commands it runs are `muse plugins install <copy>`, the pack first. Installing again reinstalls each from the same copy. If Muse refuses the pack, the install stops and nothing is recorded. If it still refuses a whole plugin, ipm prints `✗ <id>: …` and goes on with the others, records the install, and exits 1 with `installed <pack> (muse), but N of M whole plugins failed: <ids> — muse's output above says why`. ipm prints Muse's output except its `severity=warning` lines, mostly Claude fields Muse ignores, which it counts instead: ``N muse warning(s) hidden — `muse plugins validate <folder>` shows them``. Errors (`severity=error`) are always shown.

| Flag | Does |
| --- | --- |
| `-g`, `--global` | Install a pack from your user scope. |
| `--force` | Replace a plugin Muse holds from a folder ipm didn't install it from; see below. |
| `--update` | Re-pin every item to your current catalog and rebuild first. |
| `--dry-run` | Print the `muse` commands and the fixes, without building, fetching, writing, running or recording anything. Needs a current build: `--dry-run needs a current build — run ipm pack build first`. Can't be combined with `--update` (usage error, exit 2: `install muse: --dry-run and --update can't be used together`). |

Some whole plugins can't be installed this way; ipm skips them and prints each as a warning:

| Message | Meaning |
| --- | --- |
| `skipped <id>: its upstream entry names no commit, so ipm can't fetch a fixed copy` | The plugin's marketplace entry points at another repo without a commit (`sha`, or a 40-character `ref`). |
| `skipped <id>: its source is "<kind>", which Muse Code can't get from git` | The entry's source is not `github`, `url` or `git-subdir` (an `npm` package, say). |
| `skipped <id>: its folder has no plugin manifest (its marketplace entry defines it), which Muse Code can't install` | An inline plugin: its marketplace entry defines it, and its folder has no `.claude-plugin/plugin.json`, `.muse-plugin/plugin.json` or `.codex-plugin/plugin.json`. |

##### Muse copies

Each copy hard-links every file of the plugin except the ones ipm fixes, which it writes fresh, so the copy is cheap and the plugin in your sources or pin store is never changed. The copies are rewritten on every install, and `.ipm/.gitignore` ignores `muse/`. What ipm changes, each printed as it installs:

| Printed | What Muse refuses, and what the copy does |
| --- | --- |
| ``fixed <id> for Muse Code: `skills` in .claude-plugin/plugin.json is now a list`` | `skills`, `commands` or `agents` given as one path (`"skills": "./skills/"`), which Muse requires to be a list. |
| ``fixed <id> for Muse Code: wrapped .mcp.json in `mcpServers` `` | An MCP file whose servers sit at the top level (`{"playwright": {"command": …}}`), which Claude Code accepts and Muse doesn't. |
| `fixed <id> for Muse Code: quoted <keys> in <file>` | Frontmatter in a skill, command or agent that isn't valid YAML, such as `argument-hint: [system] [--source <path>]`. ipm quotes each top-level value that fails to parse on its own; if the block still fails, it leaves it for Muse to report. |
| `! <id>: left out MCP server "<name>" (<file>): it is http, and Muse Code runs only stdio servers` | An http or sse server. The rest of the plugin installs without it. |
| `! <id>: left out <folder>: its SKILL.md has no frontmatter` | A skill with no `name` and `description`, which Muse refuses. The rest of the plugin installs. |
| `! <id>: left out <folder>: <folder> already has the skill name "<name>"` | Two skills with one name; Muse refuses both. The skill in the default `skills/` folder wins, then the manifest's paths in order. |

ipm checks only the folders a plugin loads from: `skills/`, `commands/` and `agents/`, and the paths its manifest adds. The pack's own copy also leaves out `dependencies`, since ipm installs each whole plugin itself. A plugin with its own `.muse-plugin/plugin.json` keeps its manifest and MCP files; only its frontmatter is fixed.

##### A plugin Muse already holds

Muse refuses to install a plugin it already holds from another folder (``plugin `<name>` is already installed from a different source``), as happens the first time after an earlier `ipm install muse` that installed from `.ipm/plugins/` or the pin store. ipm asks Muse where it came from (`muse plugins inspect <name> --json`). If ipm installed it, from a folder under a `.ipm/` or ipm's home, ipm prints `replacing <name> in Muse Code: it was installed from <folder>`, runs `muse plugins remove <name>` and installs again; Muse may then ask you to review its hooks again. Otherwise it refuses that plugin with `<name> is installed in Muse Code from <folder>, which ipm didn't install — use --force to replace it`.

Muse prints its own warnings too: that fields like `author` are not imported, and that a third-party plugin's hooks need review before they run (`muse plugins approve <plugin>`). Skills are active as soon as a plugin is installed. Removing a whole plugin from a pack doesn't remove it from Muse: use `muse plugins remove <id>`.

#### `ipm install agentskills`

`ipm install agentskills` writes `pack`'s skills into a folder of skills in the [Agent Skills](https://agentskills.io/specification) format, which Muse Code and other agents read: `.agents/skills` in the project by default, or `~/.agents/skills` for a user-scope pack (`-g`). `pack` may be left out when the scope has only one. It builds first unless the build is current, writes each skill as `<folder>/<name>/` (every file of the skill's folder, copied), and records the install (`target = "agentskills"`, with `path` only when you gave `-C`). `ipm pack install agentskills` is the same command.

The skills are the ones you picked, a Copilot plugin's skills, and the skills inside each whole plugin (from the parts `.ipm/ipm.lock` records). Agents, commands, hooks and MCP servers aren't skills, so they're skipped with a warning, as is a whole plugin whose files live in another repo.

Each skill folder is named after the `name` in its `SKILL.md`, which the spec requires to match the folder. A name that isn't valid in the spec (lowercase letters, digits and single hyphens, at most 64 characters) is made valid, and the copy's `SKILL.md` gets the new name: `renamed <id> to "<name>": …`. Frontmatter that isn't valid YAML is quoted as for [Muse copies](#muse-copies). A skill whose `SKILL.md` has no frontmatter is skipped, and a skill whose name an earlier one has is skipped with the [pack build rule](#ipm-pack-build): the first one listed wins.

The folder may hold skills that aren't ipm's. ipm lists the skill folders it wrote, by pack, in `.ipm-skills.json` in that folder, and touches only those: installing again replaces the pack's skill folders and removes the ones the pack no longer has (`removed <folder>: no longer in <pack>`). A skill folder that exists and isn't listed is refused with `<folder> exists and was not written by ipm — use --force to replace it`, and one listed for another pack with `<folder> holds pack <other>'s skill — use --force to replace it`; nothing is written. With `--force` the pack takes those folders over.

| Flag | Does |
| --- | --- |
| `-C`, `--dir DIR` | Write into `DIR`, which must exist, instead of `.agents/skills`. |
| `-g`, `--global` | Install a pack from your user scope, into `~/.agents/skills` unless `-C` says otherwise. |
| `--force` | Replace skill folders ipm didn't write, or another pack's. |
| `--update` | Re-pin every item to your current catalog and rebuild first. |
| `--dry-run` | List the skill folders it would write, without writing or recording anything. Needs a current build. Can't be combined with `--update`. |

`.agents/skills` is outside `.ipm/`, so ipm doesn't add it to a `.gitignore`: commit it to give teammates the skills without ipm, or ignore it yourself.

#### Replay recorded installs

Bare `ipm install` replays every install recorded for the scope (`-g` for your user scope). With none recorded it is a usage error that names the targets. A target other than `agentskills`, `claude`, `gascity` or `muse` is a usage error. Before running anything it checks every record's target: a record of a target this ipm doesn't know is reported as `<pack> → <target> …: unknown target`, and nothing is installed. A `gascity` record whose folder is `<root>/.ipm/.gascity`, for a `<root>` folder that exists (a project, a folder you ran `ipm install gascity -g` in, or `$IPM_HOME/global`, where ipm wrote user-scope packs before), recreates that folder when it is gone. A record that fails (a stale one whose folder was deleted, say) doesn't stop the others: its error is printed as `✗ <pack> → <target> <scope or name> <path>: <error>`, and the replay ends with exit 1 and `✗ N of M recorded installs failed; if a record is stale, remove it from <file>`, where the file is `ipm.toml` for a project or `$IPM_HOME/installs.json` with `-g`, each with its path. There is no command to forget a record: delete it from that file.

## Tools

### `ipm tui`

```text
ipm tui [-g]
```

Four tabs in one screen: **Catalog** (search every artifact, see its tree, add it to a pack), **Packs** (the packs over the selected pack's items grouped by repo: create a pack, build every pack, install one, remove items, open an item in the Catalog), **Installs** (the recorded installs, reinstall or make a new one) and **Marketplace** (follow repos from the curated lists and run `ipm catalog sync`). Installs go through a form that shows the exact commands for `ipm install claude` or `ipm install gascity` before running them. Uses the search server when it is running and indexed, and keyword search over the catalog otherwise. Needs a terminal and a catalog. It opens on the tab bar: `←` `→` pick a tab, `tab` moves into its panes and on through them back to the bar, `esc` backs out a step at a time to the bar, `1`–`4` and `[` `]` switch tabs, `/` searches or filters, `?` lists every key of the tab, `q` quits. The Catalog's search box takes `repo:owner/repo` and `pack:name` among its words. Global packs and installs, listed from a project with `g`, are read-only; the TUI doesn't reload the catalog while it runs, so restart it after a sync. See [Use the TUI](../guides/tui.md) for each tab's columns and keys.

| Flag | Does |
| --- | --- |
| `-g`, `--global` | Use your user scope's packs and installs (`$IPM_HOME/global`). |

### `ipm doctor`

```text
ipm doctor
```

Checks the home and cache folders, pnpm, sources, the pin store (`pinned`: how many commits `$IPM_HOME/pinned` holds, or `none yet`), catalog, Docker, the search server and `claude`. `✓` is fine, `!` is a warning, `✗` is a problem; any problem makes it exit 1.

### `ipm uninstall`

```text
ipm uninstall [--purge] [--yes] [--force]
```

Removes the `ipm-typesense` container (when Docker is available) and the running `ipm` binary. Your data is kept, and it says where: `ipm onboard` will offer to use it or back it up. A development build (a binary in a `bin/` folder inside an `ipm` checkout) is refused without `--force`.

| Flag | Does |
| --- | --- |
| `--purge` | Also delete ipm's home and cache. You type the home path to confirm. |
| `--yes` | With `--purge`, delete without asking. Required with `--purge` when not in a terminal. |
| `--force` | Remove a development build in a git checkout too. |

### `ipm version`, `ipm help`

```text
ipm version              (or ipm --version)
ipm help [command]       (or ipm <command> --help)
```

`ipm version` prints the release `ipm` was installed from, for example `ipm 0.2.0`. A build of a checkout (`./install.sh` in a clone, or `bin/ipm`) prints `ipm dev`.

### `ipm completion`

```text
ipm completion zsh|bash|fish|powershell
```

Prints a shell completion script for commands and flags. For zsh: `ipm completion zsh > "${fpath[1]}/_ipm"`, then start a new shell; `ipm completion <shell> --help` shows the steps for each shell.

## Renamed commands

The old command names are removed. Typing one is a usage error (exit 2) that names its replacement.

| Old | New |
| --- | --- |
| `ipm source add`, `remove`, `import` | `ipm marketplace add`, `remove`, `import` |
| `ipm source list` | `ipm marketplace` (the curated list with `✓`), or `ipm marketplace --followed` (your sources) |
| `ipm stats` | `ipm marketplace stats` |
| `ipm sync [--upgrade]` | `ipm catalog sync [--upgrade]` |
| `ipm index`, `ipm load` | `ipm catalog rebuild` |
| `ipm serve [--stop]` | `ipm catalog serve [--stop]` |
| `ipm scan` | `ipm catalog scan` |
| `ipm tree`, `ipm graph` | `ipm show tree`, `ipm show graph` |
| `ipm install` (the build) | `ipm pack build` |
| `ipm deploy` | `ipm install claude` |

## Exit codes

| Code | Means |
| --- | --- |
| `0` | Success |
| `1` | Failure: a bad source, pnpm missing or failed, unsynced sources, an item not found or not pickable, validation failed, a failed `onboard` step, a `doctor` problem, or a pin `ipm outdated` lists |
| `2` | A malformed command line |

## Environment

| Variable | Does |
| --- | --- |
| `IPM_HOME` | Where your sources, the pnpm store and user-scope packs live. Must be absolute. |
| `IPM_CACHE_DIR` | Where the catalog and search data live. Must be absolute. |
| `COLUMNS` | The width `ipm search` fits its table to when stdout isn't a terminal. |
| `XDG_DATA_HOME`, `XDG_CACHE_HOME` | Honoured on every OS when the variables above are unset. |

Defaults are in [Files and paths](files.md).
