import assert from "node:assert/strict";
import { test } from "node:test";
import type { CommandHandler, FeatureApi } from "../../../core/interfaces/feature.ts";
import feature from "../src/index.ts";

test("time prints an ISO timestamp", async () => {
  const commands = new Map<string, CommandHandler>();
  const api: FeatureApi = {
    command: (name, handler) => void commands.set(name, handler),
    storage: { get: () => undefined, set: () => {} },
  };
  feature.register(api);
  assert.match(await commands.get("time")!([]), /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/);
});
