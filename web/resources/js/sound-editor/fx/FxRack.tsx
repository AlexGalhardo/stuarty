import { ArrowDown, ArrowUp, Trash2 } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { FX_KINDS, FX_PRESETS, type FxParamSpec } from "@/generated/audio-fx";
import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";
import type { SoundFx } from "../api/types";
import { useSound, useSoundStore } from "../state/context";
import EqCurve from "./EqCurve";

function specsOf(kind: string): readonly FxParamSpec[] {
	return FX_KINDS.find((k) => k.kind === kind)?.params ?? [];
}

// The translation key of a parameter: the bands of the equaliser (b1_hz to b6_q) share one text with their number.
export function paramKey(name: string): { key: string; band: number } {
	const match = /^b(\d)_(.+)$/.exec(name);
	return match === null
		? { key: name, band: 0 }
		: { key: `band_${match[2]}`, band: Number(match[1]) };
}

// One parameter as a slider: the value is drafted while the pointer moves and sent as one command when it is let
// go, so a drag is one undo step. The range is the core one (the generated catalogue), never a copy.
function Param({ fx, spec }: { fx: SoundFx; spec: FxParamSpec }): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const stored = fx.params?.[spec.name] ?? spec.default;
	const [draft, setDraft] = useState(stored);
	useEffect(() => setDraft(stored), [stored]);
	const step = (spec.max - spec.min) / 200;
	const commit = (): void => {
		if (draft === stored) return;
		void store.getState().send([
			{
				op: "fx.set",
				args: { fx_id: fx.id, params: { [spec.name]: draft } },
			},
		]);
	};

	const { key, band } = paramKey(spec.name);
	const label = t(`ui.sound.fx.param.${key}`, { band });
	const id = `sound-param-${fx.id}-${spec.name}`;

	return (
		<div className="flex items-center gap-2 text-xs">
			<FieldLabel
				htmlFor={id}
				label={label}
				help={t(`ui.sound.fx.param_help.${key}`)}
				className="w-32 shrink-0"
				labelClassName="truncate text-xs"
			/>
			<input
				id={id}
				type="range"
				min={spec.min}
				max={spec.max}
				step={step}
				value={draft}
				aria-label={label}
				data-testid={`sound-param-${spec.name}`}
				className="min-w-0 flex-1"
				onChange={(event) => setDraft(Number(event.target.value))}
				onPointerUp={commit}
				onKeyUp={commit}
				onBlur={commit}
			/>
			<span className="w-16 shrink-0 text-right font-mono tabular-nums">
				{draft.toFixed(spec.max - spec.min > 50 ? 0 : 2)} {spec.unit}
			</span>
		</div>
	);
}

function FxRow({
	fx,
	index,
	count,
}: {
	fx: SoundFx;
	index: number;
	count: number;
}): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const [open, setOpen] = useState(false);
	const send = (op: string, args: Record<string, unknown>): void => {
		void store.getState().send([{ op, args }]);
	};
	const specs = specsOf(fx.kind).filter((s) => !/^b\d_type$/.test(s.name));

	return (
		<li
			data-testid="sound-fx"
			data-fx-kind={fx.kind}
			className={cn(
				"rounded-md border border-border bg-surface p-2",
				!fx.enabled && "opacity-60",
			)}
		>
			<div className="flex items-center gap-1">
				<Switch
					checked={fx.enabled}
					aria-label={t("ui.sound.fx.enable", {
						kind: t(`ui.sound.fx.kind_${fx.kind}`),
					})}
					onCheckedChange={(enabled) =>
						send("fx.set", { fx_id: fx.id, enabled })
					}
				/>
				<button
					type="button"
					aria-expanded={open}
					className="min-w-0 flex-1 truncate text-left text-sm font-medium"
					onClick={() => {
						setOpen(!open);
						store.getState().select({ fxId: fx.id });
					}}
				>
					{t(`ui.sound.fx.kind_${fx.kind}`)}
				</button>
				<Button
					type="button"
					variant="ghost"
					size="icon-xs"
					aria-label={t("ui.sound.fx.up")}
					disabled={index === 0}
					onClick={() => send("fx.move", { fx_id: fx.id, index: index - 1 })}
				>
					<ArrowUp aria-hidden="true" />
				</Button>
				<Button
					type="button"
					variant="ghost"
					size="icon-xs"
					aria-label={t("ui.sound.fx.down")}
					disabled={index === count - 1}
					onClick={() => send("fx.move", { fx_id: fx.id, index: index + 1 })}
				>
					<ArrowDown aria-hidden="true" />
				</Button>
				<Button
					type="button"
					variant="ghost"
					size="icon-xs"
					aria-label={t("ui.sound.fx.remove")}
					onClick={() => send("fx.remove", { fx_id: fx.id })}
				>
					<Trash2 aria-hidden="true" />
				</Button>
			</div>
			{open && (
				<div className="mt-2 flex flex-col gap-1">
					{fx.kind === "eq" && <EqCurve fx={fx} />}
					{specs.map((spec) => (
						<Param key={spec.name} fx={fx} spec={spec} />
					))}
				</div>
			)}
		</li>
	);
}

