---
title: Troubleshooting
nav_order: 6
---

# Troubleshooting
{: .no_toc }

Start with `ipm doctor`: it checks everything `ipm` depends on and says what to fix. Then find your message below.
{: .fs-6 .fw-300 }

1. TOC
{:toc}

## Setup

| Message | Cause and fix |
| --- | --- |
| `ipm fetches sources with pnpm 12.16 or later …` | Neither pnpm nor `npx` is on your `PATH`. Install pnpm 12.16+ or Node. |
| `ipm needs pnpm 12.16 or later (found …)` | Your pnpm is too old and `npx` is missing. Upgrade pnpm, or install Node so `ipm` can run pnpm 12.16 through `npx`. |
| `IPM_HOME must be an absolute path` | Set `IPM_HOME` (or `IPM_CACHE_DIR`) to an absolute path, or unset it. |
| `ipm is built with Go — install it from https://go.dev/dl, then rerun this script` | `install.sh` needs Go. Install it and run the script again. |
| `! … is not on your PATH — add this line to …` | The folder `install.sh` installed into (`~/.local/bin`, or `$IPM_BIN_DIR`) isn't on your `PATH`. Add the `export PATH=…` line it prints to that file, then open a new shell. |
| `! another ipm comes first on your PATH: …` | An older `ipm` (often from `go install`, in `$(go env GOPATH)/bin`) runs instead of the one just installed. Delete it, or move `~/.local/bin` earlier in your `PATH`. `command -v ipm` shows which one runs. |
| `ipm: command not found` after `go install` | Add `$(go env GOPATH)/bin` to your `PATH`. |

## Onboard and uninstall

