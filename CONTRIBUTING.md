# Contributing

## Build and test

```
go vet ./...
go test ./...
cd examples/demo-app && node --test
```

`go test ./...` includes the compliance tests, which build the `svp` binary and run it against throwaway copies of the demo. They need git on the path, and Node 24+ for the tests that run the demo (those are skipped without it).

## Ground rules

- **Every guarantee has a test.** A new rule needs a compliance test showing a change that passes and one that fails.
- **Never pass silently.** If the tool cannot decide something, it reports an unknown.
- **Never overstate.** This is enforcement level 1. Do not add wording that suggests prevention or isolation.
- **Policy comes from the base.** Nothing in the change under review may influence how it is judged.
- **The specification leads.** A behaviour change updates `SPECIFICATION.md` in the same pull request.

## Layout

| Path | Responsibility |
|---|---|
| `internal/manifest` | load, check and edit `svp.yaml` |
| `internal/gitx` | changed paths and file contents from git |
| `internal/policy` | locks, grants, manifest edits, path rules |
| `internal/deps` | import analysis and the component graph |
| `internal/validate` | runs the checks, builds the report |
| `internal/export` | writes the public surface |
| `cmd/svp` | the CLI |
