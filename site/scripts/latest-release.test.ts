import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { desktopQuickStartCommand } from "../lib/latest-release.ts";

function collectDocFiles(dir: string): string[] {
	const files: string[] = [];
	for (const entry of readdirSync(dir, { withFileTypes: true })) {
		const full = join(dir, entry.name);
		if (entry.isDirectory()) {
			files.push(...collectDocFiles(full));
		} else if (entry.name.endsWith(".md") || entry.name.endsWith(".mdx")) {
			files.push(full);
		}
	}
	return files;
}

test("the desktop quick-start command checks the workspace and connects MCP", () => {
	const cmd = desktopQuickStartCommand();
	assert.ok(cmd.includes("stuarty doctor"));
	assert.ok(cmd.includes("stuarty mcp --actor claude"));
});

test("no documentation page under site/content/docs references Docker images or retired /docs/api pages", () => {
	const docsRoot = join(import.meta.dirname, "..", "content", "docs");
	const offenders = collectDocFiles(docsRoot).filter((file) => {
		const text = readFileSync(file, "utf8");
		return text.includes("ghcr.io/alexgalhardo/stuarty") || text.includes("/docs/api/");
	});
	assert.deepEqual(offenders, []);
});
