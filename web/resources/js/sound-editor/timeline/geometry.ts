// Where things are drawn on the time line: the conversions between samples of the document and pixels of the
// screen. This is presentation only, never an edit result (SDD-012 section 26): every position that leaves the
// editor goes out as a whole sample in a command, and the core decides what it means.

import type { SoundClip, SoundDocument } from "../api/types";

export const TRACK_HEIGHT = 84;
export const HEADER_WIDTH = 176;
export const RULER_HEIGHT = 28;
// The pointer must travel this far before a press on a clip is a drag.
export const DRAG_SLOP_PX = 3;
// The width of the handle at each edge of a clip: the 24 pixels of the minimum pointer target (WCAG 2.5.8).
export const EDGE_PX = 24;

// The width of the handles of one clip: a clip too narrow for two of them keeps a third of its width to be moved by
// (a wider zoom gives the whole target back).
export function edgeWidth(clipWidth: number): number {
	return Math.min(EDGE_PX, clipWidth / 3);
}

export function samplesToPx(
	sample: number,
	rate: number,
	zoom: number,
): number {
	return (sample / rate) * zoom;
}

export function pxToSamples(px: number, rate: number, zoom: number): number {
	return Math.max(0, Math.round((px / zoom) * rate));
}

export function clipBox(
	clip: SoundClip,
	rate: number,
	zoom: number,
): { left: number; width: number } {
	return {
		left: samplesToPx(clip.start, rate, zoom),
		width: Math.max(2, samplesToPx(clip.length, rate, zoom)),
	};
}

// The width of the whole time line: the length of the document and some room to drop a clip after the end.
export function timelineWidth(doc: SoundDocument, zoom: number): number {
	const seconds = doc.duration_ms / 1000;
	return Math.max(640, Math.ceil((seconds + 8) * zoom));
}

// A clip dragged by `dx` pixels: where it would start, in samples.
export function movedStart(
	start: number,
	dx: number,
	rate: number,
	zoom: number,
): number {
	return Math.max(0, start + Math.round((dx / zoom) * rate));
}

export function formatTime(sample: number, rate: number): string {
	const total = sample / rate;
	const minutes = Math.floor(total / 60);
	const seconds = total - minutes * 60;
	return `${minutes}:${seconds.toFixed(2).padStart(5, "0")}`;
}

// The distance between ruler ticks, in seconds, for a zoom.
export function tickSeconds(zoom: number): number {
	const wanted = 80 / zoom;
	for (const step of [0.1, 0.25, 0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300]) {
		if (step >= wanted) return step;
	}
	return 600;
}

// Seconds typed in a field, as whole samples of the document, and back: the unit of the field, not a result.
export function secondsToSamples(seconds: number, rate: number): number {
	return Math.max(0, Math.round(seconds * rate));
}

export function samplesToSeconds(sample: number, rate: number): number {
	return Math.round((sample / rate) * 1000) / 1000;
}

// The sample where a clip ends on the time line.
export function clipEnd(clip: SoundClip): number {
	return clip.start + clip.length;
}

// The speed of a clip is in thousandths in the core; the field shows percent.
export function speedToPercent(speed: number): number {
	return speed / 10;
}

export function percentToSpeed(percent: number): number {
	return Math.round(percent * 10);
}
