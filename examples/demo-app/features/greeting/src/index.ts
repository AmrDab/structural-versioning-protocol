import type { Feature } from "../../../core/interfaces/feature.ts";

const feature: Feature = {
  id: "greeting",
  register(api) {
    api.command("greet", (args) => `Hello, ${args.join(" ") || "world"}!`);
  },
};

export default feature;
