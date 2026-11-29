import assert from "node:assert/strict";
import { test } from "node:test";
import type { CommandHandler, FeatureApi } from "../../../core/interfaces/feature.ts";
import feature from "../src/index.ts";

// The test builds its own fake of the published interface, so it runs with no foundation source.
function fakeApi() {
  const commands = new Map<string, CommandHandler>();
  const data = new Map<string, string>();
  const api: FeatureApi = {
    command: (name, handler) => void commands.set(name, handler),
    storage: { get: (key) => data.get(key), set: (key, value) => void data.set(key, value) },
  };
  return { api, commands };
}

test("greet says hello", async () => {
  const { api, commands } = fakeApi();
  feature.register(api);
  assert.equal(await commands.get("greet")!(["Ada"]), "Hello, Ada!");
  assert.equal(await commands.get("greet")!([]), "Hello, world!");
});