// The effect rack of a track or of the master (SDD-026 section 5): the chain in order, each effect with its
// switch, its place in the chain and its parameters, and the presets that replace the chain. Every control sends
// one command; the order and the values are the core ones.
export default function FxRack(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const trackId = useSound((s) => s.selection.trackId);
	const [kind, setKind] = useState("eq");
	const [preset, setPreset] = useState(FX_PRESETS[0] ?? "");
	if (doc === null) return null;

	const tracks = doc.document.tracks;
	const track = tracks.find((tr) => tr.id === trackId);
	const target = track?.id ?? "master";
	const chain = track === undefined ? doc.document.master.fx : track.fx;
	const list = chain ?? [];
	const run = (op: string, args: Record<string, unknown>): void => {
		void store.getState().send([{ op, args: { target, ...args } }]);
	};

	return (
		<section
			aria-label={t("ui.sound.fx.title")}
			data-testid="sound-fx-rack"
			className="flex flex-col gap-2 p-3"
		>
			<h3 className="text-sm font-semibold">{t("ui.sound.fx.title")}</h3>
			<fieldset className="m-0 flex min-w-0 flex-wrap gap-1 border-0 p-0">
				<legend className="sr-only">{t("ui.sound.fx.target")}</legend>
				<Button
					type="button"
					size="xs"
					variant={track === undefined ? "default" : "outline"}
					aria-pressed={track === undefined}
					onClick={() =>
						store.getState().select({ trackId: null, clipId: null })
					}
				>
					{t("ui.sound.fx.master")}
				</Button>
				{tracks.map((tr) => (
					<Button
						key={tr.id}
						type="button"
						size="xs"
						variant={tr.id === target ? "default" : "outline"}
						aria-pressed={tr.id === target}
						onClick={() =>
							store.getState().select({ trackId: tr.id, clipId: null })
						}
					>
						{tr.name}
					</Button>
				))}
			</fieldset>
			<ul className="m-0 flex list-none flex-col gap-2 p-0">
				{list.map((fx, index) => (
					<FxRow key={fx.id} fx={fx} index={index} count={list.length} />
				))}
			</ul>
			{list.length === 0 && (
				<p className="text-xs text-muted-foreground">
					{t("ui.sound.fx.empty")}
				</p>
			)}
			<div className="flex items-center gap-1">
				<select
					aria-label={t("ui.sound.fx.kind")}
					value={kind}
					data-testid="sound-fx-kind"
					className="h-7 min-w-0 flex-1 rounded-lg border border-input bg-background px-2 text-sm"
					onChange={(event) => setKind(event.target.value)}
				>
					{FX_KINDS.map((k) => (
						<option key={k.kind} value={k.kind}>
							{t(`ui.sound.fx.kind_${k.kind}`)}
						</option>
					))}
				</select>
				<Button
					type="button"
					size="xs"
					data-testid="sound-fx-add"
					onClick={() => run("fx.add", { kind })}
				>
					{t("ui.sound.fx.add")}
				</Button>
			</div>
			<div className="flex items-center gap-1">
				<select
					aria-label={t("ui.sound.fx.preset")}
					value={preset}
					data-testid="sound-fx-preset"
					className="h-7 min-w-0 flex-1 rounded-lg border border-input bg-background px-2 text-sm"
					onChange={(event) => setPreset(event.target.value)}
				>
					{FX_PRESETS.map((p) => (
						<option key={p} value={p}>
							{t(`ui.sound.fx.preset_${p}`)}
						</option>
					))}
				</select>
				<Button
					type="button"
					size="xs"
					variant="outline"
					data-testid="sound-fx-apply-preset"
					onClick={() => run("fx.apply_preset", { preset })}
				>
					{t("ui.sound.fx.apply_preset")}
				</Button>
			</div>
		</section>
	);
}
