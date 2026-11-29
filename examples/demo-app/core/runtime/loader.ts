import { existsSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import type { Feature } from "../interfaces/feature.ts";
import type { Registry } from "./registry.ts";
import type { FileStore } from "./storage.ts";

export interface LoadResult {
  loaded: string[];
  failed: { id: string; error: string }[];
}

/**
 * The registration mechanism. The foundation never names a feature: it lists the features
 * directory and loads whatever is there. A feature that is missing, broken, or throws while
 * registering is reported and skipped, and the foundation carries on without it.
 *
 * This is graceful degradation, not isolation: a loaded feature runs in the same process.
 */
export async function loadFeatures(dir: string, registry: Registry, store: FileStore): Promise<LoadResult> {
  const result: LoadResult = { loaded: [], failed: [] };
  if (!existsSync(dir)) return result;
  const names = readdirSync(dir, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => entry.name)
    .sort();
  for (const name of names) {
    const entry = join(dir, name, "src", "index.ts");
    if (!existsSync(entry)) continue;
    let owner = name;
    try {
      const module = await import(pathToFileURL(entry).href);
      const feature: Feature = module.default;
      if (!feature || typeof feature.id !== "string" || typeof feature.register !== "function") {
        throw new Error("src/index.ts must default-export { id, register }");
      }
      owner = feature.id;
      feature.register({
        command: (command, handler) => registry.add(command, handler, owner),
        storage: store.scope(owner),
      });
      result.loaded.push(owner);
    } catch (error) {
      registry.removeOwner(owner);
      result.failed.push({ id: name, error: error instanceof Error ? error.message : String(error) });
    }
  }
  return result;
}
