import type { SoundDocument } from "./api/types";

// What the page asks the preview for (SDD-026 section 5.1). It reads what the server said; it computes no mix.

// A sound with no clip has no render: the server answers E_INVALID_STATE to a preview of it.
export function hasMix(doc: SoundDocument | null): boolean {
	return doc?.document.tracks.some((track) => track.clips.length > 0) ?? false;
}

// Where the mix plays from under a take that starts at `seconds`, or null when there is nothing left to play there:
// a player that is told to play at its end starts again from zero.
export function mixStart(
	doc: SoundDocument | null,
	seconds: number,
): number | null {
	if (doc === null || !hasMix(doc)) return null;
	return seconds * 1000 < doc.duration_ms ? seconds : null;
}
