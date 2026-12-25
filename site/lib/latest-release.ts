/**
 * The quick-start command to run Stuarty locally from the command line alongside the native desktop app.
 */
export function desktopQuickStartCommand(): string {
	return [
		"stuarty doctor",
		"stuarty mcp --actor claude",
	].join("\n");
}
