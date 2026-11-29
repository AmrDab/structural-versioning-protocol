# Structural Versioning Protocol: Specification

Version: draft 0.1.0

This document states the rules an SVP implementation at **enforcement level 1** must apply. It describes behaviour, not the reference implementation's internals, so that other implementations can conform. The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Scope and honesty

Level 1 is structural validation: a change is judged when validation runs. A level 1 implementation MUST NOT claim to prevent local writes, to isolate components at runtime, or to be a security boundary, and MUST state its enforcement level in every report. Levels 2 (development isolation) and 3 (runtime isolation) are not specified in this draft.

Anything an implementation cannot determine MUST be reported as *unknown*. It MUST NOT be treated as compliant silently.

## 2. Terms

- **Governed root:** the directory holding `svp.yaml`, and everything under it. Paths are relative to it and use forward slashes. Changes outside it are not judged.
- **Component:** the foundation or a feature. Each owns one directory subtree; subtrees MUST NOT overlap.
- **Foundation:** the component that operates with no feature installed.
- **Feature:** a component that attaches to the foundation through its interfaces.
- **Interface paths:** paths inside a component that other components may import. They are the component's published surface.
- **Actor:** an identity string supplied by the environment running validation (in CI, the pull request author). It MUST NOT be derived from the change.
- **Protocol owner:** an actor listed in `protocol.owners`.
- **Policy manifest:** the manifest at the tip of the base ref (the protected branch).
- **Base manifest:** the manifest at the merge base of the base ref and the head.
- **Head manifest:** the manifest after the change.

## 3. Manifest

The manifest MUST satisfy [`schemas/svp.schema.json`](schemas/svp.schema.json). In addition:

- Component paths MUST be relative, MUST NOT contain `..`, and MUST NOT overlap.
- Interface paths MUST lie inside their component.
- `depends_on` MUST name registered features. The foundation's `depends_on` MUST be empty.
- Versions MUST be semantic versions. `foundation_compatibility` MUST be a valid range.
- `visibility` defaults to `private` and `license` to `proprietary`.
- `lock` is `unlocked`, `approval-required` or `read-only`; `locked: true|false` is an alias for `read-only`|`unlocked`.
- The `permissions` and `resources` blocks are reserved; level 1 does not enforce them.

A head manifest that breaks these rules is a violation (`manifest.invalid`). A policy manifest that breaks them is a configuration error: there is no trusted policy to judge by.

## 4. Trust

Locks, owners, grants and policy switches MUST be read from the policy manifest, never from the head. A change therefore cannot alter the rules it is judged by.

The manifest *edit* is the difference between the base manifest and the head manifest. Using the merge base means a branch that is merely behind is not blamed for what was merged since.

A missing policy MUST NOT silently mean "nothing is checked":

- When validation is given a base ref and that ref has no manifest, it is a configuration error, unless the caller states explicitly that this change adopts SVP (`--first-adoption`). Change checks are then skipped with a warning.
- When the policy manifest exists but the merge base predates it, the policy applies in full and the manifest edit is measured against the policy manifest.
- The governed root MUST NOT be reached through a symbolic link or junction inside the repository. An implementation MUST refuse to validate such a root, because the policy for the named path would not apply to the tree actually read.

## 5. Change checks

### 5.1 Component files

| Lock mode | May modify the component's files | Rule on violation |
|---|---|---|
| `unlocked` | anyone | |
| `approval-required` | its owners, or an actor with an active grant | `lock.approval-required` |
| `read-only` | only an actor with an active grant, owners included | `lock.read-only` |

A **grant** names a component, an actor, an expiry date and a reason. It is active up to and including its expiry date (UTC). Grants live in the manifest, so adding one is itself a protocol-owner change that must be merged first.

A path whose owning component differs between the policy and head manifests is judged against both.

### 5.2 Manifest edits

| Edit | Allowed for | Rule on violation |
|---|---|---|
| A component's version | anyone who may modify that component | `manifest.unauthorized` |
| The project version | protocol owners | `manifest.unauthorized` |
| Adding a feature, nothing else altered | anyone when `feature_addition: open`; otherwise protocol owners | `manifest.unauthorized` |
| Removing a feature with all its files | protocol owners; its owners too unless it is `read-only` | `manifest.unauthorized` |
| Anything else | protocol owners | `manifest.unauthorized` |

