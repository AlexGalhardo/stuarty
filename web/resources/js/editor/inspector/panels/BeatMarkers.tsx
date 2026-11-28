import { type ReactNode, useState } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/lib/i18n";
import {
	BEATS_PER_CLIP,
	type BeatsPerClip,
	markBeatsOperations,
	TRANSITION_KINDS,
	type TransitionKind,
} from "../../commands/builders";
import { useActions, useCanEdit } from "../../commands/useActions";
import { useCommandsExposed } from "../../commands/useExposedCommands";
import { useDocumentState } from "../../state/EditorContext";
import NumberField from "../fields/NumberField";
import SelectField from "../fields/SelectField";
import ToggleField from "../fields/ToggleField";
import Section from "../Section";

// The Beat markers section of an audio item (SDD-012 section 12.1, BETA): which
// beats to mark and one button that sends `audio.mark_beats`. The beats come
// from the analysis of the asset, supplied by the service; the markers the core
// writes are drawn as ticks on the item (`MarkerTicks`).
export default function BeatMarkers({ itemId }: { itemId: string }): ReactNode {
	const t = useT();
	const actions = useActions();
	const canEdit = useCanEdit();
	const exposed = useCommandsExposed("audio.mark_beats");
	const count = useDocumentState(
		(s) => s.document?.items[itemId]?.markers?.length ?? 0,
	);
	const [every, setEvery] = useState(1);
	const [label, setLabel] = useState("");
	const [replace, setReplace] = useState(true);
	const [busy, setBusy] = useState(false);
	const [perClip, setPerClip] = useState<BeatsPerClip>(1);
	const [transition, setTransition] = useState<TransitionKind>();
	if (!exposed) return null;
	return (
		<Section title={t("ui.editor.audio.beats_title")}>
			<NumberField
				label={t("ui.editor.audio.beats_every")}
				stored={String(every)}
				disabled={!canEdit}
				step={1}
				min={1}
				max={64}
				commit={async (value) => {
					setEvery(Math.round(value));
					return { ok: true };
				}}
			/>
			<div className="flex flex-col gap-1">
				<FieldLabel
					htmlFor={`beats-label-${itemId}`}
					label={t("ui.editor.audio.beats_label")}
					help={t("ui.help.g5.beats_label_help")}
					className="text-xs"
				/>
				<Input
					id={`beats-label-${itemId}`}
					value={label}
					maxLength={60}
					placeholder={t("ui.help.g5.beats_label_ph")}
					disabled={!canEdit}
					className="h-8"
					onChange={(event) => setLabel(event.target.value)}
				/>
			</div>
			<ToggleField
				label={t("ui.editor.audio.beats_replace")}
				stored={replace}
				disabled={!canEdit}
				commit={async (next) => {
					setReplace(next);
					return { ok: true };
				}}
			/>
			<p className="text-xs text-muted-foreground">
				{t("ui.editor.audio.beats_count", { count })}
			</p>
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={!canEdit || busy}
				onClick={async () => {
					setBusy(true);
					try {
						await actions.runOperations(
							markBeatsOperations(itemId, { every, label, replace }),
						);
					} finally {
						setBusy(false);
					}
				}}
			>
				{t("ui.editor.audio.beats_apply")}
			</Button>
			<SelectField
				label={t("ui.editor.audio.snap_every")}
				stored={String(perClip)}
				disabled={!canEdit}
				options={BEATS_PER_CLIP.map((beats) => ({
					value: String(beats),
					label: String(beats),
				}))}
				commit={async (value) => {
					setPerClip(
						BEATS_PER_CLIP.find((beats) => String(beats) === value) ?? 1,
					);
					return { ok: true };
				}}
			/>
			<SelectField
				label={t("ui.editor.audio.snap_transition")}
				stored={transition ?? ""}
				disabled={!canEdit}
				options={[
					{ value: "", label: t("ui.editor.transitions.none") },
					...TRANSITION_KINDS.map((kind) => ({
						value: kind,
						label: t(`ui.editor.transitions.kind.${kind}`),
					})),
				]}
				commit={async (value) => {
					setTransition(TRANSITION_KINDS.find((kind) => kind === value));
					return { ok: true };
				}}
			/>
			<Button
				type="button"
				variant="outline"
				size="sm"
				disabled={!canEdit || busy || count < 2}
				data-snap-to-beats
				onClick={async () => {
					setBusy(true);
					try {
						await actions.snapToBeats({
							referenceId: itemId,
							every: perClip,
							transition,
						});
					} finally {
						setBusy(false);
					}
				}}
			>
				{t("ui.editor.audio.snap_to_beats")}
			</Button>
		</Section>
	);
}
