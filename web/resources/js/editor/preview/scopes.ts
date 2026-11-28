// The video scopes of the preview (epic 115): a Waveform, a Vectorscope and an RGB Parade drawn from the pixels the
// preview canvas shows. They are read-only pictures of a frame the renderer already drew, not a result of an edit:
// no command depends on them and the document is never read.

export const SCOPE_KINDS = ["waveform", "vectorscope", "parade"] as const;
export type ScopeKind = (typeof SCOPE_KINDS)[number];

// The size of the picture of a scope.
export const SCOPE_WIDTH = 256;
export const SCOPE_HEIGHT = 128;

const LEVELS = 256;
const GAIN = 40;

const clampByte = (value: number): number => Math.min(Math.max(value, 0), 255);

// The luma of a pixel, as the effects of the renderer take it (BT.709 weights in 8 bits).
export const luma = (r: number, g: number, b: number): number =>
	(54 * r + 183 * g + 19 * b + 128) >> 8;

interface Plane {
	counts: Uint32Array;
	width: number;
	height: number;
}

function plane(width: number, height: number): Plane {
	return { counts: new Uint32Array(width * height), width, height };
}

// One cell of a scope gets brighter with every pixel that lands on it: `GAIN` per pixel of a column, so a scope of
// a small frame is as bright as a big one.
function paint(
	planes: readonly Plane[],
	tint: (index: number) => readonly [number, number, number],
	perColumn: number,
	width: number,
	height: number,
): Uint8ClampedArray<ArrayBuffer> {
	const out = new Uint8ClampedArray(width * height * 4);
	for (let i = 3; i < out.length; i += 4) out[i] = 255;
	const gain = GAIN / Math.max(perColumn, 1);
	planes.forEach((p, index) => {
		const [tr, tg, tb] = tint(index);
		const offset = Math.floor((index * width) / planes.length);
		for (let y = 0; y < p.height; y++) {
			for (let x = 0; x < p.width; x++) {
				const count = p.counts[y * p.width + x] ?? 0;
				if (count === 0) continue;
				const level = clampByte(Math.round(count * gain * 255) / 255 + 40);
				const at = (y * width + offset + x) * 4;
				out[at] = clampByte((out[at] ?? 0) + (level * tr) / 255);
				out[at + 1] = clampByte((out[at + 1] ?? 0) + (level * tg) / 255);
				out[at + 2] = clampByte((out[at + 2] ?? 0) + (level * tb) / 255);
			}
		}
	});
	return out;
}

const WHITE: readonly [number, number, number] = [255, 255, 255];
const CHANNEL_TINT: readonly (readonly [number, number, number])[] = [
	[255, 60, 60],
	[60, 255, 60],
	[80, 120, 255],
];

// The RGBA picture of a scope of the frame `rgba` (width by height, 8 bits, straight alpha): the scope is
// SCOPE_WIDTH by SCOPE_HEIGHT. The waveform has the columns of the frame across and the luma up; the parade has
// the waveform of red, green and blue side by side; the vectorscope has the blue difference across and the red
// difference up, the middle being grey.
export function scopePicture(
	kind: ScopeKind,
	rgba: ArrayLike<number>,
	width: number,
	height: number,
): Uint8ClampedArray<ArrayBuffer> {
	if (kind === "vectorscope") return vectorscope(rgba, width, height);
	const parade = kind === "parade";
	const panels = parade ? 3 : 1;
	const panelWidth = Math.floor(SCOPE_WIDTH / panels);
	const planes = Array.from({ length: panels }, () =>
		plane(panelWidth, SCOPE_HEIGHT),
	);
	for (let y = 0; y < height; y++) {
		for (let x = 0; x < width; x++) {
			const at = (y * width + x) * 4;
			const r = rgba[at] ?? 0;
			const g = rgba[at + 1] ?? 0;
			const b = rgba[at + 2] ?? 0;
			const column = Math.min(
				Math.floor((x * panelWidth) / width),
				panelWidth - 1,
			);
			const values = parade ? [r, g, b] : [luma(r, g, b)];
			values.forEach((value, index) => {
				const row = Math.floor(((LEVELS - 1 - value) * SCOPE_HEIGHT) / LEVELS);
				const cells = planes[index];
				if (cells !== undefined) cells.counts[row * panelWidth + column]++;
			});
		}
	}
	return paint(
		planes,
		(index) => (parade ? (CHANNEL_TINT[index] ?? WHITE) : WHITE),
		Math.max(Math.floor(height / SCOPE_HEIGHT), 1) * 4,
		SCOPE_WIDTH,
		SCOPE_HEIGHT,
	);
}

function vectorscope(
	rgba: ArrayLike<number>,
	width: number,
	height: number,
): Uint8ClampedArray<ArrayBuffer> {
	const side = SCOPE_HEIGHT;
	const cells = plane(side, side);
	for (let y = 0; y < height; y++) {
		for (let x = 0; x < width; x++) {
			const at = (y * width + x) * 4;
			const r = rgba[at] ?? 0;
			const g = rgba[at + 1] ?? 0;
			const b = rgba[at + 2] ?? 0;
			const cb = clampByte(((-38 * r - 74 * g + 112 * b) >> 8) + 128);
			const cr = clampByte(((112 * r - 94 * g - 18 * b) >> 8) + 128);
			const column = Math.floor((cb * side) / LEVELS);
			const row = Math.floor(((LEVELS - 1 - cr) * side) / LEVELS);
			cells.counts[row * side + column]++;
		}
	}
	const picture = paint(
		[cells],
		() => WHITE,
		Math.max(Math.floor((width * height) / (side * side)), 1),
		side,
		side,
	);
	// Centre the square in the scope picture.
	const out = new Uint8ClampedArray(SCOPE_WIDTH * SCOPE_HEIGHT * 4);
	for (let i = 3; i < out.length; i += 4) out[i] = 255;
	const margin = (SCOPE_WIDTH - side) >> 1;
	for (let y = 0; y < side; y++) {
		const from = y * side * 4;
		out.set(
			picture.subarray(from, from + side * 4),
			(y * SCOPE_WIDTH + margin) * 4,
		);
	}
	return out;
}
