// The published foundation interface. This file is the SDK: it is the only part of the
// foundation a feature may import, and the only part that is exported to the public tree.
// It must stay self-contained: types only, no imports from the runtime.

/** Key-value storage scoped to the feature that receives it. */
export interface Storage {
  get(key: string): string | undefined;
  set(key: string, value: string): void;
}

/** Handles one command. Receives the arguments after the command name. */
export type CommandHandler = (args: string[]) => string | Promise<string>;

/** What the foundation hands to a feature when it registers. */
export interface FeatureApi {
  command(name: string, handler: CommandHandler): void;
  storage: Storage;
}

/** What every feature default-exports from src/index.ts. */
export interface Feature {
  id: string;
  register(api: FeatureApi): void;
}
