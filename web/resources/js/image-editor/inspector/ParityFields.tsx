import {
	AlignHorizontalSpaceBetween,
	AlignVerticalSpaceBetween,
	FlipHorizontal2,
	FlipVertical2,
	Plus,
	Trash2,
} from "lucide-react";
import { type ReactNode, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import type {
	Gradient,
	GradientStop,
	ImageDocument,
	Layer,
} from "../api/types";
import { useImage } from "../state/context";
import { useLibrary } from "../state/library";
import { type Tool, toolStore, useTool } from "../state/tool";
import ToolButton from "../toolbar/ToolButton";
import { ColorField, NumberField, Section, SelectField } from "./fields";
import { MAX_STOPS, nextStop, sameStops, withoutStop } from "./gradient";

// The fields epic 114 adds to the inspector (SDD-021 section 3.3): flip, gradient, the bend of a text, the sides of
// a polygon and a star, the equal spacing of three layers and more, and the tools of the brush and of the stamp.
// Every field sends one command; the answer of the server is what is shown next.

// Flip the layer across its own axes. Not for a group.
export function FlipFields({ layer }: { layer: Layer }): ReactNode {
	const t = useT();
	const send = useImage((s) => s.send);
	const locked = layer.locked === true;
	const flip = (key: "flip_x" | "flip_y") =>
		void send([
			{
				op: "layer.set_flip",
				args: { layer_id: layer.id, [key]: layer[key] !== true },
			},
		]);

	return (
		<Section title={t("ui.image.parity.flip.title")} testId="image-flip-fields">
			<div
				className="flex gap-1"
				role="toolbar"
				aria-label={t("ui.image.parity.flip.title")}
			>
				<ToolButton
					icon={FlipHorizontal2}
					label={t("ui.image.parity.flip.horizontal")}
					pressed={layer.flip_x === true}
					disabled={locked}
					onClick={() => flip("flip_x")}
					testId="image-flip-x"
				/>
				<ToolButton
					icon={FlipVertical2}
					label={t("ui.image.parity.flip.vertical")}
					pressed={layer.flip_y === true}
					disabled={locked}
					onClick={() => flip("flip_y")}
					testId="image-flip-y"
				/>
			</div>
		</Section>
	);
}

// The gradient of a shape, a fill or a text: its type, its angle and its colours. The stops are sent whole, so
// the server checks them as a list (2 to 8, never decreasing).
export function GradientFields({ layer }: { layer: Layer }): ReactNode {
	const t = useT();
	const send = useImage((s) => s.send);
	const library = useLibrary();
	const locked = layer.locked === true;
	const g = layer.gradient;
	const swatches = Object.entries(library.brand?.colors ?? {}).map(
		([name, value]) => ({ name, value }),
	);
	const set = (args: { [key: string]: unknown }) =>
		send([{ op: "layer.set_gradient", args: { layer_id: layer.id, ...args } }]);
	const setStops = (stops: GradientStop[]) => set({ stops });
	const fallback = layer.fill ?? "#FFFFFF";

	return (
		<Section
			title={t("ui.image.parity.gradient.title")}
			testId="image-gradient-fields"
			badge={
				g === undefined ? undefined : t(`ui.image.parity.gradient.${g.kind}`)
			}
		>
			<SelectField
				label={t("ui.image.parity.gradient.kind")}
				value={g?.kind ?? "none"}
				disabled={locked}
				testId="image-gradient-kind"
				options={[
					{ value: "none", label: t("ui.image.parity.gradient.none") },
					{ value: "linear", label: t("ui.image.parity.gradient.linear") },
					{ value: "radial", label: t("ui.image.parity.gradient.radial") },
				]}
				onCommit={(kind) => {
					if (kind === "none") {
						return send([
							{
								op: "layer.set_gradient",
								args: { layer_id: layer.id, clear: true },
							},
						]);
					}
					if (g === undefined) {
						return set({
							kind,
							stops: [
								{ offset: 0, color: fallback },
								{ offset: 1000, color: "#000000" },
							],
						});
					}
					return kind === g.kind ? undefined : set({ kind });
				}}
			/>
			{g !== undefined && (
				<GradientBody
					g={g}
					locked={locked}
					swatches={swatches}
					onAngle={(angle) => set({ angle })}
					onStops={setStops}
				/>
			)}
		</Section>
	);
}

function GradientBody({
	g,
	locked,
	swatches,
	onAngle,
	onStops,
}: {
	g: Gradient;
	locked: boolean;
	swatches: readonly { name: string; value: string }[];
	onAngle(angle: number): Promise<unknown>;
	onStops(stops: GradientStop[]): Promise<unknown>;
}): ReactNode {
	const t = useT();
	const change = (i: number, patch: Partial<GradientStop>) => {
		const next = g.stops.map((s, j) => (j === i ? { ...s, ...patch } : s));
		return sameStops(next, g.stops) ? undefined : onStops(next);
	};

	return (
		<>
			{g.kind === "linear" && (
				<NumberField
					label={t("ui.image.parity.gradient.angle")}
					value={g.angle ?? 0}
					unit="°"
					disabled={locked}
					testId="image-gradient-angle"
					onCommit={(angle) => onAngle(angle)}
				/>
			)}
			<div
				className="h-5 w-full rounded-md border border-input"
				aria-hidden="true"
				data-testid="image-gradient-preview"
				style={{
					background:
						g.kind === "radial"
							? `radial-gradient(circle, ${cssStops(g.stops)})`
							: `linear-gradient(${(g.angle ?? 0) + 90}deg, ${cssStops(g.stops)})`,
				}}
			/>
			{g.stops.map((stop, i) => (
				// The stops have no id: the order is the identity, and it changes only through the list.
				<div
					// biome-ignore lint/suspicious/noArrayIndexKey: a stop is its place in the list.
					key={i}
					className="flex flex-col gap-1"
					data-testid={`image-gradient-stop-${i}`}
				>
					<ColorField
						label={t("ui.image.parity.gradient.stop", { n: i + 1 })}
						value={stop.color}
						swatches={swatches}
						disabled={locked}
						testId={`image-gradient-color-${i}`}
						onCommit={(color) => change(i, { color })}
					/>
					<div className="flex items-end gap-1">
						<div className="min-w-0 flex-1">
							<NumberField
								label={t("ui.image.parity.gradient.offset")}
								value={stop.offset}
								unit="‰"
								disabled={locked}
								testId={`image-gradient-offset-${i}`}
								onCommit={(offset) => change(i, { offset })}
							/>
						</div>
						<Button
							type="button"
							variant="ghost"
							size="icon"
							disabled={locked || g.stops.length <= 2}
							aria-label={t("ui.image.parity.gradient.remove", { n: i + 1 })}
							data-testid={`image-gradient-remove-${i}`}
							onClick={() => void onStops(withoutStop(g.stops, i))}
						>
							<Trash2 aria-hidden="true" />
						</Button>
					</div>
				</div>
			))}
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={locked || g.stops.length >= MAX_STOPS}
				data-testid="image-gradient-add"
				onClick={() => void onStops(nextStop(g.stops))}
			>
				<Plus aria-hidden="true" />
				{t("ui.image.parity.gradient.add")}
			</Button>
		</>
	);
}

// The CSS of the stops, for the strip that shows the gradient. It draws what is stored and decides nothing.
export function cssStops(stops: readonly GradientStop[]): string {
	return stops.map((s) => `${s.color} ${s.offset / 10}%`).join(", ");
}

// The bend, the spacing and the pill of a text layer.
export function TextBendFields({ layer }: { layer: Layer }): ReactNode {
	const t = useT();
	const send = useImage((s) => s.send);
	const library = useLibrary();
	const locked = layer.locked === true;
	const style = layer.style ?? {};
	const swatches = Object.entries(library.brand?.colors ?? {}).map(
		([name, value]) => ({ name, value }),
	);
	const setText = (args: { [key: string]: unknown }) =>
		send([{ op: "layer.set_text", args: { layer_id: layer.id, ...args } }]);
	const setStyle = (patch: { [key: string]: unknown }) =>
		setText({ style: patch });

	return (
		<>
			<NumberField
				label={t("ui.image.parity.text.curve")}
				value={layer.curve_arc ?? 0}
				unit="°"
				disabled={locked}
				testId="image-field-curve"
				onCommit={(curve_arc) => setText({ curve_arc })}
			/>
			<NumberField
				label={t("ui.image.parity.text.spacing")}
				value={layer.letter_spacing ?? 0}
				unit="px"
				disabled={locked}
				testId="image-field-letter-spacing"
				onCommit={(letter_spacing) => setText({ letter_spacing })}
			/>
			<NumberField
				label={t("ui.image.parity.text.line_height")}
				value={style.line_height ?? 1.2}
				disabled={locked}
				testId="image-field-line-height"
				onCommit={(line_height) => setStyle({ line_height })}
			/>
			<ColorField
				label={t("ui.image.parity.text.pill")}
				value={style.background_color ?? ""}
				swatches={swatches}
				allowEmpty
				disabled={locked}
				testId="image-field-pill"
				onCommit={(background_color) =>
					setStyle({
						background_color: background_color === "" ? null : background_color,
					})
				}
			/>
			{style.background_color !== undefined && (
				<>
					<NumberField
						label={t("ui.image.parity.text.pill_padding")}
						value={Number(style.background_padding ?? 0)}
						unit="px"
						disabled={locked}
						testId="image-field-pill-padding"
						onCommit={(background_padding) => setStyle({ background_padding })}
					/>
					<NumberField
						label={t("ui.image.parity.text.pill_radius")}
						value={Number(style.background_radius ?? 0)}
						unit="px"
						disabled={locked}
						testId="image-field-pill-radius"
						onCommit={(background_radius) => setStyle({ background_radius })}
					/>
				</>
			)}
		</>
	);
}

// The sides of a polygon or a star and the inner size of a star or an arrow.
export function ShapeMembers({ layer }: { layer: Layer }): ReactNode {
	const t = useT();
	const send = useImage((s) => s.send);
	const locked = layer.locked === true;
	const set = (args: { [key: string]: unknown }) =>
		send([{ op: "layer.set_shape", args: { layer_id: layer.id, ...args } }]);
	const shape = layer.shape;

	return (
		<>
			{(shape === "polygon" || shape === "star") && (
				<NumberField
					label={t(
						shape === "star"
							? "ui.image.parity.shape.points"
							: "ui.image.parity.shape.sides",
					)}
					value={layer.sides ?? (shape === "star" ? 5 : 6)}
					disabled={locked}
					testId="image-field-sides"
					onCommit={(sides) => set({ sides })}
				/>
			)}
			{(shape === "star" || shape === "arrow") && (
				<NumberField
					label={t("ui.image.parity.shape.inner")}
					value={layer.inner_ratio ?? (shape === "star" ? 500 : 400)}
					unit="‰"
					disabled={locked}
					testId="image-field-inner-ratio"
					onCommit={(inner_ratio) => set({ inner_ratio })}
				/>
			)}
		</>
	);
}

// Equal spacing for three layers or more: one command, layer.distribute (SDD-021 section 3.3).
export function DistributeFields({
	doc,
	ids,
}: {
	doc: ImageDocument;
	ids: readonly string[];
}): ReactNode {
	const t = useT();
	const send = useImage((s) => s.send);
	const ready = ids.length >= 3 && doc.layers.length > 0;
	// The spacing mode is a setting of the screen, not of the document.
	const [mode, setMode] = useState<"edges" | "centers">("edges");
	const run = (axis: "horizontal" | "vertical") =>
		void send([
			{ op: "layer.distribute", args: { layer_ids: [...ids], axis, mode } },
		]);

	return (
		<Section
			title={t("ui.image.parity.distribute.title")}
			testId="image-distribute"
		>
			<div
				className="flex gap-1"
				role="toolbar"
				aria-label={t("ui.image.parity.distribute.title")}
			>
				<ToolButton
					icon={AlignHorizontalSpaceBetween}
					label={t("ui.image.parity.distribute.horizontal")}
					disabled={!ready}
					onClick={() => run("horizontal")}
					testId="image-distribute-h"
				/>
				<ToolButton
					icon={AlignVerticalSpaceBetween}
					label={t("ui.image.parity.distribute.vertical")}
					disabled={!ready}
					onClick={() => run("vertical")}
					testId="image-distribute-v"
				/>
			</div>
			<SelectField
				label={t("ui.image.parity.distribute.mode")}
				value={mode}
				testId="image-distribute-mode"
				options={[
					{ value: "edges", label: t("ui.image.parity.distribute.edges") },
					{ value: "centers", label: t("ui.image.parity.distribute.centers") },
				]}
				onCommit={(value) => {
					setMode(value === "centers" ? "centers" : "edges");
					return undefined;
				}}
			/>
			{!ready && (
				<p className="text-xs text-muted-foreground">
					{t("ui.image.parity.distribute.needs")}
				</p>
			)}
		</Section>
	);
}

// The tools of the canvas for an image layer: the brush mask and the spot heal.
export function PaintFields({ layer }: { layer: Layer }): ReactNode {
	const t = useT();
	const send = useImage((s) => s.send);
	const tool = useTool((s) => s.tool);
	const s = useTool((st) => st);
	const locked = layer.locked === true;
	const choose = (next: Tool) => toolStore.getState().setTool(next);
	const strokes =
		layer.mask?.kind === "strokes" ? (layer.mask.strokes?.length ?? 0) : 0;
	const stamps = layer.heal?.length ?? 0;

	return (
		<Section
			title={t("ui.image.parity.tool.title")}
			testId="image-paint-fields"
		>
			<SelectField
				label={t("ui.image.parity.tool.title")}
				value={tool}
				disabled={locked}
				testId="image-tool"
				options={[
					{ value: "select", label: t("ui.image.parity.tool.select") },
					{ value: "brush", label: t("ui.image.parity.tool.brush") },
					...(layer.kind === "image"
						? [{ value: "heal", label: t("ui.image.parity.tool.heal") }]
						: []),
				]}
				onCommit={(value) => {
					choose(
						value === "brush" ? "brush" : value === "heal" ? "heal" : "select",
					);
					return undefined;
				}}
			/>
			{tool === "brush" && (
				<>
					<SelectField
						label={t("ui.image.parity.tool.brush_mode")}
						value={s.brushMode}
						testId="image-brush-mode"
						options={[
							{ value: "reveal", label: t("ui.image.parity.tool.reveal") },
							{ value: "hide", label: t("ui.image.parity.tool.hide") },
						]}
						onCommit={(value) => {
							s.setBrush({ brushMode: value === "hide" ? "hide" : "reveal" });
							return undefined;
						}}
					/>
					<NumberField
						label={t("ui.image.parity.tool.radius")}
						value={s.brushRadius}
						unit="‰"
						testId="image-brush-radius"
						onCommit={(v) => {
							s.setBrush({ brushRadius: Math.min(Math.max(v, 1), 500) });
							return undefined;
						}}
					/>
					<NumberField
						label={t("ui.image.parity.tool.feather")}
						value={s.brushFeather}
						unit="‰"
						testId="image-brush-feather"
						onCommit={(v) => {
							s.setBrush({ brushFeather: Math.min(Math.max(v, 0), 500) });
							return undefined;
						}}
					/>
					<p className="text-xs text-muted-foreground">
						{t("ui.image.parity.tool.brush_hint")}
					</p>
				</>
			)}
			{tool === "heal" && (
				<>
					<NumberField
						label={t("ui.image.parity.tool.heal_radius")}
						value={s.healRadius}
						unit="px"
						testId="image-heal-radius"
						onCommit={(v) => {
							s.setHeal({ healRadius: Math.min(Math.max(v, 1), 512) });
							return undefined;
						}}
					/>
					<NumberField
						label={t("ui.image.parity.tool.heal_feather")}
						value={s.healFeather}
						unit="px"
						testId="image-heal-feather"
						onCommit={(v) => {
							s.setHeal({ healFeather: Math.max(v, 0) });
							return undefined;
						}}
					/>
					<p className="text-xs text-muted-foreground">
						{t("ui.image.parity.tool.heal_hint")}
					</p>
				</>
			)}
			{strokes > 0 && (
				<div className="flex items-center gap-2">
					<span className="flex-1 text-xs" data-testid="image-brush-count">
						{t("ui.image.parity.tool.strokes", { count: strokes })}
					</span>
					<Button
						type="button"
						variant="outline"
						size="sm"
						disabled={locked}
						data-testid="image-brush-clear"
						onClick={() =>
							void send([
								{ op: "layer.mask_clear", args: { layer_id: layer.id } },
							])
						}
					>
						{t("ui.image.parity.tool.brush_clear")}
					</Button>
				</div>
			)}
			{stamps > 0 && (
				<div className="flex items-center gap-2">
					<span className="flex-1 text-xs" data-testid="image-heal-count">
						{t("ui.image.parity.tool.stamps", { count: stamps })}
					</span>
					<Button
						type="button"
						variant="outline"
						size="sm"
						disabled={locked}
						data-testid="image-heal-reset"
						onClick={() =>
							void send([
								{
									op: "layer.spot_heal",
									args: { layer_id: layer.id, reset: true },
								},
							])
						}
					>
						{t("ui.image.parity.tool.heal_reset")}
					</Button>
				</div>
			)}
		</Section>
	);
}
