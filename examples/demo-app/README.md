# SVP demo application

A tiny command-line program governed by SVP. It exists to show the protocol working, not to be useful.

```
node core/runtime/main.ts help
node core/runtime/main.ts greet Ada
node core/runtime/main.ts time
node core/runtime/main.ts note add "buy milk"
node --test
```

| Component | Role | Lock | Visibility | Licence |
|---|---|---|---|---|
| `core` | foundation | read-only | private | proprietary |
| `greeting` | feature | unlocked | public | MIT |
| `clock` | feature | approval-required (owner `bob`) | public | Apache-2.0 |
| `notes` | feature | read-only | private | proprietary |

The foundation finds features by listing `features/*/src/index.ts`. It never names one, and it runs with none installed. Features import only `core/interfaces/`.

The owner names in `svp.yaml` (`alice`, `bob`, `carol`) are fictional. Replace them with real logins before using this manifest on a hosted repository.

See the repository README for the walkthroughs.
