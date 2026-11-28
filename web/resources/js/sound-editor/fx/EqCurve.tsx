import { type ReactNode, useEffect, useRef, useState } from "react";

import { EQ_BANDS, FX_KINDS } from "@/generated/audio-fx";
import { useT } from "@/lib/i18n";
import type { SoundFx } from "../api/types";
import { useSound, useSoundApi, useSoundStore } from "../state/context";

const W = 280;
const H = 120;
const F_MIN = 20;
const F_MAX = 20000;
const DB_RANGE = 24;

const paramOf = (
	name: string,
): { min: number; max: number; default: number } | undefined =>
	FX_KINDS.find((k) => k.kind === "eq")?.params.find((p) => p.name === name);

// A frequency on the log axis of the curve, and back: presentation only.
const hzToX = (hz: number): number =>
	(Math.log(hz / F_MIN) / Math.log(F_MAX / F_MIN)) * W;
const xToHz = (x: number): number =>
	F_MIN * (F_MAX / F_MIN) ** (Math.min(W, Math.max(0, x)) / W);
const dbToY = (db: number): number => H / 2 - (db / DB_RANGE) * (H / 2);
const yToDb = (y: number): number =>
	((H / 2 - Math.min(H, Math.max(0, y))) / (H / 2)) * DB_RANGE;

// The response of one equaliser as the engine computes it (SDD-026 section 5), with a handle per band: dragging a
// handle sets the frequency and the gain of the band, as one command when it is let go.
export default function EqCurve({ fx }: { fx: SoundFx }): ReactNode {
	const t = useT();
	const api = useSoundApi();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const [curve, setCurve] = useState<{ f: number[]; db: number[] } | null>(
		null,
	);
	const [drag, setDrag] = useState<{
		band: number;
		x: number;
		y: number;
	} | null>(null);
	const svg = useRef<SVGSVGElement>(null);
	const soundId = doc?.sound_id;
	const revision = doc?.revision;

	// biome-ignore lint/correctness/useExhaustiveDependencies: the curve is asked again when the revision changes
	useEffect(() => {
		if (soundId === undefined) return;
		let live = true;
		api
			.analyze(soundId, { fxId: fx.id })
			.then((res) => {
				if (live && res.response !== undefined && res.frequency !== undefined)
					setCurve({ f: res.frequency, db: res.response });
			})
			.catch(() => {
				if (live) setCurve(null);
			});
		return () => {
			live = false;
		};
	}, [api, soundId, revision, fx.id]);

	const value = (name: string): number =>
		fx.params?.[name] ?? paramOf(name)?.default ?? 0;
	const path =
		curve === null
			? ""
			: curve.f
					.map(
						(hz, i) =>
							`${i === 0 ? "M" : "L"}${hzToX(hz).toFixed(1)},${dbToY(curve.db[i] ?? 0).toFixed(1)}`,
					)
					.join(" ");

	const local = (event: React.PointerEvent): { x: number; y: number } => {
		const box = svg.current?.getBoundingClientRect();
		return {
			x: ((event.clientX - (box?.left ?? 0)) / (box?.width ?? W)) * W,
			y: ((event.clientY - (box?.top ?? 0)) / (box?.height ?? H)) * H,
		};
	};

	const release = (): void => {
		if (drag === null) return;
		const band = drag.band;
		setDrag(null);
		void store.getState().send([
			{
				op: "fx.set",
				args: {
					fx_id: fx.id,
					params: {
						[`b${band}_hz`]: Math.round(xToHz(drag.x)),
						[`b${band}_gain_db`]: Math.round(yToDb(drag.y) * 10) / 10,
					},
				},
			},
		]);
	};

	return (
		<svg
			ref={svg}
			viewBox={`0 0 ${W} ${H}`}
			role="img"
			aria-label={t("ui.sound.eq.curve")}
			data-testid="sound-eq-curve"
			className="w-full rounded-md border border-border bg-surface-sunken"
			onPointerMove={(event) => {
				if (drag !== null) setDrag({ ...drag, ...local(event) });
			}}
			onPointerUp={release}
		>
			<line x1={0} x2={W} y1={H / 2} y2={H / 2} className="stroke-border" />
			<path d={path} className="fill-none stroke-accent" strokeWidth={2} />
			{Array.from({ length: EQ_BANDS }, (_, i) => i + 1).map((band) => {
				const x = drag?.band === band ? drag.x : hzToX(value(`b${band}_hz`));
				const y =
					drag?.band === band ? drag.y : dbToY(value(`b${band}_gain_db`));
				return (
					<circle
						key={band}
						cx={x}
						cy={y}
						r={6}
						tabIndex={0}
						role="slider"
						aria-label={t("ui.sound.eq.band", { band })}
						aria-valuenow={value(`b${band}_gain_db`)}
						data-testid={`sound-eq-band-${band}`}
						className="cursor-grab fill-background stroke-accent"
						strokeWidth={2}
						onPointerDown={(event) => {
							event.currentTarget.setPointerCapture(event.pointerId);
							setDrag({ band, x, y });
						}}
					/>
				);
			})}
		</svg>
	);
}