- An authorised feature addition covers the new feature's own files. A new feature MUST NOT claim a path that already held files, unless a protocol owner adds it.
- An authorised feature removal covers deleting that feature's files. If its files remain, that is a violation (`paths.unowned`).
- No other manifest edit grants any right over component files. Moving a component or widening its interfaces still requires permission to modify the files involved.

### 5.3 Other paths

| Path | Rule |
|---|---|
| `svp.yaml` | judged under 5.2 |
| matches `protocol.protected` | protocol owners only (`paths.protected`) |
| owned by no component | protocol owners; others fail when `unowned_paths: prohibited` (`paths.unowned`) |
| a symbolic link | always a violation (`paths.symlink`) |
| a submodule entry | always a violation (`paths.gitlink`): its contents cannot be judged |
| differs from a component's path, or from another file, only by letter case or Unicode form | always a violation (`paths.case-collision`) |

Component paths MUST NOT overlap after case folding and Unicode normalisation, and path segments MUST NOT end with a dot or a space. On case-insensitive filesystems such names are the same directory.

Renames are a deletion plus an addition, and both ends are judged.

## 6. State checks

These judge the head tree regardless of what changed.

### 6.1 Dependencies

For each import an analyzer can resolve:

| Import | Result |
|---|---|
| within the same component | allowed |
| feature → foundation interface path | allowed |
| feature → other foundation path | `deps.interface-boundary` |
| feature → another feature's interface path, declared in `depends_on` | allowed |
| feature → another feature, declared, outside its interface paths | `deps.interface-boundary` |
| feature → another feature, undeclared | `deps.undeclared` |
| foundation → any feature | `deps.foundation-independence` |
| any component → a path no component owns, or outside the root | `deps.undeclared` |

A cycle in the component graph (declared and detected edges together) is `deps.cycle`.

Unknowns:

- an import whose target is computed at run time
- `require` used as a value, or any use of `createRequire`
- a specifier containing a percent-escape or a backslash
- a relative import that resolves to no file
- source text the analyzer cannot classify with confidence and that mentions `import` or `require` (code inside a template literal, an ambiguous regular expression or division)
- files under a tracked `node_modules` directory inside a component
- a source file in a programming language with no analyzer

With `--strict`, unknowns fail validation. Projects that need a hard guarantee about dependencies SHOULD run with `--strict`: without it, a determined author can hide a dependency behind an unknown.

### 6.2 Compatibility

A feature whose `foundation_compatibility` range excludes the foundation's version is `compat.foundation`.

## 7. Selective component openness

Each component is `public` or `private` and declares a licence.

**The public surface** is every public component in full, the interface paths of every private component, and unowned files matching `protocol.public_paths`.

| Rule | Requirement |
|---|---|
| `openness.public-depends-on-private` | A public component MUST reach a private component only through its interface paths, with the dependency declared. |
| `openness.interface-self-contained` | A file under a private component's interface paths MUST NOT import that component's non-interface files. |
| `openness.license-required` | A public component MUST declare a licence other than `proprietary` and contain a `LICENSE` file at its root. |
| `openness.withheld` | In a public view, files of a private component MUST NOT change. |

Changing `visibility` or `license` is a protocol-owner manifest edit. An implementation SHOULD warn when a component goes from private to public, because its history may hold private material.

**Export.** An implementation MUST be able to write the public surface to a separate directory, with a manifest marked `view: public` in which private components keep only their id, version, path, interfaces, compatibility range, visibility and licence. Owners, locks and grants of private components MUST be removed, as MUST every comment in the manifest (a comment's position does not reliably say which component it describes), and private features with no interface paths MUST be omitted. Export MUST refuse to run when validation fails or the tree has uncommitted changes, and MUST verify that nothing private was written.

**Limits.** Declaring a component private does not conceal it inside a repository that is itself public. Confidentiality depends on publishing the export rather than the full tree, and on access control that is outside this specification. A product whose foundation is proprietary is not open-source software as a whole.

## 8. Reports

A report MUST contain the protocol version, a status (`pass`, `pass-with-unknowns` or `fail`), the enforcement level, the actor and base used, the changed components, and the lists of violations, unknowns and warnings. Each violation carries a rule identifier from this document. A machine-readable form MUST be available.

Exit codes: `0` for `pass` and `pass-with-unknowns`, `1` for `fail`, `2` for a usage or configuration error.

## 9. Not yet specified

Development and runtime isolation; the `permissions` and `resources` blocks; `svp.lock` and artifact verification; analyzers for languages other than TypeScript and JavaScript; an agent-facing API; hosting and synchronising public trees.
