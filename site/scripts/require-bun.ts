// Run by `preinstall`: the dependencies of this folder are installed with the pinned Bun, never with npm, yarn or pnpm.
const agent = process.env.npm_config_user_agent ?? "";
if (!agent.startsWith("bun/1.5.")) {
	console.error(`site/ is installed with Bun 1.5 (see .bun-version); this install runs under "${agent || "an unknown tool"}".`);
	process.exit(1);
}
