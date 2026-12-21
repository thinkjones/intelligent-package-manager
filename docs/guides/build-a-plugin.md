---
title: Build your own plugin
parent: Guides
nav_order: 4
---

# Build your own plugin
{: .no_toc }

Pick items from several repos into a pack, build it into a Claude Code plugin, and install it.
{: .fs-6 .fw-300 }

1. TOC
{:toc}

This walkthrough builds `csharp-sdlc`, a C# pack with a skill, an agent and a command from `wshobson/agents`, plus the whole Stripe plugin from `anthropics/claude-plugins-official`. To follow it exactly, add those sources first:

```bash
ipm marketplace add wshobson/agents anthropics/claude-plugins-official
ipm catalog sync
```

## 1. Find the items

```bash
ipm search c# --type skill --type agent
ipm search accessibility --type command
ipm search stripe --type plugin
```

Each hit's ID is on the line under it. Check one with `ipm show`:

```bash
ipm show 'agent:wshobson/agents:plugins/jvm-languages/agents/csharp-pro.md'
```

## 2. Create a pack and add items

Run these in your project. `ipm pack new` creates `ipm.toml` in the current folder, unless a folder above already has one, in which case that folder is the project.

```bash
ipm pack new csharp-sdlc --description "C# development lifecycle"
ipm pack add csharp-sdlc \
  skill:wshobson/agents:plugins/dotnet-contribution/skills/dotnet-backend-patterns \
  agent:wshobson/agents:plugins/jvm-languages/agents/csharp-pro.md \
  command:wshobson/agents:plugins/accessibility-compliance/commands/accessibility-audit.md \
  'plugin:anthropics/claude-plugins-official#stripe'
ipm pack show csharp-sdlc
```

`ipm pack show` lists each item's type, name, repo, stars and ID. `ipm.toml` now holds:

```toml
[packs.csharp-sdlc]
description = "C# development lifecycle"
items = [
  "skill:wshobson/agents:plugins/dotnet-contribution/skills/dotnet-backend-patterns",
  "agent:wshobson/agents:plugins/jvm-languages/agents/csharp-pro.md",
  "command:wshobson/agents:plugins/accessibility-compliance/commands/accessibility-audit.md",
  "plugin:anthropics/claude-plugins-official#stripe",
]
```

`ipm pack add` checks every ID before writing anything: if one is wrong, nothing is added.

