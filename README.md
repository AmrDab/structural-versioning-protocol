# Structural Versioning Protocol (SVP)

Git records changes. Semantic versioning classifies changes. **SVP governs where a change is allowed to land.**

An SVP project is a foundation that runs on its own, plus features that attach to it through declared interfaces. Each component has its own version, lock, owners, visibility and licence. The `svp` tool checks every change against that structure, using rules the change itself cannot edit.

This repository holds the draft specification, a reference CLI written in Go, a demo application, and a compliance test suite.

> **What this version enforces.** Enforcement level 1: violations are *detected* when `svp validate` runs, locally or as a required CI check. Nothing stops a file from being edited on a developer's machine, and nothing is isolated at runtime. SVP at this level is an architectural compliance check, not a security boundary. Repository administrators remain trusted.

## The model

| | Analogy | In SVP |
|---|---|---|
| Foundation | the plate | runs with no features installed; publishes interfaces |
| Feature | the food | attaches through those interfaces; can be added or removed without touching the plate |
| Patch | the condiments | a targeted fix inside one component |

Structure is separate from compatibility. Each component keeps an ordinary semantic version; SVP adds the rules about who may change what.

## Quick start

Requires Go 1.27+ and git. The demo also needs Node 24+.

```
go build -o svp ./cmd/svp
cd examples/demo-app
../../svp status
../../svp validate
../../svp graph
```

`svp validate` on the untouched demo reports `PASS-WITH-UNKNOWNS`: the foundation loads features through a computed `import()`, which static analysis cannot follow, and SVP says so instead of staying silent.

## Walkthrough 1: add a fourth feature without touching anything else

Copy the demo somewhere and make it a repository:

```
cp -r examples/demo-app /tmp/demo && cd /tmp/demo
git init -b main && git add -A && git commit -m baseline
```

Add a feature. No actor is given, so this is what an anonymous contributor or an AI agent can do:

```
svp feature add quotes --visibility public --license MIT
```

Write `features/quotes/src/index.ts`:

```ts
import type { Feature } from "../../../core/interfaces/feature.ts";

const feature: Feature = {
  id: "quotes",
  register(api) {
    api.command("quote", () => "Simplicity is prerequisite for reliability.");
  },
};

export default feature;
```

```
svp validate                          # passes; changed components: quotes
node core/runtime/main.ts quote       # the foundation found it without being edited
```

## Walkthrough 2: an unauthorised change is rejected

```
echo "// tweak" >> core/runtime/main.ts
svp validate --actor alice
```

```
SVP 0.1.0  status: FAIL
Violations (1)
  [lock.read-only] core/runtime/main.ts: component "core" is read-only; actor "alice" holds no active grant (owners need one too)
```

Editing `svp.yaml` in the same change to unlock `core` does not help: locks are read from the base, not from the change.

To change a locked component, a protocol owner first merges a dated grant:

```
svp unlock core --to dave --expires 2026-12-31 --reason "add a storage method"
```

The lock mode stays as it was. The grant ends on its own after the expiry date.

## Walkthrough 3: selective component openness

Each component is opened or kept private on its own. In the demo the foundation and `notes` are private and proprietary; `greeting` (MIT) and `clock` (Apache-2.0) are public.

```
svp export --out ../demo-public
```

The export holds every public component, the *published interfaces* of private ones, and a manifest rewritten as a public view. Foundation source, private features, their owners, locks and grants are not in it, and all manifest comments are removed.

```
cd ../demo-public
node --test                 # public feature tests pass with no foundation source
git init -b main && git add -A && git commit -m "public tree"
svp validate                # contributors validate their work the same way
```

`svp validate` proves the public surface stands alone:

- a public component may reach a private one only through its published interfaces
- a published interface may not import private internals
- a public component must declare a licence and carry a `LICENSE` file
- changing visibility or licence is a protocol-owner decision

Three things to be clear about:

1. **`visibility: private` hides nothing by itself.** A private directory inside a public repository is public. Privacy comes from publishing the *export* instead of the full tree.
2. **An application with a proprietary foundation is not open-source software as a whole**, even when its public components genuinely are.
3. **Not yet built:** hosting the public tree, syncing community contributions back into the private one, distributing a compiled foundation, and licence compatibility analysis.

## Commands

| Command | Purpose |
|---|---|
| `svp init` | write a starter `svp.yaml` |
| `svp validate [--base <ref>] [--actor <id>] [--strict]` | run every check |
| `svp status` | components, versions, locks, visibility, active grants |
| `svp diff [--base <ref>]` | changed files grouped by owning component |
| `svp graph [--format text\|mermaid]` | dependency graph |
| `svp lock <id> [--mode ...]` | set a lock mode |
| `svp unlock <id> --to --expires --reason` | write a dated grant |
| `svp feature add <id> [--visibility] [--license]` | register a feature |
| `svp feature remove <id>` | check nothing depends on it, then delete and unregister |
| `svp version bump <id\|project> <major\|minor\|patch>` | change one version, one line |
| `svp export --out <dir>` | write the public surface |

Every command accepts `--root <dir>` and `--json`. Exit codes: `0` pass, `1` violations, `2` usage or configuration error.

## Using it in CI

[`.github/workflows/svp-validate.yml`](.github/workflows/svp-validate.yml) runs on `pull_request_target`, builds `svp` from the base branch, checks out the pull request as data, and validates it against the base branch's policy with the pull request author as the actor. A pull request therefore cannot change the workflow, the tool or the rules that judge it.

If the base branch has no `svp.yaml` yet, validation stops with an error rather than passing; the one pull request that adopts SVP is validated with `--first-adoption`.

To make it binding, mark the `SVP / validate` check as required in the repository's branch protection or ruleset. Until that is done the check is advisory.

## What is checked

See [SPECIFICATION.md](SPECIFICATION.md) for the rules and their identifiers. In short:

- **Locks and ownership:** who may modify each component's files
- **Manifest changes:** version bumps, feature addition and removal, and everything else (protocol owners only)
- **Paths:** protected paths, unowned paths, symbolic links, submodules, names that collide by letter case
- **Dependencies** (TypeScript and JavaScript): interface boundaries, undeclared dependencies, foundation independence, cycles
- **Compatibility:** each feature's supported foundation range
- **Openness:** the rules in walkthrough 3

## Known limits

- TypeScript/JavaScript only. Files in other programming languages are reported as unknown, never passed silently.
- Imports are found by a lexer, not a full parser. Whatever it cannot classify is reported as an unknown, so a dependency can be hidden behind an unknown but not behind a pass. Use `--strict` in CI when that matters.
- TypeScript path aliases and bare package names are treated as external packages and are not judged.
- The `permissions` and `resources` manifest blocks are accepted and not enforced.
- No `svp.lock`, sandboxing, runtime isolation or agent-facing API yet.
- Shared resources (a database, the network) let components affect each other in ways no static check sees.

## Repository layout

```
cmd/svp/            the CLI
internal/           manifest, git access, policy, dependency analysis, validate, export
schemas/            JSON Schema for svp.yaml
examples/demo-app/  the governed demo
compliance-tests/   one test per guarantee
docs/               design and plan
```

## Licence

Apache-2.0. See [LICENSE](LICENSE).
