import type { Feature } from "../../../core/interfaces/feature.ts";

const feature: Feature = {
  id: "notes",
  register(api) {
    const load = (): string[] => JSON.parse(api.storage.get("notes") ?? "[]");
    api.command("note", (args) => {
      const [action, ...words] = args;
      if (action === "add" && words.length > 0) {
        const notes = [...load(), words.join(" ")];
        api.storage.set("notes", JSON.stringify(notes));
        return `saved note ${notes.length}`;
      }
      if (action === "list" || action === undefined) {
        const notes = load();
        return notes.length ? notes.map((n, i) => `${i + 1}. ${n}`).join("\n") : "no notes yet";
      }
      throw new Error("usage: note add <text> | note list");
    });
  },
};

export default feature;
