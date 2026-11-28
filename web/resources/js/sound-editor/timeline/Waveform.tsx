import { type ReactNode, useEffect, useRef, useState } from "react";

import { useT } from "@/lib/i18n";
import { useSoundApi } from "../state/context";

// The peaks of one clip, or of the mix, as the server computed them (SDD-026 section 9): one minimum and one
// maximum per pixel column. The browser only draws them.
export default function Waveform({
	soundId,
	revision,
	clipId,
	width,
	height,
	label,
}: {
	soundId: string;
	revision: number;
	clipId?: string;
	width: number;
	height: number;
	label: string;
}): ReactNode {
	const t = useT();
	const api = useSoundApi();
	const canvas = useRef<HTMLCanvasElement>(null);
	const [state, setState] = useState<"loading" | "ready" | "missing">(
		"loading",
	);
	const columns = Math.max(1, Math.min(8192, Math.floor(width)));

	// biome-ignore lint/correctness/useExhaustiveDependencies: `revision` is the cache key, a new revision draws a new picture
	useEffect(() => {
		let live = true;
		setState("loading");
		api
			.waveform(soundId, { from: 0, until: 0, buckets: columns, clipId })
			.then((peaks) => {
				const el = canvas.current;
				const ctx = el?.getContext("2d");
				if (!live || el === null || ctx === null || ctx === undefined) return;
				const mid = height / 2;
				ctx.clearRect(0, 0, columns, height);
				ctx.fillStyle = getComputedStyle(el).color;
				for (let x = 0; x < columns; x++) {
					const lo = (peaks.min[x] ?? 0) / 127;
					const hi = (peaks.max[x] ?? 0) / 127;
					const top = mid - hi * mid;
					ctx.fillRect(x, top, 1, Math.max(1, mid - lo * mid - top));
				}
				setState("ready");
			})
			.catch(() => {
				if (live) setState("missing");
			});
		return () => {
			live = false;
		};
	}, [api, soundId, revision, clipId, columns, height]);

	return (
		<canvas
			ref={canvas}
			width={columns}
			height={height}
			role="img"
			aria-label={label}
			data-testid="sound-waveform"
			data-state={state}
			title={state === "missing" ? t("ui.sound.waveform.missing") : undefined}
			className="pointer-events-none absolute inset-0 size-full text-accent-text opacity-80"
		/>
	);
}
