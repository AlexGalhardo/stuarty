import { type ReactNode, useEffect, useState } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/lib/i18n";
import { useSound, useSoundStore } from "../state/context";
import {
	percentToSpeed,
	samplesToSeconds,
	secondsToSamples,
	speedToPercent,
} from "../timeline/geometry";

// A number the person types: it is sent as one command when the field loses focus or Enter is pressed. What the
// value means, and whether it is valid, is the core answer.
function NumberField({
	id,
	label,
	help,
	placeholder,
	value,
	onCommit,
}: {
	id: string;
	label: string;
	help: string;
	placeholder: string;
	value: number;
	onCommit(value: number): void;
}): ReactNode {
	const [draft, setDraft] = useState(String(value));
	useEffect(() => setDraft(String(value)), [value]);
	const commit = (): void => {
		const n = Number(draft);
		if (draft.trim() !== "" && Number.isFinite(n) && n !== value) onCommit(n);
		else setDraft(String(value));
	};
	return (
		<div className="flex flex-col gap-1">
			<FieldLabel htmlFor={id} label={label} help={help} />
			<Input
				id={id}
				inputMode="decimal"
				placeholder={placeholder}
				value={draft}
				onChange={(event) => setDraft(event.target.value)}
				onBlur={commit}
				onKeyDown={(event) => event.key === "Enter" && commit()}
			/>
		</div>
	);
}

function TextField({
	id,
	label,
	help,
	placeholder,
	value,
	onCommit,
}: {
	id: string;
	label: string;
	help: string;
	placeholder: string;
	value: string;
	onCommit(value: string): void;
}): ReactNode {
	const [draft, setDraft] = useState(value);
	useEffect(() => setDraft(value), [value]);
	const commit = (): void => {
		if (draft.trim() !== "" && draft !== value) onCommit(draft);
		else setDraft(value);
	};
	return (
		<div className="flex flex-col gap-1">
			<FieldLabel htmlFor={id} label={label} help={help} />
			<Input
				id={id}
				placeholder={placeholder}
				value={draft}
				onChange={(event) => setDraft(event.target.value)}
				onBlur={commit}
				onKeyDown={(event) => event.key === "Enter" && commit()}
			/>
		</div>
	);
}

// The properties of what is selected: a clip (gain, fades, speed, direction), a track (name, gain, pan) or, with
// nothing selected, the master (the target loudness and the ceiling). Each field sends one command.
export default function Inspector(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const selection = useSound((s) => s.selection);
	if (doc === null) return null;

	const rate = doc.sample_rate;
	const tracks = doc.document.tracks;
	const track = tracks.find((tr) => tr.id === selection.trackId);
	const clip = tracks
		.flatMap((tr) => tr.clips)
		.find((c) => c.id === selection.clipId);
	const send = (op: string, args: Record<string, unknown>): void => {
		void store.getState().send([{ op, args }]);
	};

	return (
		<section
			aria-label={t("ui.sound.inspector.title")}
			data-testid="sound-inspector"
			className="flex flex-col gap-3 p-3"
		>
			<h3 className="text-sm font-semibold">{t("ui.sound.inspector.title")}</h3>
			{clip !== undefined && (
				<div className="flex flex-col gap-2" data-testid="sound-inspector-clip">
					<NumberField
						id="sound-clip-gain"
						label={t("ui.sound.clip.gain")}
						help={t("ui.sound.clip.gain_help")}
						placeholder={t("ui.sound.clip.gain_ph")}
						value={clip.gain_db}
						onCommit={(gain_db) =>
							send("clip.set_gain", { clip_id: clip.id, gain_db })
						}
					/>
					<NumberField
						id="sound-clip-fade-in"
						label={t("ui.sound.clip.fade_in")}
						help={t("ui.sound.clip.fade_help")}
						placeholder={t("ui.sound.clip.fade_ph")}
						value={samplesToSeconds(clip.fade_in, rate)}
						onCommit={(s) =>
							send("clip.set_fade", {
								clip_id: clip.id,
								fade_in: secondsToSamples(s, rate),
							})
						}
					/>
					<NumberField
						id="sound-clip-fade-out"
						label={t("ui.sound.clip.fade_out")}
						help={t("ui.sound.clip.fade_help")}
						placeholder={t("ui.sound.clip.fade_ph")}
						value={samplesToSeconds(clip.fade_out, rate)}
						onCommit={(s) =>
							send("clip.set_fade", {
								clip_id: clip.id,
								fade_out: secondsToSamples(s, rate),
							})
						}
					/>
					<NumberField
						id="sound-clip-speed"
						label={t("ui.sound.clip.speed")}
						help={t("ui.sound.clip.speed_help")}
						placeholder={t("ui.sound.clip.speed_ph")}
						value={speedToPercent(clip.speed)}
						onCommit={(percent) =>
							send("clip.set_speed", {
								clip_id: clip.id,
								speed: percentToSpeed(percent),
							})
						}
					/>
					<div className="flex items-center gap-2 text-sm">
						<Switch
							aria-label={t("ui.sound.clip.reverse")}
							checked={clip.reverse}
							onCheckedChange={(reverse) =>
								send("clip.reverse", { clip_id: clip.id, reverse })
							}
						/>
						{t("ui.sound.clip.reverse")}
					</div>
				</div>
			)}
			{clip === undefined && track !== undefined && (
				<div
					className="flex flex-col gap-2"
					data-testid="sound-inspector-track"
				>
					<TextField
						id="sound-track-name"
						label={t("ui.sound.track.name")}
						help={t("ui.sound.track.name_help")}
						placeholder={t("ui.sound.track.name_ph")}
						value={track.name}
						onCommit={(name) =>
							send("track.update", { track_id: track.id, name })
						}
					/>
					<NumberField
						id="sound-track-gain"
						label={t("ui.sound.track.gain")}
						help={t("ui.sound.track.gain_help")}
						placeholder={t("ui.sound.clip.gain_ph")}
						value={track.gain_db}
						onCommit={(gain_db) =>
							send("track.update", { track_id: track.id, gain_db })
						}
					/>
					<NumberField
						id="sound-track-pan"
						label={t("ui.sound.track.pan")}
						help={t("ui.sound.track.pan_help")}
						placeholder={t("ui.sound.track.pan_ph")}
						value={track.pan}
						onCommit={(pan) =>
							send("track.update", { track_id: track.id, pan })
						}
					/>
				</div>
			)}
			{clip === undefined && track === undefined && (
				<div
					className="flex flex-col gap-2"
					data-testid="sound-inspector-master"
				>
					<NumberField
						id="sound-master-ceiling"
						label={t("ui.sound.master.ceiling")}
						help={t("ui.sound.master.ceiling_help")}
						placeholder={t("ui.sound.master.ceiling_ph")}
						value={doc.document.master.ceiling_dbtp}
						onCommit={(ceiling_dbtp) =>
							send("master.set_target_lufs", {
								ceiling_dbtp,
								...(doc.document.master.target_lufs === null
									? { clear: true }
									: { target_lufs: doc.document.master.target_lufs }),
							})
						}
					/>
					<NumberField
						id="sound-master-target"
						label={t("ui.sound.master.target")}
						help={t("ui.sound.master.target_help")}
						placeholder={t("ui.sound.master.target_ph")}
						value={doc.document.master.target_lufs ?? 0}
						onCommit={(target_lufs) =>
							send("master.set_target_lufs", { target_lufs })
						}
					/>
				</div>
			)}
		</section>
	);
}
