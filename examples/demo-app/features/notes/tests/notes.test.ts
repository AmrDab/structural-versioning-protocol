import assert from "node:assert/strict";
import { test } from "node:test";
import type { CommandHandler, FeatureApi } from "../../../core/interfaces/feature.ts";
import feature from "../src/index.ts";

test("notes are saved and listed through the storage interface", async () => {
  const commands = new Map<string, CommandHandler>();
  const data = new Map<string, string>();
  const api: FeatureApi = {
    command: (name, handler) => void commands.set(name, handler),
    storage: { get: (key) => data.get(key), set: (key, value) => void data.set(key, value) },
  };
  feature.register(api);
  const note = commands.get("note")!;
  assert.equal(await note(["list"]), "no notes yet");
  assert.equal(await note(["add", "buy", "milk"]), "saved note 1");
  assert.equal(await note(["list"]), "1. buy milk");
  assert.throws(() => note(["explode"]));
});
