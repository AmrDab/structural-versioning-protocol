import type { Feature } from "../../../core/interfaces/feature.ts";

const feature: Feature = {
  id: "dice",
  register(api) {
    api.command("roll", (args) => String(1 + Math.floor(Math.random() * Math.max(1, Number(args[0] || 6)))));
  },
};

export default feature;
