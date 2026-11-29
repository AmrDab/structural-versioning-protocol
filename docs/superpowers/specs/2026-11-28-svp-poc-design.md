# SVP proof of concept: design

Date: 2026-11-28
Status: approved by the owner on 2026-11-28, with selective component openness added at their request
Source: "Structural Versioning Protocol, Technical Proposal and Development Specification, Draft 0.1.0" (the proposal). Section numbers below refer to it.

## 1. Intent

The proposal describes a protocol that governs *where* a change is allowed to land: a foundation that runs alone, features that attach through declared interfaces, and locks that are enforced outside the contributor or AI agent making the change.

This project is the proposal's section 25 assignment: a working proof of concept that shows the idea is technically viable before anything larger is attempted. It delivers Level 1 enforcement only (section 13): violations are detected at validation and merge time, not prevented while someone is typing.

## 2. Goals, non-goals, anti-goals

**Goals**

- An `svp` command-line tool, written in Go, that validates a git change against a manifest.
- A JSON Schema for `svp.yaml`.
- A demo application: one foundation, three features, and a fourth feature added later without touching the rest.
- Dependency analysis for TypeScript/JavaScript.
- One automated compliance test per row of the section 20 table.
- GitHub Actions workflows that run the check using policy and tooling from the protected branch.
- A short `SPECIFICATION.md` stating the rules this tool actually enforces.
- **Selective component openness** as a first-class capability: each component declares its visibility and licence, the validator proves that public components stand on public interfaces alone, and `svp export` produces the publishable tree. See section 8.

