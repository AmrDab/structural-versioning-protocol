import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname } from "node:path";
import type { Storage } from "../interfaces/feature.ts";

/** A JSON file holding one namespace per feature, so features cannot read each other's keys. */
export class FileStore {
  private file: string;

  constructor(file: string) {
    this.file = file;
  }

  private read(): Record<string, Record<string, string>> {
    if (!existsSync(this.file)) return {};
    try {
      return JSON.parse(readFileSync(this.file, "utf8"));
    } catch {
      return {};
    }
  }

  /** Returns the storage handed to one feature. */
  scope(namespace: string): Storage {
    return {
      get: (key) => this.read()[namespace]?.[key],
      set: (key, value) => {
        const all = this.read();
        all[namespace] = { ...all[namespace], [key]: value };
        mkdirSync(dirname(this.file), { recursive: true });
        writeFileSync(this.file, JSON.stringify(all, null, 2));
      },
    };
  }
}

// Unauthorised edit: the foundation is read-only and no grant exists.
