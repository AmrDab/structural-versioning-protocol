import { join } from "node:path";
import { loadFeatures } from "./loader.ts";
import { Registry } from "./registry.ts";
import { FileStore } from "./storage.ts";

export interface RunOptions {
  featuresDir?: string;
  dataFile?: string;
}

export interface RunResult {
  code: number;
  out: string;
  err: string;
}

const appRoot = join(import.meta.dirname, "..", "..");

/** Runs one command and returns what would be printed. The foundation works with zero features. */
export async function run(argv: string[], options: RunOptions = {}): Promise<RunResult> {
  const featuresDir = options.featuresDir || process.env.SVP_DEMO_FEATURES || join(appRoot, "features");
  const dataFile = options.dataFile || process.env.SVP_DEMO_DATA || join(appRoot, ".data", "store.json");

  const registry = new Registry();
  const { loaded, failed } = await loadFeatures(featuresDir, registry, new FileStore(dataFile));
  const err = failed.map((f) => `feature "${f.id}" failed to load and was skipped: ${f.error}\n`).join("");

  // Built-in commands are registered last so a feature can never be blamed for a clash with them;
  // a feature that claimed one of these names is evicted first.
  for (const builtin of ["help", "features"]) {
    const taken = registry.get(builtin);
    if (taken) registry.removeOwner(taken.owner);
  }
  registry.add("help", () => {
    const lines = registry.list().map((c) => `  ${c.name.padEnd(10)} (${c.owner})`);
    return ["demo-app commands:", ...lines].join("\n");
  }, "core");
  registry.add("features", () => (loaded.length ? loaded.join("\n") : "no features installed"), "core");

  const [name = "help", ...args] = argv;
  const command = registry.get(name);
  if (!command) {
    const hint = `"${name}" is not available. It may belong to a feature that is not installed. Try "help".\n`;
    return { code: 1, out: "", err: err + hint };
  }
  try {
    return { code: 0, out: (await command.handler(args)) + "\n", err };
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    return { code: 1, out: "", err: err + `command "${name}" (${command.owner}) failed: ${message}\n` };
  }
}

if (import.meta.main) {
  const result = await run(process.argv.slice(2));
  process.stderr.write(result.err);
  process.stdout.write(result.out);
  process.exitCode = result.code;
}
