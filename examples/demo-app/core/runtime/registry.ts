import type { CommandHandler } from "../interfaces/feature.ts";

export interface Registered {
  handler: CommandHandler;
  owner: string;
}

/** Maps command names to handlers and remembers which component registered each one. */
export class Registry {
  private commands = new Map<string, Registered>();

  add(name: string, handler: CommandHandler, owner: string): void {
    if (!/^[a-z][a-z0-9-]*$/.test(name)) {
      throw new Error(`invalid command name "${name}"`);
    }
    const existing = this.commands.get(name);
    if (existing) {
      throw new Error(`command "${name}" is already registered by ${existing.owner}`);
    }
    this.commands.set(name, { handler, owner });
  }

  get(name: string): Registered | undefined {
    return this.commands.get(name);
  }

  /** Removes everything one owner registered; used when a feature fails half-way through. */
  removeOwner(owner: string): void {
    for (const [name, entry] of this.commands) {
      if (entry.owner === owner) this.commands.delete(name);
    }
  }

  list(): { name: string; owner: string }[] {
    return [...this.commands.entries()]
      .map(([name, entry]) => ({ name, owner: entry.owner }))
      .sort((a, b) => a.name.localeCompare(b.name));
  }
}
