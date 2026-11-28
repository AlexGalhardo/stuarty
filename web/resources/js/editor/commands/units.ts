// Time strings and their display (SDD-012 section 12.2). This file and
// ui/TimeField.tsx are the only places that handle time values (rule R5): the
// core parses and rounds, the browser only checks the shape of what was typed
// and appends the unit (rule T8: a bare number never leaves the browser).

import type { Word as CaptionWord } from "@/generated/timeline";

import type { SpeedEasing } from "../api/types";

export type TimeUnit = "s" | "f";

import { formatTime, type TimeDisplay } from "../ui/timeFormat";

export { formatSeconds, formatTime } from "../ui/timeFormat";
export type { TimeDisplay };

export const DEFAULT_TIME_UNIT: TimeUnit = "s";

export type NormalizedTime = { ok: true; value: string } | { ok: false };

const SECONDS = /^\d+(?:\.\d+)?s$/;
const FRAMES = /^\d+f$/;
const BARE_DECIMAL = /^\d+(?:\.\d+)?$/;
const BARE_INTEGER = /^\d+$/;
// HH:MM:SS.mmm or MM:SS.mmm, minutes and seconds below 60 (SDD-002 A.4).
const TIMECODE = /^(?:(\d{1,2}):)?(\d{1,2}):(\d{1,2})(?:\.\d+)?$/;

// The decimal comma of pt-BR (D-030): replaced by a point before the text is
// checked. Any other locale passes the text through, so `12,5` stays invalid.
export function localizeDecimalInput(raw: string, locale: string): string {
	return locale.toLowerCase().startsWith("pt") ? raw.replace(",", ".") : raw;
}

function validTimecode(text: string): boolean {
	const match = TIMECODE.exec(text);
	if (match === null) return false;
	const [, hours, minutes, seconds] = match;
	if (Number(seconds) >= 60) return false;
	return hours === undefined || Number(minutes) < 60;
}

// A pure string function: trim, check the shape against the three forms of
// SDD-002 A.4, append the default unit to a bare number. It does not convert
// to frames; the core parses and rounds. A decimal with the unit `f`, an empty
// string, a sign, a space inside and a fourth timecode part are rejected.
export function normalizeTimeInput(
	raw: string,
	defaultUnit: TimeUnit = DEFAULT_TIME_UNIT,
): NormalizedTime {
	const text = raw.trim();
	if (text === "") return { ok: false };
	if (SECONDS.test(text) || FRAMES.test(text)) return { ok: true, value: text };
	if (text.includes(":")) {
		return validTimecode(text) ? { ok: true, value: text } : { ok: false };
	}
	if (defaultUnit === "f") {
		return BARE_INTEGER.test(text)
			? { ok: true, value: `${text}f` }
			: { ok: false };
	}
	return BARE_DECIMAL.test(text)
		? { ok: true, value: `${text}s` }
		: { ok: false };
}

// The frame a typed time names, for seeking the playhead: the same three forms as
// `normalizeTimeInput`, a bare number read in the default unit. A seek is a position of the view; the
// core still parses every time it is sent (rule T8). Null when the text is not a time.
export function timeToFrame(
	raw: string,
	fps: { num: number; den: number },
	defaultUnit: TimeUnit = DEFAULT_TIME_UNIT,
): number | null {
	const normalized = normalizeTimeInput(raw, defaultUnit);
	if (!normalized.ok) return null;
	const text = normalized.value;
	if (FRAMES.test(text)) return Number.parseInt(text, 10);
	const seconds = text.includes(":")
		? text.split(":").reduce((total, part) => total * 60 + Number(part), 0)
		: Number.parseFloat(text);
	return Math.round((seconds * fps.num) / fps.den);
}

export interface TimedItem {
	start: number;
	duration: number;
	source_in?: number;
}

// Whether the item ends after `frame` (its end is the first frame after it) and
// whether it starts at or after `frame`: the tests of the timeline window,
// which compares and displays nothing else.
export const endsAfter = (item: TimedItem, frame: number): boolean =>
	item.start + item.duration > frame;
export const startsAtOrAfter = (item: TimedItem, frame: number): boolean =>
	item.start >= frame;

// How far the item starts from `frame`, to choose the clips of a row that the
// accessibility tree lists; it orders and displays nothing else.
export const startDistance = (item: TimedItem, frame: number): number =>
	Math.abs(item.start - frame);

type Fps = { num: number; den: number };

// The frame rate of the document as a rational; a project without `fps` runs
// at 30 (SDD-001 settings defaults). The generated type of `num` is loose.
export function fpsOf(rate: unknown): Fps {
	if (typeof rate === "object" && rate !== null) {
		const { num, den } = rate as { num?: unknown; den?: unknown };
		if (
			typeof num === "number" &&
			typeof den === "number" &&
			num > 0 &&
			den > 0
		)
			return { num, den };
	}
	return { num: 30, den: 1 };
}

