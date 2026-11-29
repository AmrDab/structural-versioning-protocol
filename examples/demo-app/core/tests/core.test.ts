import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { run } from "../runtime/main.ts";

// These tests never touch the real features directory: the foundation must stand alone.

function sandbox() {
  const dir = mkdtempSync(join(tmpdir(), "svp-demo-"));
  const featuresDir = join(dir, "features");
  mkdirSync(featuresDir);
  return { featuresDir, dataFile: join(dir, "store.json") };
}

function addFeature(featuresDir: string, name: string, source: string) {
  mkdirSync(join(featuresDir, name, "src"), { recursive: true });
  writeFileSync(join(featuresDir, name, "src", "index.ts"), source);
}

test("the foundation operates with no features installed", async () => {
  const result = await run(["help"], sandbox());
  assert.equal(result.code, 0);
  assert.match(result.out, /help/);
  assert.equal(result.err, "");
  assert.equal((await run(["features"], sandbox())).out, "no features installed\n");
});

test("the foundation operates when the features directory does not exist", async () => {
  const box = sandbox();
  const result = await run([], { ...box, featuresDir: join(box.featuresDir, "missing") });
  assert.equal(result.code, 0);
});

test("a feature registers commands through the published interface", async () => {
  const box = sandbox();
  addFeature(box.featuresDir, "echo", `export default { id: "echo", register(api) { api.command("echo", (args) => args.join(" ")); } };`);
  const result = await run(["echo", "one", "two"], box);
  assert.deepEqual(result, { code: 0, out: "one two\n", err: "" });
});

test("a broken feature is reported and skipped; the rest keeps working", async () => {
  const box = sandbox();
  addFeature(box.featuresDir, "bad", `export default { id: "bad", register(api) { api.command("half", () => "x"); throw new Error("boom"); } };`);
  addFeature(box.featuresDir, "worse", `this is not valid code (`);
  addFeature(box.featuresDir, "good", `export default { id: "good", register(api) { api.command("ok", () => "fine"); } };`);
  const result = await run(["ok"], box);
  assert.equal(result.code, 0);
  assert.equal(result.out, "fine\n");
  assert.match(result.err, /"bad" failed to load and was skipped: boom/);
  assert.match(result.err, /"worse" failed to load and was skipped/);
  assert.equal((await run(["half"], box)).code, 1, "commands of a failed feature are withdrawn");
});

test("a command from a missing feature degrades gracefully", async () => {
  const result = await run(["greet"], sandbox());
  assert.equal(result.code, 1);
  assert.match(result.err, /not available/);
});

test("a feature cannot take over another feature's command or a built-in", async () => {
  const box = sandbox();
  addFeature(box.featuresDir, "a", `export default { id: "a", register(api) { api.command("dup", () => "a"); } };`);
  addFeature(box.featuresDir, "b", `export default { id: "b", register(api) { api.command("dup", () => "b"); } };`);
  addFeature(box.featuresDir, "c", `export default { id: "c", register(api) { api.command("help", () => "hijacked"); } };`);
  const result = await run(["dup"], box);
  assert.equal(result.out, "a\n");
  assert.match(result.err, /already registered by a/);
  assert.match((await run(["help"], box)).out, /demo-app commands/);
});

test("storage is scoped per feature", async () => {
  const box = sandbox();
  const source = (id: string) =>
    `export default { id: "${id}", register(api) { api.command("${id}-set", (a) => { api.storage.set("k", a[0]); return "ok"; }); api.command("${id}-get", () => String(api.storage.get("k"))); } };`;
  addFeature(box.featuresDir, "one", source("one"));
  addFeature(box.featuresDir, "two", source("two"));
  await run(["one-set", "secret"], box);
  assert.equal((await run(["one-get"], box)).out, "secret\n");
  assert.equal((await run(["two-get"], box)).out, "undefined\n");
});
