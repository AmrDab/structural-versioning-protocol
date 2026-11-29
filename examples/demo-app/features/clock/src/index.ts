import type { Feature } from "../../../core/interfaces/feature.ts";

const feature: Feature = {
  id: "clock",
  register(api) {
    api.command("time", () => new Date().toISOString());
  },
};

export default feature;
