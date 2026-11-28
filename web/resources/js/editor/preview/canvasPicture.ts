let scratch: HTMLCanvasElement | null = null;

// The pixels of a canvas, at most `side` on its longest side, over black. A
// WebGL or a WebGPU canvas keeps its frame only until the browser shows it, so
// the caller draws the frame in the same task, just before.
export function pictureOf(
	source: HTMLCanvasElement,
	side: number,
): ImageData | null {
	if (source.width === 0 || source.height === 0) return null;
	const scale = Math.min(side / Math.max(source.width, source.height), 1);
	const width = Math.max(Math.round(source.width * scale), 1);
	const height = Math.max(Math.round(source.height * scale), 1);
	scratch ??= document.createElement("canvas");
	scratch.width = width;
	scratch.height = height;
	const context = scratch.getContext("2d", { willReadFrequently: true });
	if (context === null) return null;
	context.fillStyle = "#000000";
	context.fillRect(0, 0, width, height);
	context.drawImage(source, 0, 0, width, height);
	return context.getImageData(0, 0, width, height);
}