| Message | Cause and fix |
| --- | --- |
| `onboard: ipm data exists — pass --keep to use it or --fresh to back it up` | Not in a terminal, so it can't ask. In a script, pass `--keep` to use your data or `--fresh` to back it up first. |
| `onboard: pick sources with --lists <name> or --yes when not in a terminal` | The checklist needs a terminal. Pass `--lists "<name>"` (repeatable) or `--yes` for the pre-ticked lists, for example `ipm onboard --keep --yes`. |
| `no list named "…"; the lists are: …` | `--lists` takes a list's exact name, including capitals and punctuation. Copy one from the names it prints. |
| `! offline: using the copy of … saved earlier` | The curated list couldn't be fetched, so the copy from your last onboard is used. It may be out of date; rerun when you're online for the latest. |
| `can't read the curated list at … — pass a local copy with --list <path>` | Offline, with no cached copy. Download the list elsewhere and pass the file with `--list`. |
| `skipped N rows without a valid owner/repo` | Some `[[repos]]` tables in the curated list lack a `repo` of the form `owner/repo`, or a `list`. The rest load; fix the list if it's yours. |
| `- stats skipped: gh is not installed`, `… gh is not logged in (gh auth login)` | Onboard carries on without GitHub stats. Install or log in to `gh`, then run `ipm marketplace stats` and `ipm catalog rebuild`. |
| `! stats · … failed — carrying on; rerun: ipm marketplace stats` | Some repos' stats couldn't be fetched (often the network or GitHub's rate limit); onboard carries on, and those repos keep the stats they had. Run `ipm marketplace stats` to see why and retry, then `ipm catalog rebuild`. |
| `- search skipped: start Docker, then ipm catalog serve` | Docker isn't running. Start it and run `ipm catalog serve`, which also loads the index. |
| `✗ <step>` then `rerun: <command>` | A step failed; the output above, which is everything the step printed, says why. Fix it and run the command shown. Running `ipm onboard` again also works: sources you already follow are kept. |
| `can't back up …: … — nothing was changed` | The home or cache folder couldn't be renamed. Check its permissions; both folders are as they were. |
| `… is a development build in a git checkout — rerun with --force to remove it` | You ran `ipm uninstall` with `bin/ipm` or a binary built inside an `ipm` checkout. Uninstall the installed one by running it by path (`~/.local/bin/ipm uninstall`), or pass `--force` to delete the development build. |
| `uninstall: --purge needs --yes when not in a terminal` | It can't ask you to type the home path. Pass `--yes` if you mean it. |
| `nothing deleted` | What you typed wasn't the home path exactly. Nothing was removed; run it again. |

## Renamed commands

| Message | Cause and fix |
| --- | --- |
| `ipm sync was renamed: use ipm catalog sync` (exit 2) | The old names `source`, `stats`, `sync`, `index`, `load`, `serve`, `scan`, `tree`, `graph` and `deploy` are gone, and each says where it went: `ipm marketplace …`, `ipm marketplace stats`, `ipm catalog sync`, `ipm catalog rebuild` (for `index` and `load`), `ipm catalog serve`, `ipm catalog scan`, `ipm show tree`, `ipm show graph`, `ipm install claude`. The commands reference lists them all. |
| `ipm install` no longer builds on its own | `ipm install` now installs: `ipm install claude [pack]` builds when `.ipm/` is out of date, then installs. `ipm pack build` only builds. |
| `✗ N of M recorded installs failed; if a record is stale, remove it from …` (exit 1) | Bare `ipm install` ran every record; the `✗ <pack> → <target> …` lines above say which failed and why. When a record points at a folder that no longer exists, or an install you no longer want, delete its `[[packs.<name>.installs]]` table from `ipm.toml` (or its entry in `$IPM_HOME/installs.json` with `-g`); the message names the file. |
| `<pack> → <target> …: unknown target "…"` and `nothing was installed` | A record names a target this ipm doesn't know, perhaps written by a newer ipm. Nothing ran. Upgrade ipm, or remove the record from the file the message names. |
| `install: say claude — nothing is recorded for this scope yet` | Bare `ipm install` reinstalls what `ipm install claude` recorded earlier (in `ipm.toml`, or `$IPM_HOME/installs.json` with `-g`). Nothing is recorded yet, so name a target: `ipm install claude <pack>`. |

## Marketplace and catalog

| Message | Cause and fix |
| --- | --- |
| `pnpm failed — the catalog is unchanged` | pnpm's output above says why: often the network, or a ref that doesn't exist. Fix it and rerun `ipm catalog sync`. |
| `no sources yet — add some with ipm marketplace add owner/repo` | Add a source first. |
| `sources are not synced yet`, `… has no pinned commit in pnpm-lock.yaml`, `… is not installed` | Run `ipm catalog sync`. |
| `… is already a source` | It's followed already; `ipm marketplace --followed` shows it. |
| `- not grouped: no copy of the source packs yet — ipm onboard fetches one` | `ipm marketplace --followed` groups by the curated list, and it has no saved copy and couldn't fetch one. Your sources are all listed under `Sources`. Run it again when you are online. |
| `… and … would both install as "<alias>" — remove one first` | Two repos differ only in case or punctuation. Keep one. |
| `… is not owner/repo or a git URL` | Use `owner/repo[@ref]`, or a URL starting `https://`, `ssh://`, `file://` or `git@`. |
| `no plugin plugin:… in the catalog — run ipm catalog rebuild` | That plugin ID isn't in your catalog. Check it with `ipm search --type plugin`. |
| `gh is not logged in` | Run `gh auth login`, then `ipm marketplace stats`. |
| `- owner/repo  not found on GitHub (deleted, renamed or private), skipped` | GitHub has no public repo by that name any more, so `ipm marketplace stats` has no stats to fetch; it isn't a failure. If the repo moved, follow its new name with `ipm marketplace add` and `ipm marketplace remove` the old one; if you have access to a private repo, check `gh auth status`. |
| `ERR_PNPM_GIT_FETCHER_IO` … `Is a directory (os error 21)` | pnpm older than 12.16 fetched a private or non-GitHub repo that holds a symlink to a directory. Upgrade pnpm on your `PATH` to 12.16 or later, or remove the old one so `ipm` runs `npx -y pnpm@12.16.1`. |
| A private GitHub repo fails to fetch | pnpm clones it with your git credentials. Check that `git ls-remote https://github.com/<owner>/<repo>` works for you. |
| A non-GitHub or private source is missing files | pnpm applies npm's packing rules (`files`, `.npmignore`) to git sources that aren't public GitHub repos, and skips symlinks to directories. A known limitation: use a public GitHub mirror if there is one. |

## Search

| Message | Cause and fix |
| --- | --- |
| `! keyword search over the catalog: …` | `ipm search` couldn't use the search server, for the reason after the colon, and searched the catalog by keyword instead. The results are real; for semantic search, do what the reason says. |
| `the search server is not running — run ipm catalog serve`, `no search server set up — run ipm catalog serve` | Run `ipm catalog serve`. |
| `Docker is not running`, `ipm catalog serve runs Typesense in Docker` | Start or install Docker (or OrbStack). |
| `the search index is empty — run ipm catalog serve` | Run `ipm catalog serve`; it loads the catalog into an empty index. |
| `the search index is from an older ipm — run ipm catalog rebuild` | The index was built before this version of `ipm`. Run `ipm catalog rebuild` to rebuild it. |
| `the search server rejected the API key` | Another Typesense is using port 8108. Check `docker ps` and stop it. |
| A result you expect is missing | Run `ipm catalog sync` or `ipm catalog rebuild`; they reload the index when the search server is up, and print a hint to run `ipm catalog serve` (which loads it) when it is not. Try `--keyword` to see exact matches only. |

## Packs

| Message | Cause and fix |
| --- | --- |
| `no packs in … — create one with ipm pack new <name>` | There's no `ipm.toml` here or above, or it has no packs. Run `ipm pack new`, `cd` into the project, or add `-g`. |
| `no item … in the catalog — find IDs with ipm search` | The ID is mistyped, or its repo isn't one of your sources. `ipm marketplace add` it, then `ipm catalog sync`. |
| `… comes only with its plugin: ipm pack add …` | Hooks, MCP servers and inline commands come with their plugin. Run the command it prints. |
| `… is a repo …`, `… is a marketplace …` | Pick the items it holds; `ipm show tree <id>` lists them. |
| `pack …: skills folder … can't be read` (or `agents folder`) | A local folder the pack names in `ipm.toml` is gone or was renamed. Restore it, or drop it with the `ipm pack remove <pack> --skills <folder>` the message gives, then add the new one. |
| `--skills … is outside …: a pack's local folders must be inside the folder holding ipm.toml` | Local folders are read from the project only. Run the command from the project, or move `ipm.toml` up so the folder is inside it. |
| `… is a Gas City agent whose prompt holds template directives` | A local agent in Gas City form is built into a Claude Code agent file with its prompt unchanged, so `{{ … }}` shows as text there. `ipm install gascity` is unaffected. |
| `… can't be a pack name …` | `ipm pack new` (and the TUI) take kebab-case names only, which `claude plugin validate --strict` wants: lowercase letters, digits and single hyphens, such as `my-pack` (the message suggests one). Avoid `claude-…`, `anthropic-…` and `official`. A usage error, exit 2. |
| `pack … already exists`, `no pack …` | `ipm pack list` shows the packs in this scope. Packs in your user scope need `-g`. |

## Build

| Message | Cause and fix |
| --- | --- |
| `… is not in the catalog or ipm.lock — drop it with ipm pack remove …` | An item in `ipm.toml` is in neither, perhaps because it was deleted upstream. Remove it as shown, or run `ipm catalog sync` if it's new upstream. |
| `can't resolve … without the catalog` | An item isn't in `.ipm/ipm.lock` and your catalog can't be read. Run `ipm catalog sync`. |
| `… in ipm.lock: … — fix it, or run ipm pack build --update …` | The lock has an entry `ipm` won't trust: a path outside its repo, a commit that isn't a full SHA, or a malformed source. It was probably edited by hand or merged badly. Run `ipm pack build --update` to re-resolve it from your catalog, and review the diff. |
| `… pack name … must start with a letter or digit …` | A pack name in `ipm.toml` isn't valid, perhaps from a hand edit. Rename it in `ipm.toml`. |
| `… is pinned at two commits in ipm.lock — run ipm pack build --update` | Two items from the same repo are locked at different commits, which one build can't hold. `--update` re-pins them together; so does `ipm update`, which also reinstalls. |
| `… would be published as "…", already used by …` | A whole plugin's entry name (`<pack>-<plugin>`) clashes with a pack or another plugin. Rename a pack. |
| `<pack>: skipped <id>: the pack already has a skill named "…" (…), and the first one listed wins …` (a warning) | Two skills in the pack have the same name, often the same skill picked twice from a repo that keeps copies under `skills/` and `plugins/…/skills/`. The first one in `ipm.toml` is built. Remove the other with `ipm pack remove`, or move the one you want first. `ipm pack show` lists them. |
| `… is not pinned upstream …` (a warning) | An external plugin's marketplace entry doesn't name a commit, so Claude Code installs whatever it points at that day. Nothing to fix in `ipm`; pick a different plugin if you need it pinned. |
| `✗ pnpm failed` from `ipm pack build` or `ipm install` | pnpm couldn't fetch a pin into the pin store, `$IPM_HOME/pinned` (pnpm's output is shown above it): often the network, or a commit that no longer exists upstream. Nothing in `.ipm/` changed, and the pin store's `package.json` is left as it was. Fix the cause and rerun; `ipm pack build --update` re-pins to your catalog if the commit is gone. |
| `pnpm did not install … in …/pinned/node_modules` | pnpm ran but didn't install that pin. Rerun `ipm pack build` and read pnpm's output; if it persists, delete `$IPM_HOME/pinned` (every pin is fetched again when needed). |
| `… at … is not fetched`, `… is not installed in …` | A repo a build or `ipm install gascity` reads is missing from your home, perhaps deleted by hand. Rerun `ipm pack build`. |
| `claude plugin validate --strict failed` | Claude Code's output is shown above it. Rerun with `--no-validate` to inspect `.ipm/` yourself. |

