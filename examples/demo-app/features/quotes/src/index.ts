import type { Feature } from "../../../core/interfaces/feature.ts";

const quotes = ["Make it work, make it right, make it fast.", "Simplicity is prerequisite for reliability."];

const feature: Feature = {
  id: "quotes",
  register(api) {
    api.command("quote", (args) => quotes[Number(args[0] ?? 0) % quotes.length]);
  },
};

export default feature;
