import { type ReactNode, useEffect, useRef, useState } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { LOUDNESS_PRESETS, LOUDNESS_TARGETS } from "@/generated/audio-fx";
import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";
import { useSound, useSoundApi, useSoundStore } from "../state/context";

// The ceiling the meters mark: a true peak above it is drawn in the colour of an error. The core owns the real
// ceiling (master.ceiling_dbtp); this is only where the bar changes colour.
const PEAK_WARN_DBTP = -1;

function Reading({
	label,
	value,
	unit,
	warn = false,
	testId,
}: {
	label: string;
	value: number | null | undefined;
	unit: string;
	warn?: boolean;
	testId: string;
}): ReactNode {
	return (
		<div className="flex flex-col rounded-md border border-border bg-surface px-2 py-1">
			<span className="text-xs text-muted-foreground">{label}</span>
			<span
				data-testid={testId}
				className={cn(
					"font-mono text-sm tabular-nums",
					warn && "text-destructive",
				)}
			>
				{value === null || value === undefined
					? "--"
					: `${value.toFixed(1)} ${unit}`}
			</span>
		</div>
	);
}

// The meters of the mix (SDD-026 section 6): momentary, short-term and integrated loudness, the true peak and the
// range, as the engine measured them. The browser draws the numbers; the playhead picks the point of the series.
function Meters(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const analysis = useSound((s) => s.analysis);
	const playhead = useSound((s) => s.playhead);
	const busy = useSound((s) => s.busy);
	const [custom, setCustom] = useState("");
	const revision = doc?.revision;

	// biome-ignore lint/correctness/useExhaustiveDependencies: the meters are measured again when the revision changes
	useEffect(() => {
		void store.getState().analyze();
	}, [store, revision]);

	if (doc === null) return null;
	const index = Math.floor((playhead / doc.sample_rate) * 10);
	const point =
		analysis?.series?.[Math.min(index, (analysis.series?.length ?? 1) - 1)];
	const loud = analysis?.loudness;
	const normalize = (args: Record<string, unknown>): void => {
		void store.getState().send([{ op: "loudness.normalize", args }]);
	};
	const target = Number(custom);

	return (
		<section
			aria-label={t("ui.sound.meters.title")}
			data-testid="sound-meters"
			className="flex flex-col gap-2 p-3"
		>
			<h3 className="text-sm font-semibold">{t("ui.sound.meters.title")}</h3>
			<div className="grid grid-cols-2 gap-2">
				<Reading
					label={t("ui.sound.meters.momentary")}
					value={point?.momentary}
					unit="LUFS"
					testId="sound-lufs-momentary"
				/>
				<Reading
					label={t("ui.sound.meters.short_term")}
					value={point?.short_term}
					unit="LUFS"
					testId="sound-lufs-short"
				/>
				<Reading
					label={t("ui.sound.meters.integrated")}
					value={loud?.integrated_lufs}
					unit="LUFS"
					testId="sound-lufs-integrated"
				/>
				<Reading
					label={t("ui.sound.meters.range")}
					value={loud?.lra}
					unit="LU"
					testId="sound-lra"
				/>
				<Reading
					label={t("ui.sound.meters.true_peak")}
					value={loud?.true_peak_dbtp}
					unit="dBTP"
					warn={(loud?.true_peak_dbtp ?? -99) > PEAK_WARN_DBTP}
					testId="sound-true-peak"
				/>
				<Reading
					label={t("ui.sound.meters.noise_floor")}
					value={loud?.noise_floor_dbfs}
					unit="dBFS"
					testId="sound-noise-floor"
				/>
			</div>
			<div className="flex flex-col gap-2 border-t border-border pt-2">
				<span className="text-xs font-medium">
					{t("ui.sound.normalize.title")}
				</span>
				<div className="flex flex-wrap gap-1">
					{LOUDNESS_PRESETS.map((preset) => (
						<Button
							key={preset}
							type="button"
							variant="outline"
							size="xs"
							disabled={busy}
							data-testid={`sound-normalize-${preset}`}
							onClick={() => normalize({ preset })}
						>
							{t(`ui.sound.normalize.preset_${preset}`, {
								lufs: LOUDNESS_TARGETS[preset] ?? 0,
							})}
						</Button>
					))}
				</div>
				<div className="flex items-end gap-2">
					<div className="flex w-40 flex-col gap-1">
						<FieldLabel
							htmlFor="sound-normalize-custom"
							label={t("ui.sound.normalize.custom")}
							help={t("ui.sound.normalize.custom_help")}
						/>
						<Input
							id="sound-normalize-custom"
							inputMode="decimal"
							placeholder={t("ui.sound.normalize.custom_ph")}
							value={custom}
							onChange={(event) => setCustom(event.target.value)}
						/>
					</div>
					<Button
						type="button"
						size="sm"
						disabled={busy || custom === "" || !Number.isFinite(target)}
						data-testid="sound-normalize-custom-apply"
						onClick={() => normalize({ target_lufs: target })}
					>
						{t("ui.sound.normalize.apply")}
					</Button>
				</div>
			</div>
		</section>
	);
}