## TUI

| Message | Cause and fix |
| --- | --- |
| `ipm tui needs a terminal` | Its output is piped or redirected. Run it directly in a terminal. |
| `no catalog — run ipm catalog sync` | Run `ipm catalog sync` to build the catalog first. |
| `server off: keyword search only …` (banner) | The search server isn't running. Results still come from the catalog by keyword; for semantic search run `ipm catalog serve`, then `ctrl+r`. |
| `search index empty — run ipm catalog serve` (banner) | The server is running with an empty index. Run `ipm catalog serve`, which loads it, then `ctrl+r`. |
| `ipm needs at least 60×15 — enlarge the terminal` | Make the terminal bigger, or use the CLI commands. |
| Letters and digits go into the search box instead of acting (`1`–`4` don't switch tabs) | A text input has focus, so every printable key types. Press `esc`, `↓` or `tab` to leave the Catalog's search box; `esc`, `enter` or `tab` leaves a filter. |
| Keys like `a`, `x` or `b` do nothing | The tab bar has focus (its tab is marked `▶`). Press `tab`, `↓` or `enter` to go into the tab's panes. |
| `no pack <name>` | The search box's `pack:<name>` names no pack of the scope. Check the name on the Packs tab, or press `p` on the Catalog to pick one. |
| `busy — wait for the current run to finish` | A build, install or sync is running in the output modal; the modal closes with `esc` when it's done. To leave sooner press `ctrl+c` twice, which abandons the run and quits. |
| `no pack to install — create one on the Packs tab (n)` | Create a pack (`n` on the Packs tab, or `p` then `n` on the Catalog) and add to it first. |
| `global pack — open ipm tui -g to change it` | A global pack or install listed from a project (`g`) is read-only there. Run `ipm tui -g` to build, install or remove from it. |
| `catalog synced — restart ipm tui to search the new items` | The TUI doesn't reload the catalog or the search index while it runs. Quit and start it again. |
| `<type> <name> comes from <pack>'s skills folder <folder> — ipm pack remove <pack> --skills <folder> drops the whole folder` (or `agents`) | `x` on the Packs tab, or `d` on the Catalog, on an item read from one of the pack's [local folders](reference/commands.md#local-folders). Such an item isn't in `ipm.toml` on its own: delete its file or folder from the project, or drop the whole folder from the pack with the command shown. |
| The Packs tab shows none of a pack's local items | One of the pack's local folders can't be read, so the TUI shows only the items picked from the catalog. `ipm pack build` names the folder; restore it or drop it with `ipm pack remove <pack> --skills <folder>` (or `--agents`). |
| The Marketplace tab shows `0` items for a followed repo | The repo isn't synced yet: press `s` on the tab, or run `ipm catalog sync`. |

## Install into Claude Code

| Message | Cause and fix |
| --- | --- |
| `ipm install claude needs claude (Claude Code) on PATH` | Install Claude Code, or put `claude` on your `PATH`. |
| `Claude Code already has a marketplace named … from …` | Another project whose folder has the same name already installed a marketplace with this name. Installing would repoint it, and its plugins, here. Rename one of the folders, or remove the other with the `claude plugin marketplace remove` command shown. |
| `… is not a folder` | The project or local folder doesn't exist. Check the path; `~` and relative paths work. |
| `install claude: name a pack — this scope has N` | Give the pack: `ipm install claude <pack>`. `ipm pack list` shows them. |
| `can't read the output of claude plugin list --json` | Your `claude` prints a format `ipm` doesn't know. Update Claude Code, or install by hand with the commands `ipm install claude --dry-run` prints. |
| `` `claude plugin …` failed `` | Claude Code's own output is shown above it. Fix what it says and install again; nothing is retried. |
| A rebuilt pack doesn't change in Claude Code | Claude Code reads a pack's local items from the project; start a new session or run `/reload-plugins`. Items from other repos change only when the lock moves them to another commit and you install again. |
| `ipm pack build` warns `left out <id> from the Claude marketplace: a Gas City agent has no Claude agent file to point at` | The marketplace points at files where they are, and a Gas City agent (a folder holding `agent.toml`) is no Claude agent file. `ipm install gascity` still writes it. To have it in Claude Code, keep a Claude agent `.md` beside it in the pack's agents folder. |
| `ipm pack build` warns `left out <paths> of <repo> from the Claude marketplace: Claude Code would also load …` | Claude Code loads everything in a plugin source's `skills/`, `agents/`, `commands/`, hooks and servers, whatever the entry lists, and the folder holding those items has more there than the pack picks. Pick the rest of that folder, or the plugin that holds it. |
| Installing a pack fails to fetch a repo | Claude Code fetches each repo a pack picks from at the locked commit, with your git credentials: a private repo needs read access (as `git ls-remote <url>` would). |
| `claude plugin validate` says a plugin name "reads as one of Anthropic's own" | Claude Code refuses those words anywhere in a plugin name. Names ipm makes for dependencies drop them; a name from an older build goes with the next `ipm pack build`. A pack named with one (`my-claude-kit`) has to be renamed: `ipm pack new` only refuses names that start with it. |

## Install into Gas City

| Message | Cause and fix |
| --- | --- |
| `<path> exists and was not written by ipm — use --force to replace it` | The folder exists, isn't empty, and its `pack.toml` doesn't start with ipm's header line. Pick another `--name` or `-C`, or add `--force` to replace it (everything in it is deleted). A folder ipm wrote itself is replaced without `--force`. |
| `<path> holds pack <other> (project)` (or `(global)`) `— use --name to pick another folder, or --force to replace it` | A recorded install of another pack, or of the same pack from the other scope, wrote that folder: often a user-scope pack (`-g`) with the same name as a project pack, both writing to `.ipm/.gascity`. Add `--name` to give one a different folder. Or add `--force` to take the folder over: ipm replaces it and removes the other pack's install record, printing `replaced <other> (…)'s install at <path>`. In the TUI the message ends `— run ipm install gascity with --name or --force to change it`, since the form has neither. |
| `pack name "<pack>" isn't a valid Gas City folder name — install it alone with --name` | `ipm install gascity` without a pack names each folder after its pack, and a Gas City folder name can't hold a `.` (only a hand-edited `ipm.toml` can name a pack so). Install that pack on its own with a folder name: `ipm install gascity <pack> --name <name>`. |
| `refusing to replace <path>: it holds the project` (or `… ipm's home`) | The pack folder would be, or contain, your project or `$IPM_HOME`; `--force` doesn't override this. Pick another `-C` or `--name`. |
| `--dry-run needs a current build — run ipm pack build first` | `--dry-run` writes nothing, so it won't build. Run `ipm pack build`, then repeat. |
| `skipped <id>: external plugin — its files live in another repo; add its skills and agents directly` | A plugin whose files are in another repo can't be written. `ipm pack add` its skills and agents, and remove the plugin. |
| `skipped <id>: its parts aren't recorded — run ipm pack build --update` | The lock was written before ipm recorded each plugin's parts. Run `ipm pack build --update`, then install again. |
| `mcp/<name>: uses ${CLAUDE_PLUGIN_ROOT}, which Gas City does not set` | The MCP server points at files inside its Claude Code plugin. The server is still written, but its path won't resolve in a city. Don't edit the generated folder (ipm rewrites it): override the server in the city, where an MCP file of the same name in the city's own `mcp/` wins, or ask the plugin's authors for a server that doesn't need the plugin path. |
| `… is not a folder` | The `-C` folder doesn't exist. Create it, or leave out `-C` to write into `.ipm/.gascity`, which ipm creates. |
| `install gascity: --name … must start with a letter or digit …` | Use letters, digits, `_` and `-`. |
| `install gascity: --name needs a pack — it names one pack folder` | Without a pack, `ipm install gascity` installs every pack, each in a folder of its own name. Name the pack to rename its folder: `ipm install gascity <pack> --name <name>`. |
| `✗ N of M packs failed` | `ipm install gascity` without a pack installed the others; the `✗ <pack>: …` lines above say why each failed. Fix those and rerun. |

## Install as Agent Skills

| Message | Cause and fix |
| --- | --- |
| `<folder> exists and was not written by ipm — use --force to replace it` | A skill folder of that name is already in the skills folder, and ipm's `.ipm-skills.json` doesn't list it. Keep yours and remove the skill from the pack, or rerun with `--force`. |
| `<folder> holds pack <other>'s skill — use --force to replace it` | Another pack installed a skill of that name there. Remove it from one pack, or `--force` to move it to this one. |
| `skipped <id>: its SKILL.md has no frontmatter, which Agent Skills requires` | The upstream skill has no `name` and `description`. Report it upstream. |
| `renamed <id> to "<name>": …` (a warning) | The skill's name isn't valid in the spec (say `Go Expert`), so its folder and the copy's `SKILL.md` use the valid form. Nothing to fix. |
| `skipped <id>: external plugin — its files live in another repo; add its skills directly` | ipm doesn't know which skills a plugin defined in another repo holds. Pick its skills directly. |

## Install into Muse Code

| Message | Cause and fix |
| --- | --- |
| `ipm install muse needs muse (Muse Code) on PATH` | Install Muse Code, or put `muse` on your `PATH`. |
| `diagnostic=duplicate-capability-id severity=error … duplicate skill capability id` | The pack was built before ipm skipped duplicate skills; with the ipm version reported as `dev` (a build of a checkout), the stamp doesn't change on upgrade. Run `ipm pack build`, then install again. |
| `N muse warning(s) hidden — …` | Muse's warnings, mostly Claude fields it ignores (`category`, `tags`, `dependencies`). Nothing is wrong; run the `muse plugins validate` command it prints to see them. |
| `` `muse plugins install <folder>` failed: … `` | Muse refused the pack's own plugin; its output is printed above, and nothing is recorded. Check the folder with `muse plugins validate <folder>`. |
| `installed <pack> (muse), but N of M whole plugins failed: …` | Muse refused those plugins for something ipm's Muse copy doesn't fix; Muse's error is printed above. The pack and the other plugins are installed and recorded. Fix the plugin upstream, or remove it from the pack. |
| `<name> is installed in Muse Code from <folder>, which ipm didn't install — use --force to replace it` | Muse holds a plugin of that name that you installed yourself. Keep it and remove the plugin from the pack, or rerun with `--force` to replace it with the pack's copy. |
| `! <id>: left out MCP server … it is http, and Muse Code runs only stdio servers` | Muse can't run remote MCP servers, so the Muse copy installs without it. Nothing to fix in ipm. |
| `! <id>: left out <folder>: its SKILL.md has no frontmatter` | Upstream skill with no `name` and `description`; the rest of the plugin installs. Report it upstream. |
| `skipped <id>: its upstream entry names no commit, so ipm can't fetch a fixed copy` | The plugin's marketplace entry points at another repo with no commit. Install it in Muse yourself, or pick its skills instead. |
| `skipped <id>: its source is "…", which Muse Code can't get from git` | The plugin comes from npm or another source ipm doesn't fetch. |
| `skipped <id>: its folder has no plugin manifest …` | An inline plugin, defined only by its marketplace entry. Pick its skills and agents instead. |
| `… is pinned at two commits by this pack's plugins — Muse Code can hold only one; drop one of them` | Two whole plugins in the pack read the same repo at different commits. Remove one from the pack, or `ipm pack build --update` to re-pin both to your catalog. |
| Muse warns that `dependencies` is unsupported, or that a dependency is not installed | Expected: Muse doesn't install plugin dependencies, so ipm installs each whole plugin itself. Muse names the pack's dependency entries (`<pack>-<plugin>`), while the plugins install under their own names. |
| A plugin's hooks don't run in Muse | Muse runs a third-party plugin's hooks only after you review them: `muse plugins approve <plugin>`. |
| A plugin removed from a pack is still in Muse | ipm doesn't remove plugins from Muse. Run `muse plugins remove <id>`. |
| `--dry-run needs a current build — run ipm pack build first` | As for Gas City: `--dry-run` won't build. Run `ipm pack build`, then repeat. |

## Claude Code

| Symptom | Cause and fix |
| --- | --- |
| `claude plugin marketplace add <folder>` is rejected | Use a path Claude Code reads as local, such as `.`, `./work` or an absolute path; a bare `work` reads as a GitHub repo. |
| `ipm pack build` says ``<project>/.claude-plugin/marketplace.json exists and was not written by ipm`` | The project already has a marketplace of its own, where ipm writes its packs' marketplace. Move that file, or keep `ipm.toml` in another folder (a subfolder works: ipm uses the nearest folder holding an `ipm.toml`). |
| Claude Code still lists the marketplace from `<project>/.ipm` | Builds before the marketplace moved to the project's root put it there. The next `ipm install claude` adds it from the root, which repoints it and the packs installed from it; or run `claude plugin marketplace add <project>` yourself. |
| A picked item doesn't appear after a rebuild | Run `/plugin marketplace update <marketplace>` in Claude Code, then reinstall the pack. |
| You want to try a build without changing your Claude config | Use a throwaway config: `CLAUDE_CONFIG_DIR=$(mktemp -d) claude …`. |