**Non-goals** (later phases of the proposal's roadmap)

- Development isolation and runtime isolation (Levels 2 and 3), `svp run`, sandboxes.
- MCP server or other agent-facing API.
- `svp scan`, `svp impact`, `svp doctor`.
- `svp.lock` (resolved versions and artifact hashes) and the "immutable artifact" lock mode.
- Per-feature `feature.yaml` files. `svp.yaml` is the single source of truth, so two files can never disagree. *(My call.)*
- Enforcing the `permissions` and `resources` manifest blocks. They are accepted by the schema and ignored, and `svp status` says so.
- Language adapters other than TypeScript/JavaScript.
- Governing the SVP repository itself with SVP. Only the demo application is governed.
- For openness: repository access control, distributing a compiled foundation, licence compatibility analysis, and syncing community contributions from a public tree back into the private one. The proof of concept produces and verifies the public tree; hosting and syncing it are later work.
- Publishing to GitHub. The workflows are written and tested locally; creating a public repository and opening demo pull requests is a separate step that needs the owner's go-ahead.

**Anti-goals**

- Claiming more than is enforced. The README, `svp status` and every report state "enforcement level 1: detection at validation time; local writes are not prevented; not a security boundary". This is required by sections 13, 16 and 20.
- Silently passing what cannot be analysed. Anything the analyzer cannot resolve is reported as `unknown`.
- Suggesting that `visibility: private` hides anything. A private directory inside a public repository is public. Privacy comes only from publishing the exported tree instead of the full one, and the documentation says so. It also says that an application with a proprietary foundation is not open-source software as a whole, even when its public components genuinely are.

## 3. Constraints

- Windows 11 development machine, Go 1.27, Node 24, git 2.53. Must also build and pass on Linux (CI).
- The CLI is a single static binary with no cgo. This rules out Tree-sitter bindings for now.
- The demo application has zero npm dependencies. Node 24 runs TypeScript files directly, and tests use `node --test`.

## 4. Approaches considered

| | Approach | Trade-off |
|---|---|---|
| A | **Go CLI (chosen)** | Matches the proposal, single binary, trivial cross-compilation, quick to write. Weaker fit for a future WebAssembly runtime layer. |
| B | Rust CLI | Best fit for the Phase 5 runtime work and native Tree-sitter. Heavier install on Windows and slower to write for what is mostly YAML, git and graph checks. |
| C | TypeScript CLI on Node | Could start immediately and shares a language with the demo. Users would need Node to run the tool. |

The owner chose A. The proposal expects other implementations of the protocol, so a later rewrite is allowed by design.

Within A, two further choices, both my calls:

- **Import scanning by a hand-written lexer** rather than Tree-sitter (cgo) or shelling out to the TypeScript compiler (adds a Node dependency to the tool). The lexer skips comments and strings and extracts module specifiers. It is less precise than a real parser, and what it cannot resolve becomes `unknown`.
- **Authorisation by a trusted actor identity plus policy read from the base ref**, rather than signatures or a server. See section 7.

## 5. Repository layout

```
SVP/
├── README.md
├── SPECIFICATION.md
├── LICENSE                      Apache-2.0 (my call; the proposal allows Apache-2.0 or MIT)
├── go.mod                       module github.com/AmrDab/structural-versioning-protocol (my call)
├── cmd/svp/                     CLI entry point
├── internal/
│   ├── manifest/                load, schema-validate, structural checks, edit in place
│   ├── gitx/                    git plumbing: changed files, file contents at a ref
│   ├── policy/                  ownership, locks, grants, manifest-diff classification
│   ├── deps/                    component graph, cycles, adapter interface
│   │   └── tsjs/                TypeScript/JavaScript adapter
│   ├── report/                  report model, text and JSON rendering
│   └── validate/                orchestrates the checks
├── schemas/svp.schema.json      embedded into the binary
├── examples/demo-app/           the governed demo (section 9)
├── compliance-tests/            section 20 scenarios (section 12)
├── .github/workflows/
└── docs/
```

## 6. Manifest (`svp.yaml`)

The shape follows section 7 of the proposal, with these additions and decisions.

```yaml
svp: "0.1.0"

project:
  name: demo-app
  version: "1.0.0"

protocol:
  owners: [alice]                # may change the manifest and protected paths
  protected: ["README.md"]       # extra paths, relative to the root, only protocol owners may change; svp.yaml is always protected
  public_paths: ["README.md"]    # unowned files included in `svp export`

foundation:
  id: core
  version: "1.0.0"
  path: core
  lock: read-only
  owners: [alice]
  visibility: private            # public | private
  license: proprietary           # SPDX identifier, or "proprietary"
  interfaces: [core/interfaces]  # the only foundation paths features may import; always part of the public surface

features:
  greeting:
    version: "1.0.0"
    path: features/greeting
    foundation_compatibility: ">=1.0.0 <2.0.0"
    lock: unlocked
    owners: [bob]
    visibility: public
    license: MIT
    interfaces: []               # paths other features may import, if they declare the dependency
    depends_on: []               # ids of other features

grants: []                       # see section 7

policies:
  foundation_independence: required
  circular_dependencies: prohibited
  undeclared_dependencies: prohibited
  cross_component_writes: prohibited
  feature_removability: required
  unauthorized_manifest_changes: prohibited
  feature_addition: open         # open | owner-approval
  unowned_paths: prohibited      # allowed | prohibited
```

- `lock` is one of `unlocked`, `read-only`, `approval-required`. The proposal's `locked: true|false` is accepted as an alias for `read-only`|`unlocked`.
- The `policies` keys from the proposal are accepted; in this version the first six are always enforced and any value other than the one shown is a schema error. Only `feature_addition` and `unowned_paths` are real switches.
- Paths are relative to the manifest's directory, use forward slashes, and are rejected if absolute, containing `..`, empty, or overlapping another component's path.
- Component ids match `^[a-z][a-z0-9-]*$`.
- Each feature may carry the proposal's `permissions` and `resources` blocks, and the foundation may carry `depends_on` (which must be empty). `permissions` and `resources` are free-form objects. Every other unknown key, at any level, is a schema error.
- Actor names in the demo manifest are fictional (`alice`, `bob`), and the compliance tests use them. The README says to replace them with real logins when the demo is published. *(My call.)*
- `visibility` defaults to `private` and `license` to `proprietary`, so nothing becomes public by omission.
- An optional top-level `view: public` marks a manifest produced by `svp export` (section 8). It is never written by hand.

### Governed tree

The governed tree is the directory holding `svp.yaml` (the root) and everything under it. Changed paths outside the root are ignored and counted in the report as `outside_root`. Globs in `protocol.protected` are relative to the root and cannot reach outside it. Files ignored by git are not part of any change. In the demo the root is `examples/demo-app`, so the tool's own source and the repository's workflows are not governed; the workflows are protected by the `pull_request_target` design in section 13 instead.

## 7. Authorisation model

Level 1 cannot stop a write. It can refuse to call a change compliant. Two inputs decide that, and neither comes from the change under review:

1. **Policy from the base ref.** Locks, owners, grants and policies are read from the manifest as it exists at the base ref (the protected branch in CI). Editing `svp.yaml` in the same change does not alter the rules that change is judged by.
2. **Actor.** An opaque identity string passed as `--actor` (or `SVP_ACTOR`). In CI it is the pull request author's login, supplied by the platform. With no actor, only rules open to everyone can pass.

Who may modify a component's files:

| Lock mode | Allowed |
|---|---|
| `unlocked` | anyone |
| `approval-required` | the component's owners, or an actor holding an unexpired grant |
| `read-only` | only an actor holding an unexpired grant, owners included |

**Grants** implement section 10.2's controlled unlocking. A grant is a manifest entry:

```yaml
grants:
  - component: core
    to: bob
    expires: "2026-12-31"
    reason: "Add storage interface for notes"
```

A grant must be merged by a protocol owner before the change that relies on it. It expires by date (the last valid day is the `expires` date, UTC), so the original protection returns without anyone remembering to restore it. `svp unlock` writes a grant; it never changes the lock mode.

**Manifest changes** are classified by comparing two manifests structurally: the one at the merge base (where the branch started) and the one at head. This is deliberately not the tip of the base ref, so a branch that is merely behind does not appear to have removed what was merged since. Authorisation (locks, owners, grants, policies) still comes from the tip of the base ref. Without `--base`, both are `HEAD`.

| Change | Allowed for |
|---|---|
| Version field of one component | anyone allowed to modify that component |
| Adding a new feature entry, nothing else altered | anyone when `feature_addition: open`; protocol owners otherwise |
| Removing a feature entry together with all its files | protocol owners; also the feature's owners unless it is `read-only` |
| Anything else (locks, owners, grants, policies, paths, interfaces, foundation fields other than version) | protocol owners only |

A newly added feature's files are judged by the head manifest's entry for it, since no base entry exists. A new feature may not be added with a path that contains existing tracked files.

**When the two tables meet.** An authorised whole-feature removal covers deleting that feature's files, whatever its lock mode; this is the only case where manifest authority extends to component files. Every other manifest change, including moving a component's `path` or adding an interface path, authorises the manifest edit only. The file changes that go with it are still judged file by file under the lock table, against both the old and the new owner of each path, so a protocol owner needs a grant to move or extend a `read-only` component.

**Other paths.** `svp.yaml` and `protocol.protected` globs need a protocol owner. Any other changed path inside the root that no component owns is allowed for protocol owners, and for everyone else fails when `unowned_paths: prohibited`.

**Path tricks.** A changed entry that is a symbolic link (git mode 120000) inside the governed tree is a violation. Renames are treated as a delete plus an add, so both ends are checked.

## 8. Selective component openness

Because the foundation and features are already separated by declared interfaces, each component can be opened or kept private on its own. The owner's model: a private, proprietary foundation exposing public, versioned interfaces; features individually public (each under its own licence, community patches welcome) or private.

Who may contribute to a component is already expressed by its lock mode and owners (section 7): a public, `unlocked` feature accepts patches from anyone; a public, `approval-required` one from its maintainers. Visibility and licence add *who can see it* and *on what terms*.

**The public surface** is every public component in full, plus the interface paths of every private component. Interface paths are the SDK: they are published even when the component behind them is not.

**Rules enforced by `svp validate`**

| Rule | Meaning |
|---|---|
| `openness.interface-self-contained` | A file under a private component's interface paths may import only other interface files of that component, or externals. Otherwise the published SDK would need source that is withheld. |
| `openness.public-depends-on-private` | A public component may reach a private component only through its interface paths. (The general interface-boundary rule already forbids this for every component; it is reported under this rule when the importer is public, because the consequence is a leak or a broken public build.) |
| `openness.license-required` | A public component must declare an SPDX licence identifier other than `proprietary`, and contain a `LICENSE` file at its root. |
| `openness.visibility-change` | Changing a component's `visibility` or `license` is a protocol-owner manifest change. Private to public is additionally flagged with a warning that history may contain private material. |

**`svp export --out <dir>`** writes the public surface to an empty directory:

- all tracked files of public components
- the interface paths of private components
- unowned files matching `protocol.public_paths` globs (for example a public README); no other unowned file is exported
- a rewritten `svp.yaml` with `view: public`, in which each private component keeps only `id`/key, `version`, `visibility`, `license`, `path`, `interfaces` and (for features) `foundation_compatibility`; owners, locks and grants of private components are removed, and private features with no interfaces are dropped entirely

It exports from `HEAD`, refuses if validation fails, refuses a non-empty target, and finishes by re-checking that no exported path belongs to private, non-interface territory. The exported directory is what gets published as the public repository.

**In a `view: public` tree**, `svp validate` works as usual with two differences: private components are treated as withheld, so any change under their paths is a violation `openness.withheld` regardless of actor or grants (interfaces are updated only by a fresh export); and their missing internals are expected, not errors.

**What this demonstrates.** An outside contributor with only the exported tree can add, modify, validate and test a public feature without ever seeing foundation source. In the demo, feature tests construct a small fake of the `FeatureApi` interface themselves, so they run with no foundation present.

## 9. Command-line interface

All commands accept `--root <dir>` (the directory holding `svp.yaml`, default: current directory) and `--json`.

| Command | Behaviour |
|---|---|
| `svp init` | Write a starter `svp.yaml` (foundation `core`, no features). Refuses to overwrite. |
| `svp validate [--base <ref>] [--actor <id>] [--strict]` | Run all checks, print a report. |
| `svp status` | Components, versions, lock modes, owners, active grants, enforcement level. |
| `svp diff [--base <ref>]` | Changed files grouped by owning component. |
| `svp graph [--format text\|mermaid]` | Component dependency graph, declared and detected. |
| `svp lock <id> [--mode read-only\|approval-required]` | Set a component's lock mode in the manifest. Default mode `read-only`. |
| `svp unlock <id> --to <actor> --expires <date> --reason <text>` | Append a grant. |
| `svp feature add <id> [--path <dir>]` | Create the directory (default `features/<id>`) and add a manifest entry at version `0.1.0`, unlocked, compatible with the current foundation major. |
| `svp feature remove <id>` | Refuse if another component depends on it or the directory has uncommitted changes; otherwise delete the directory and the manifest entry. |
| `svp version bump <id> <major\|minor\|patch>` | Change only that component's version. `project` is accepted as an id. |
| `svp export --out <dir>` | Write the public surface (section 8). |

`svp feature add` also takes `--visibility` and `--license`; with `--visibility public` it writes the licence identifier into the manifest and a placeholder `LICENSE` file. `svp status` shows each component's visibility and licence.

Commands that edit the manifest preserve comments and ordering, and only change the working tree. The edit is then subject to `svp validate` like any other change.

**What `svp validate` compares**

- With `--base <ref>`: files changed between the merge base of `<ref>` and `HEAD`, and `HEAD`. Policy is read from the tip of `<ref>`.
- Without `--base`: the working tree, including staged and untracked files, against `HEAD`. Policy is read from `HEAD`.
- If the policy ref has no manifest (first adoption), change checks are skipped with a warning and only state checks run.

**Checks**

*Change checks* (the diff against base policy): component write authorisation, manifest change classification, protected and unowned paths, symbolic links.

*State checks* (the head tree): manifest against the schema, path rules, `foundation_compatibility` ranges against the foundation version, declared `depends_on` targets exist, dependency analysis, cycles.

**Report**

```json
{
  "svp": "0.1.0",
  "status": "fail",
  "enforcement_level": 1,
  "actor": "bob",
  "base": "origin/main",
  "changed_components": ["core"],
  "violations": [
    {"rule": "lock.read-only", "component": "core", "path": "core/runtime/main.ts", "message": "..."}
  ],
  "unknowns": [
    {"component": "core", "path": "core/runtime/loader.ts", "line": 14, "message": "dynamic import with a computed path"}
  ],
  "warnings": []
}
```

`status` is `pass`, `pass-with-unknowns` or `fail`. Exit codes: 0 for pass and pass-with-unknowns, 1 for fail, 2 for usage or configuration errors. `--strict` turns unknowns into a failure. A component whose files changed without a version bump produces a warning, not a violation. *(My call: the proposal does not require a bump per change.)*

## 10. Dependency analysis

An adapter takes a source file and returns its import specifiers with line numbers, each marked static or unresolvable. The TypeScript/JavaScript adapter handles `.ts .tsx .mts .cts .js .jsx .mjs .cjs` and recognises `import ... from`, bare `import "x"`, `export ... from`, `import type`, `import("literal")` and `require("literal")`. `node_modules` is skipped.

Resolution and judgement:

| Import | Result |
|---|---|
| Relative path resolving inside the same component | fine |
| Feature to a foundation path under `foundation.interfaces` | fine, recorded as an edge feature → core |
| Feature to any other foundation path | violation `deps.interface-boundary` |
| Feature to another feature, declared in `depends_on` and inside that feature's `interfaces` | fine, recorded as an edge |
| Feature to another feature otherwise | violation `deps.undeclared` |
| Foundation to any feature | violation `deps.foundation-independence` |
| Component to a file no component owns | violation `deps.undeclared` |
| Relative path that resolves to no file | `unknown` |
| `import()` or `require()` with a non-literal argument | `unknown` |
| Bare package name or `node:` built-in | external; counted in the report, not judged |
| Source file in a language with no adapter | one `unknown` per component and language, naming the file count |

"A language with no adapter" means a file whose extension is on a fixed list of programming-language extensions built into the tool (for example `.py .go .rs .java .kt .c .h .cc .cpp .hpp .cs .rb .php .swift .scala .sh .ps1`). Documentation, data and configuration files are not source and are never reported.

Resolution tries the specifier as written, then with each handled extension, then as a directory `index` file. TypeScript path aliases are not supported; an alias import is a bare specifier and is treated as external. This limitation is documented.

The component graph combines declared and detected edges. A cycle is a violation `deps.cycle` listing the components involved.

## 11. Demo application (`examples/demo-app`)

A tiny command-line program: `node core/runtime/main.ts <command> [args]`.

- **Foundation `core`** (`read-only`): a command registry, a loader, a small key-value storage abstraction backed by a git-ignored JSON file, and built-in commands `help` and `features`. `core/interfaces/` publishes the `Feature` and `FeatureApi` types and nothing else.
- **Registration mechanism:** at start-up the loader lists `features/*/src/index.ts` and dynamically imports each. Every feature default-exports `{ id, register(api) }` and calls `api.command(name, handler)`. The foundation never names a feature in its source. A feature that throws during load or registration is reported on stderr and skipped. This is graceful degradation, not isolation.
- **Features:** `greeting` (unlocked, public, MIT), `clock` (approval-required, owner `bob`, public, Apache-2.0), `notes` (read-only, private, proprietary; uses the storage interface). The foundation is private and proprietary.
- **Fourth feature `quotes`** (public, MIT): not present in the baseline. Compliance tests add it, and the README walks through adding it by hand or with an AI agent.

The loader's computed dynamic import is deliberately left as a reported `unknown`: it is a real example of something static analysis cannot follow, so the demo's normal status is `pass-with-unknowns`.

Each component has its own tests under its directory, run with `node --test`. The foundation's tests must pass with the `features` directory empty.

## 12. Compliance tests

A Go test package that builds the `svp` binary, copies `examples/demo-app` into a temporary directory, commits it as a baseline git repository, applies a scenario, and asserts on `svp validate --json` (and on Node where the demo must run).

| Section 20 row | Scenario | Assertion |
|---|---|---|
| Add a feature | `svp feature add quotes`, add source | pass; no file under `core/` or other features changed |
| Modify an unlocked feature | edit `greeting` with no actor | pass |
| Modify a locked foundation | edit a `core` file as a protocol owner without a grant | fail `lock.read-only` |
| Modify a protected manifest without authorisation | non-owner changes `core`'s lock mode | fail `manifest.unauthorized` |
| Introduce a prohibited dependency | `greeting` imports `clock` internals; `greeting` imports `core/runtime` | fail `deps.undeclared`, `deps.interface-boundary` |
| Introduce a circular dependency | two features declare and import each other's interfaces | fail `deps.cycle` |
| Remove an optional feature | `svp feature remove greeting`, then each remaining feature in turn | `node core/runtime/main.ts help` exits 0; core tests pass |
| Submit a noncompliant pull request | branch with a `core` edit, run exactly the command the workflow runs | exit code 1 |
| Update a component version | `svp version bump clock patch` | only `clock`'s version differs in the manifest diff |
| Unsupported dependency | add a `.py` file to a feature; add a computed `import()` | reported under `unknowns`; `--strict` fails |

Further scenarios: a valid grant lets the grantee edit `core`; an expired grant does not; editing `svp.yaml` in the same change to unlock `core` does not help; a symbolic link is rejected; an unowned file is rejected.

Openness scenarios:

| Scenario | Assertion |
|---|---|
| `svp export` of the baseline | output holds `greeting`, `clock`, `core/interfaces` and the rewritten manifest; no file from `core/runtime` or `notes`; private owners and grants absent from the manifest |
| Run public feature tests inside the export | `node --test` passes with no foundation source present |
| `svp validate` inside the export, then add `quotes` there | pass |
| Edit `core/interfaces` inside the export | fail `openness.withheld` |
| An interface file imports `core/runtime` | fail `openness.interface-self-contained` |
| Public `greeting` imports private `notes` internals | fail `openness.public-depends-on-private` |
| Public feature without a `LICENSE` file, or with `license: proprietary` | fail `openness.license-required` |
| Non-owner flips `notes` to public | fail `manifest.unauthorized` |
| Export while validation fails, or into a non-empty directory | refused, exit code 2 |

To keep grant-expiry tests deterministic, `svp` reads the current date from `SVP_NOW` when set.

Unit tests cover the lexer, resolution, manifest classification and cycle detection.

## 13. Continuous integration

Two workflows.

- **`ci.yml`** on push and pull request, Ubuntu and Windows: `go vet`, `go test ./...` (which includes the compliance tests), and the demo's Node tests. This runs contributed code and has read-only permissions.
- **`svp-validate.yml`** on `pull_request_target`, so the workflow file itself comes from the base branch. It checks out the base branch, builds `svp` from it, checks out the pull request head into a separate directory as data, and runs `svp validate --root <pr>/examples/demo-app --base <base sha> --actor <PR author login>`. It never executes code from the pull request, and has `contents: read` only. A pull request therefore cannot change the tool, the policy or the workflow that judges it.

Making this check *required* is a repository setting (branch protection or a ruleset) that the repository owner applies after publishing. The README gives the steps. Repository administrators remain inside the trust boundary, as section 14 says.

## 14. Left to the builder

- Internal Go package APIs and type names.
- CLI library (cobra or the standard library) and the YAML, JSON Schema and semver libraries.
- Exact wording of messages, and the text report layout.
- The demo commands' output and the `quotes` feature's content.
- Rule identifiers beyond those named in this document, following the `area.name` pattern.

## 15. Changes after independent security review (2026-11-28)

An adversarial review of the first build found eight ways to obtain a pass that the design forbids. All were fixed and each has a regression test. Where they change the design above, this section wins.

| Finding | Resolution |
|---|---|
| A branch cut from a commit older than the manifest skipped every change check | Checks are skipped only when the policy ref itself has no manifest; otherwise the manifest edit is measured against the policy manifest |
| A base ref without a manifest silently disabled change checks | With `--base` this is now an error (exit 2) unless `--first-adoption` is passed |
| Replacing the governed root with a symbolic link made the policy vanish | A root reached through a link or junction inside the repository is refused |
| Division after a number was lexed as a regular expression and swallowed an import | Numbers are lexed as values; any skipped region that mentions `import` or `require` is reported as unknown |
| Import forms missed: string-named bindings, `module.require`, spread `require`, `createRequire`, aliased `require`, percent-escaped specifiers | The first three are now resolved normally; the rest are reported as unknown |
| Tracked `node_modules` inside a component was never analysed | Reported as unknown per component; `.vue`, `.svelte`, `.astro`, `.coffee`, `.wasm`, `.node` added to the languages without an analyzer |
| A component path differing only by letter case took over locked files on case-insensitive systems | Overlap is checked after case folding and Unicode normalisation; such changed paths are `paths.case-collision` |
| Submodule entries were accepted and never analysed | `paths.gitlink` |
| Comments written after a private block reached the exported manifest | Export removes every comment |

Also decided during the build: manifest edits preserve formatting (a version bump changes exactly one line); `svp export` refuses a dirty working tree; the demo's README is not in `public_paths` because it names the private feature.