A pack can also take agents and skills you keep in the project itself, with no repo to follow: `ipm pack add csharp-sdlc --skills path/to/skills --agents path/to/agents`, or `ipm pack new <name> --source-folder <folder>` for a folder that holds `agents/` and `skills/`. The pack keeps the folders, and each build reads what is in them. See [local folders](../reference/commands.md#local-folders).

### What you can pick

| Pick | Becomes |
| --- | --- |
| A skill, an agent, or a command in its own file | A file in your pack's plugin, loading as `<pack>:<name>` |
| A Copilot plugin | Its skills, placed in your pack's plugin |
| A whole plugin (local, inline or external) | A dependency of your pack, keeping its own name, hooks and MCP servers |
| A hook, an MCP server or an inline command | Refused: they come only with their plugin, and `ipm pack add` prints the command that adds it |
| A repo or a marketplace | Refused: pick what it holds (`ipm show tree <id>` lists it) |

### Pack names

Pack names are kebab-case: lowercase letters, digits and single hyphens, such as `csharp-sdlc`, which `claude plugin validate --strict` wants of a plugin name; `ipm pack new` suggests the kebab form of a name it refuses. Names Claude Code reserves for Anthropic (`claude-…`, `anthropic-…`, and `official` next to claude or anthropic) are refused.

## 3. Build it

```bash
ipm pack build
```

```text
✓ csharp-sdlc: 3 item(s), 1 plugin dependency(ies)
validate: ok

Install in Claude Code: ipm install claude
Or wire it yourself:
  claude plugin marketplace add /path/to/project
```

`ipm pack build`:

1. resolves every item to a repo, path and commit;
2. finds each repo at its commit in your home: your synced source when it is at that commit (no download), else the shared pin store `$IPM_HOME/pinned`, which pnpm fills (with `--ignore-scripts`) the first time any project needs that commit;
3. places the picked files in `.ipm/plugins/csharp-sdlc/` (skills in `skills/`, agents in `agents/`, commands in `commands/`) with a `plugin.json` recording where each came from;
4. writes the marketplace `.claude-plugin/marketplace.json` at the project's root, named `<project folder>-ipm`, listing `csharp-sdlc`, an entry for each repo it picks from (pinned to the locked commit, pointing at the picked files where they are) and its dependency `csharp-sdlc-stripe`. It never points into `.ipm/`: commit it and the repo is a marketplace anyone can add, ipm or not; see [Share packs with a team](teams.md). A `.claude-plugin/marketplace.json` already there that ipm didn't write stops the build;
5. records every pin in `.ipm/ipm.lock`;
6. runs `claude plugin validate --strict` on the marketplace;
7. writes `.ipm/build.stamp` last: a hash of the packs, the lock and the ipm version, which lets `ipm install` skip a build that is already current.

Validation is skipped, with a note, when `claude` isn't on your `PATH`, or with `--no-validate`. If anything fails, your previous build and lock are left as they were.

If an external plugin's upstream entry isn't pinned to a commit, `ipm pack build` warns you: Claude Code will install whatever that entry points at on the day it installs.

## 4. Install it in Claude Code

```bash
ipm install claude csharp-sdlc
```

`ipm install claude` builds the pack first when `.ipm/` is out of date (it prints `build is current` when it isn't), then installs it into Claude Code for this project; `--scope user` installs it for every project, `--scope local` for just you in this folder, and `--path DIR` picks another folder. `--dry-run` prints the `claude` commands without running them, and `--update` re-pins every item before building. The install is recorded in `ipm.toml` (`[[packs.csharp-sdlc.installs]]`), so a bare `ipm install` later reinstalls every recorded install. To wire it yourself instead:

```bash
claude plugin marketplace add .
```

Then, in Claude Code:

```text
/plugin install csharp-sdlc@<project folder>-ipm
```

Claude Code installs `csharp-sdlc-stripe` with it. Your picks load under the pack's name: the skill and the command (commands show as skills) as `csharp-sdlc:<name>`, alongside the `csharp-pro` agent. The Stripe plugin keeps its own namespace.

{: .note }
Adding a marketplace changes your Claude Code configuration. To try a build first, use a throwaway config: `export CLAUDE_CONFIG_DIR=$(mktemp -d)` before running `claude`.

## Install into Gas City

The same pack can become a [Gas City](https://github.com/gastownhall/gascity) pack folder:

```bash
ipm install gascity csharp-sdlc
```

```text
Import it into a city's pack.toml or city.toml:
  [imports.csharp-sdlc]
  source = "/Users/you/work/.ipm/.gascity/csharp-sdlc"
```

It builds first unless the build is current, then writes `.ipm/.gascity/csharp-sdlc/` in the project with your skills, agents and MCP servers in Gas City's layout. To write it somewhere else, name an existing folder with `-C`: `ipm install gascity csharp-sdlc -C ~/cities/dev` writes `~/cities/dev/csharp-sdlc/`. Leave out the pack to write every pack of the project, each in its own folder; `-g` writes your user-scope packs into the project's `.ipm/.gascity` the same way. Paste the `[imports]` table into the city's `pack.toml` or `city.toml`: ipm never edits a city. Gas City has no slash commands or hooks, so commands, hooks and plugins whose files live in another repo are skipped with a `skipped …` warning; agent and MCP settings Gas City has no equivalent for are dropped with a warning. `--dry-run` lists the files without writing. Rerun `ipm install gascity` (or a bare `ipm install`) after changing the pack: it replaces its own folder completely. See [the commands reference](../reference/commands.md#ipm-install-gascity) for every message.

## Install as Agent Skills

[Agent Skills](https://agentskills.io/specification) is a folder of skills that Muse Code and other agents read. To put a pack's skills there:

```bash
ipm install agentskills csharp-sdlc
```

It writes each skill into `.agents/skills/<name>/` in the project (`~/.agents/skills` with `-g`, or `-C <folder>`), including the skills inside whole plugins you picked; agents, commands, hooks and MCP servers are skipped with a warning. A skill's folder is named after its `SKILL.md` name, made valid in the spec when it isn't. ipm only touches the skill folders it wrote (it lists them in `.ipm-skills.json`), so the folder can hold your own skills too; installing again removes skills the pack no longer has. See [the commands reference](../reference/commands.md#ipm-install-agentskills).

## Install into Muse Code

[Muse Code](https://dev.meta.ai/docs/muse-code/extending) reads Claude Code plugins, so the same pack installs there too:

```bash
ipm install muse csharp-sdlc
```

It builds first unless the build is current, then runs `muse plugins install` on the pack and on each whole plugin you picked. Muse doesn't install a plugin's dependencies, so ipm installs the whole plugins itself, from the repo at its locked commit (fetched into `$IPM_HOME/pinned` when your sources aren't at it). Muse checks plugins more strictly than Claude Code, so ipm installs a copy of each under `.ipm/muse/`, fixed where they differ: a `skills` path made a list, MCP servers wrapped in `mcpServers`, frontmatter quoted. It prints every change, and leaves out what Muse can't run, such as http MCP servers. Muse keeps one set of plugins per user, so the pack is in every project. A plugin ipm can't fetch at a fixed commit is skipped with a `skipped …` warning. `--dry-run` prints the commands without running them. See [the commands reference](../reference/commands.md#ipm-install-muse).

{: .note }
Installing changes your Muse Code configuration. To try it first, point `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME` and `XDG_CACHE_HOME` at an empty temporary folder.

## Change a pack

```bash
ipm pack add csharp-sdlc '<another id>'
ipm pack remove csharp-sdlc 'plugin:anthropics/claude-plugins-official#stripe'
ipm pack build
```

Rerun `ipm pack build` after every change. Items you remove leave no files behind, and building twice gives identical output. In Claude Code, run `/plugin marketplace update <project folder>-ipm` to pick up the new build.

`ipm pack list` lists every pack in the scope with its item count and description.

## Keep it current

`ipm pack build` keeps every item at the commit in `.ipm/ipm.lock`, so your plugin doesn't change when your sources do. To move forward:

```bash
ipm catalog sync --upgrade   # move your sources to their latest commits
ipm outdated                 # list the items whose pin differs from your catalog
ipm update                   # re-pin them, rebuild and reinstall where recorded
```

`ipm update csharp-sdlc` re-pins only that pack's repos. `ipm pack build --update` re-pins everything without reinstalling.

## Don't edit the built files

Files in `.ipm/plugins/` are hard links to the repos in your home (`$IPM_HOME/sources` or `$IPM_HOME/pinned`): editing one changes that copy too, and every other project built from it, and the next `ipm pack build` rebuilds the folder anyway. To change an item, change it upstream, or fork it into a repo of your own, add that as a source and pick from it.

## Packs for every project

Add `-g` to any `ipm pack` command or to `ipm pack build` to use your user scope, `$IPM_HOME/global`, instead of a project:

```bash
ipm pack new everyday -g
ipm pack add everyday '<id>' -g
ipm pack build -g
ipm install claude everyday -g      # user scope; recorded in $IPM_HOME/installs.json
```

Its marketplace is called `ipm-global`. To wire it yourself instead: `claude plugin marketplace add ~/Library/ipm/global` (macOS; `~/.local/share/ipm/global` on Linux).