// The read-only and derived times of the inspector (SDD-012 section 12.1): the
// panels call these and do no arithmetic of their own (rule R5). The end is
// the first frame after the item.
export const displayStart = (
	item: TimedItem,
	fps: Fps,
	mode: TimeDisplay,
): string => formatTime(item.start, fps, mode);

export const displayEnd = (
	item: TimedItem,
	fps: Fps,
	mode: TimeDisplay,
): string => formatTime(item.start + item.duration, fps, mode);

export const displayDuration = (
	item: TimedItem,
	fps: Fps,
	mode: TimeDisplay,
): string => formatTime(item.duration, fps, mode);

export const displayInPoint = (
	item: TimedItem,
	fps: Fps,
	mode: TimeDisplay,
): string => formatTime(item.source_in ?? 0, fps, mode);

export interface WordSegment {
	index: number;
	text: string;
	// Pixels from the left edge of the item, and the width in pixels.
	left: number;
	width: number;
}

// A caption shows one segment per word when it is wider than 120 px and the
// zoom is at least 0.5 px per frame (SDD-012 section 7.4); otherwise none, and
// the caller draws one block with the word count. `start` of a word is relative
// to the caption. A display of the read model, decoration only (section 1.3).
export function captionWordSegments(
	item: { duration: number; words?: readonly CaptionWord[] },
	ppf: number,
): WordSegment[] {
	if (item.words === undefined || ppf < 0.5 || item.duration * ppf <= 120) {
		return [];
	}
	return item.words.map((word, index) => ({
		index,
		text: word.text,
		left: word.start * ppf,
		width: Math.max(word.duration * ppf, 1),
	}));
}

// The timeline frame of a caption word: its start is relative to the caption.
// Where the find bar puts the playhead; a position to show, not an edit result.
export function wordFrame(itemStart: number, wordStart: number): number {
	return itemStart + wordStart;
}

// A stored fraction as the number the speed fields and the curve chart use.
export function ratioValue(ratio: { num: number; den: number }): number {
	return ratio.num / ratio.den;
}

// The range of the asset that a clip plays, in milliseconds, with half a second of slack on both sides: what a
// video analysis of the clip reads (SDD-004 section 3.19). The service clamps the end to the asset.
export function sourceRangeMs(
	item: {
		source_in?: number;
		duration: number;
		speed?: { num: number; den: number };
	},
	rate: unknown,
): { start_ms: number; end_ms: number; at_ms: number } {
	const fps = fpsOf(rate);
	const speed = item.speed === undefined ? 1 : ratioValue(item.speed);
	const ms = (frames: number): number =>
		Math.round((frames * 1000 * fps.den) / fps.num);
	const from = item.source_in ?? 0;
	return {
		start_ms: Math.max(ms(from) - 500, 0),
		end_ms: ms(from + Math.ceil(item.duration * speed)) + 500,
		at_ms: ms(from),
	};
}

// The easing of a segment of a speed ramp at `x`, 0 to 1 (SDD-004 section 3.11).
export function speedEase(easing: SpeedEasing | undefined, x: number): number {
	switch (easing) {
		case "ease_in":
			return x ** 3;
		case "ease_out":
			return 1 - (1 - x) ** 3;
		case "ease_in_out":
			return x <= 0.5 ? 4 * x ** 3 : 1 - 4 * (1 - x) ** 3;
		default:
			return x;
	}
}

// The speed a ramp draft shows at `x` (0 to 1) of the way from one point to the
// next, for the chart of the curve editor.
export function rampSpeed(
	from: { speed: number; easing?: SpeedEasing },
	to: { speed: number },
	x: number,
): number {
	return from.speed + (to.speed - from.speed) * speedEase(from.easing, x);
}

// Where a speed is on the chart of a ramp, 0 at `lowest` and 1 at `highest`: a
// logarithmic scale, so half and double are as far from 1x.
export function rampLevel(
	speed: number,
	lowest: number,
	highest: number,
): number {
	const kept = Math.min(Math.max(speed, lowest), highest);
	return Math.log2(kept / lowest) / Math.log2(highest / lowest);
}

// The speed as the number the field shows: "1.5", "1" at normal speed.
export function speedText(speed?: { num: number; den: number }): string {
	if (speed === undefined) return "1";
	return String(Number((speed.num / speed.den).toFixed(3)));
}

// The speed badge of a clip (SDD-012 section 7.4): "1.5x", nothing at 1.
export function speedLabel(speed?: {
	num: number;
	den: number;
}): string | null {
	if (speed === undefined || speed.num === speed.den) return null;
	return `${Number((speed.num / speed.den).toFixed(2))}x`;
}

// The order of items on the timeline: earlier start first.
export const byStart = (a: { start: number }, b: { start: number }): number =>
	a.start - b.start;
