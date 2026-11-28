// The formats Magic Resize offers (epic 114): the sizes of the social formats a creator publishes to. They are
// data of the screen; the reflow itself is the command canvas.smart_resize of the server.

export interface ResizePreset {
	id: string;
	// The key of the label in the catalogue of texts.
	label: string;
	width: number;
	height: number;
}

export const RESIZE_PRESETS: readonly ResizePreset[] = [
	{
		id: "youtube",
		label: "ui.image.parity.resize.youtube",
		width: 1280,
		height: 720,
	},
	{
		id: "instagram_post",
		label: "ui.image.parity.resize.instagram_post",
		width: 1080,
		height: 1080,
	},
	{
		id: "instagram_portrait",
		label: "ui.image.parity.resize.instagram_portrait",
		width: 1080,
		height: 1350,
	},
	{
		id: "story",
		label: "ui.image.parity.resize.story",
		width: 1080,
		height: 1920,
	},
	{
		id: "linkedin",
		label: "ui.image.parity.resize.linkedin",
		width: 1584,
		height: 396,
	},
];

export const MAX_CANVAS = 4096;

// The id of the preset that has the size, or "custom".
export function presetFor(width: number, height: number): string {
	return (
		RESIZE_PRESETS.find((p) => p.width === width && p.height === height)?.id ??
		"custom"
	);
}

// A side the person typed, held to a whole number from 1 to the largest canvas; 0 when it is not a number.
export function clampSide(raw: string): number {
	const n = Math.round(Number(raw));
	if (!Number.isFinite(n) || n < 1) return 0;
	return Math.min(n, MAX_CANVAS);
}

// The command of the dialog: null when the size is not one, or is the size the canvas has (the server refuses it).
export function resizeArgs(
	width: number,
	height: number,
	margin: number | null,
	current: { width: number; height: number },
): { width: number; height: number; margin?: number } | null {
	if (width < 1 || height < 1) return null;
	if (width === current.width && height === current.height) return null;
	return margin === null ? { width, height } : { width, height, margin };
}
