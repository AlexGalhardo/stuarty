import type { GradientStop } from "../api/types";

// The list of the stops of a gradient the inspector edits (SDD-021 section 3.3): 2 to 8, the offsets in thousandths
// and never decreasing. The screen only builds the list it sends; the server checks it.

export const MAX_STOPS = 8;

// The list without the stop at `index`; never fewer than two stops.
export function withoutStop(
	stops: readonly GradientStop[],
	index: number,
): GradientStop[] {
	if (stops.length <= 2) return [...stops];
	return stops.filter((_, i) => i !== index);
}

// The list with one more stop in the widest gap, halfway between its neighbours and with the colour of the stop
// before it. A list that is full is returned as it is.
export function nextStop(stops: readonly GradientStop[]): GradientStop[] {
	if (stops.length >= MAX_STOPS) return [...stops];
	let widest = 0;
	let at = 0;
	for (let i = 0; i + 1 < stops.length; i++) {
		const gap = (stops[i + 1]?.offset ?? 0) - (stops[i]?.offset ?? 0);
		if (gap > widest) {
			widest = gap;
			at = i;
		}
	}
	const before = stops[at];
	const after = stops[at + 1];
	if (before === undefined || after === undefined) return [...stops];
	const added: GradientStop = {
		offset: Math.round((before.offset + after.offset) / 2),
		color: before.color,
	};
	return [...stops.slice(0, at + 1), added, ...stops.slice(at + 1)];
}

export function sameStops(
	a: readonly GradientStop[],
	b: readonly GradientStop[],
): boolean {
	return (
		a.length === b.length &&
		a.every((s, i) => s.offset === b[i]?.offset && s.color === b[i]?.color)
	);
}
