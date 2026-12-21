---
title: Share packs with a team
parent: Guides
nav_order: 5
---

# Share packs with a team
{: .no_toc }

Commit a pack so everyone on the project builds the same plugin, at the same commits.
{: .fs-6 .fw-300 }

1. TOC
{:toc}

## What to commit

| File | Commit? | Why |
| --- | --- | --- |
| `ipm.toml` | Yes | The packs, the items in them and where each pack is installed (`[[packs.<name>.installs]]`) |
| `.ipm/ipm.lock` | Yes | Every item resolved to a repo, path and commit |
| `.claude-plugin/marketplace.json` | Yes | The marketplace Claude Code reads, at the project's root so the repo itself is a marketplace; it points at files where they are, never into `.ipm/` |
| `.ipm/.gitignore` | Yes | Keeps the next four rows out |
| `.ipm/build.stamp` | No | A hash of the packs, the lock and the ipm version that describes your build; it changes with the ipm version, so each teammate keeps their own |
| `.ipm/plugins/` | No | The built plugins Muse Code installs from; Claude Code doesn't need them |
| `.ipm/.gascity/` | No | Gas City pack folders written by `ipm install gascity`; a bare `ipm install` writes them again from the records in `ipm.toml` |
| `.ipm/muse/` | No | Muse copies written by `ipm install muse` |

`ipm pack build` writes `.ipm/.gitignore` for you. Older versions of ipm also wrote `.ipm/package.json`, `.ipm/pnpm-lock.yaml`, `.ipm/.pnpmfile.cjs` and `.ipm/node_modules/`, and put the marketplace in `.ipm/.claude-plugin/`; `ipm pack build` now removes the old files, so commit their removal along with the new marketplace. If you committed `.ipm/plugins/` while an ipm build listed packs there, remove it from git: `git rm -r --cached .ipm/plugins`.

Nothing of anyone else's is copied into the repo: the marketplace points at each picked item's own repo, pinned to the locked commit, and at your local skills where they are.

## What a teammate does

```bash
git pull
ipm install claude my-pack
```

Or, to build without installing, `ipm pack build`; a bare `ipm install` replays the installs recorded in `ipm.toml`.

### Without ipm

Because the marketplace is committed and points at files in place, the repo is a Claude Code marketplace by itself. Anyone can install a pack with Claude Code alone:

```bash
claude plugin marketplace add owner/repo     # or the path of a clone
```

then, in Claude Code, `/plugin install my-pack@<project folder>-ipm`. They get the pack's local skills and agents from the repo, and everything else from its own repo at the pinned commit, fetched with their git credentials, so they need read access to any private repo a pack picks from.

They need `ipm`, but not your sources or your catalog: `ipm pack build` builds from `ipm.toml` and `.ipm/ipm.lock` alone, so they get the same items at exactly the commits in the lock. Repos come from their own home: their synced sources when they are at the locked commits, else `$IPM_HOME/pinned`, which needs pnpm 12.16+ (or Node) the first time a commit is fetched.

{: .note }
Two things in the build come from the person running it: the plugin and marketplace owner (their `git config user.name`) and the marketplace name (`<project folder>-ipm`). A teammate's build can therefore show a small diff in `.claude-plugin/marketplace.json`. Cloning into a folder with the same name keeps the `/plugin install` command the same for everyone.

## Changing the pack

Whoever changes the pack runs `ipm pack add` or `remove`, then `ipm pack build`, and commits the files above together. New items are resolved from that person's catalog, so they need the item's repo among their sources.

To move every item to newer commits, one person runs:

```bash
ipm catalog sync --upgrade
ipm update
```

and commits the new lock. `ipm outdated` exits 1 while any pin differs from the catalog, so a scheduled job can say when a bump is due. Review the diff of `.ipm/ipm.lock` like any dependency bump: it shows each item's old and new commit.

## Trust

`ipm.toml` and `.ipm/ipm.lock` come from whoever committed them, so `ipm pack build` treats them as untrusted:

- pack names must be plain names, so a pack can't write outside `.ipm/plugins/`;
- every item path must stay inside its repo, symlinks included;
- commits must be full 40-character SHAs;
- nothing upstream is executed: pnpm always runs with `--ignore-scripts`.

What the items *say* is another matter. A skill or agent is instructions for Claude, and a whole plugin can bring hooks and MCP servers that run on your machine. Review new items and lock bumps as you would any third-party code.