// The colour of one cell of the spectrogram, from a byte of magnitude: dark to bright.
function cell(byte: number): [number, number, number] {
	const v = byte / 255;
	return [
		Math.round(255 * v ** 0.8),
		Math.round(200 * v ** 1.6),
		Math.round(120 * (1 - v) * v * 4),
	];
}

// The spectrogram of the whole mix, columns of bytes the engine computed; the browser only colours them.
function Spectrogram(): ReactNode {
	const t = useT();
	const api = useSoundApi();
	const doc = useSound((s) => s.doc);
	const canvas = useRef<HTMLCanvasElement>(null);
	const [state, setState] = useState<"loading" | "ready" | "missing">(
		"loading",
	);
	const soundId = doc?.sound_id;
	const revision = doc?.revision;

	// biome-ignore lint/correctness/useExhaustiveDependencies: a new revision draws a new spectrogram
	useEffect(() => {
		if (soundId === undefined) return;
		let live = true;
		setState("loading");
		api
			.spectrogram(soundId, { from: 0, until: 0, columns: 480, bins: 96 })
			.then((res) => {
				const el = canvas.current;
				const ctx = el?.getContext("2d");
				if (!live || el === null || ctx === null || ctx === undefined) return;
				const image = ctx.createImageData(res.columns, res.bins);
				res.data.forEach((column, x) => {
					const bytes = atob(column);
					for (let y = 0; y < res.bins; y++) {
						const [r, g, b] = cell(bytes.charCodeAt(y) || 0);
						// The lowest frequency is the bottom row.
						const at = ((res.bins - 1 - y) * res.columns + x) * 4;
						image.data[at] = r;
						image.data[at + 1] = g;
						image.data[at + 2] = b;
						image.data[at + 3] = 255;
					}
				});
				ctx.putImageData(image, 0, 0);
				setState("ready");
			})
			.catch(() => {
				if (live) setState("missing");
			});
		return () => {
			live = false;
		};
	}, [api, soundId, revision]);

	return (
		<section
			aria-label={t("ui.sound.spectrogram.title")}
			className="flex flex-col gap-1 border-t border-border p-3"
		>
			<h3 className="text-sm font-semibold">
				{t("ui.sound.spectrogram.title")}
			</h3>
			<canvas
				ref={canvas}
				width={480}
				height={96}
				role="img"
				aria-label={t("ui.sound.spectrogram.label")}
				data-testid="sound-spectrogram"
				data-state={state}
				className="h-24 w-full rounded-md bg-black"
			/>
			{state === "missing" && (
				<span className="text-xs text-muted-foreground">
					{t("ui.sound.spectrogram.missing")}
				</span>
			)}
		</section>
	);
}

export default function AnalysisPanel(): ReactNode {
	return (
		<>
			<Meters />
			<Spectrogram />
		</>
	);
}
