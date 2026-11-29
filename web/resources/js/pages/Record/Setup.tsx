import {
	Camera,
	type LucideIcon,
	Mic,
	MousePointerClick,
	Volume2,
} from "lucide-react";
import type { ReactNode } from "react";

import { type Option, OptionSelect } from "@/components/OptionSelect";
import { Segment } from "@/components/Segment";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/lib/i18n";
import type { RecordingSourcesResult } from "../../editor/api/types";
import {
	blockedKey,
	type Capability,
} from "../../editor/record/browserCapture";
import type { CaptureChoice } from "../../editor/record/browserRecorder";
import { FPS_CHOICES, type StartOptions } from "../../editor/record/recordFlow";
import { type DeviceControl, LevelMeter, useAudioLevel } from "./MediaChecks";

// The form of the setup; the Start button of the page header submits it.
export const SETUP_FORM = "record-setup";

const CARD = "grid gap-3 rounded-lg border border-border bg-surface p-4";

// What the person chose on the desktop. An empty source is the first of its kind, as the list shows it.
export interface NativeChoice {
	kind: "display" | "window";
	source: string;
	fps: number;
	extras: StartOptions;
}

export interface Destination {
	value: string;
	options: readonly Option[];
	onChange(value: string): void;
}

// One thing the take may hold besides the picture: its name, what it is, its level when there is one, and a switch
// that says on or off in words.
function TrackRow({
	icon: Icon,
	name,
	detail,
	checked,
	disabled,
	track,
	onChange,
	children,
}: {
	icon: LucideIcon;
	name: string;
	detail: ReactNode;
	checked: boolean;
	disabled?: boolean;
	track: string;
	onChange(checked: boolean): void;
	children?: ReactNode;
}): ReactNode {
	const t = useT();
	return (
		<div className="grid gap-2 py-3" data-record-track={track}>
			<div className="flex items-center gap-3">
				<span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-surface-sunken text-text-muted">
					<Icon aria-hidden="true" className="size-4" />
				</span>
				<div className="min-w-0 flex-1">
					<p className="text-sm font-medium">{name}</p>
					<p className="text-sm text-text-muted">{detail}</p>
				</div>
				<div className="flex shrink-0 items-center gap-2">
					<Switch
						aria-label={name}
						checked={checked}
						disabled={disabled}
						onCheckedChange={(on: boolean) => onChange(on)}
					/>
					<span aria-hidden="true" className="w-16 text-sm">
						{checked ? t("ui.record.on") : t("ui.record.off")}
					</span>
				</div>
			</div>
			{children}
		</div>
	);
}

function DestinationField({
	destination,
}: {
	destination: Destination;
}): ReactNode {
	const t = useT();
	return (
		<div className="grid gap-1 text-sm" data-record-destination="">
			<span aria-hidden="true">{t("ui.record.destination")}</span>
			<OptionSelect
				label={t("ui.record.destination")}
				className="w-full"
				value={destination.value}
				options={destination.options}
				onChange={destination.onChange}
			/>
		</div>
	);
}

// The setup of a desktop capture (frame 24a): the sources and the devices are the ones the service listed.
export function NativeSetup({
	sources,
	choice,
	setChoice,
	destination,
	onStart,
}: {
	sources: RecordingSourcesResult;
	choice: NativeChoice;
	setChoice(choice: NativeChoice): void;
	destination: Destination;
	onStart(): void;
}): ReactNode {
	const t = useT();
	const list = choice.kind === "display" ? sources.displays : sources.windows;
	const { extras } = choice;
	const set = (patch: Partial<StartOptions>): void =>
		setChoice({ ...choice, extras: { ...extras, ...patch } });
	const microphone =
		extras.microphone === "default"
			? sources.microphones.find((m) => m.default)
			: sources.microphones.find((m) => m.id === extras.microphone);
	const camera = sources.cameras.find((c) => c.id === extras.camera);
	return (
		<form
			id={SETUP_FORM}
			className="grid min-w-0 gap-4"
			onSubmit={(event) => {
				event.preventDefault();
				onStart();
			}}
		>
			<section className={CARD}>
				<h2 className="text-base font-semibold">
					{t("ui.record.source_card")}
				</h2>
				{list.length === 0 ? (
					<p className="text-sm">{t("ui.editor.record.none")}</p>
				) : (
					<div data-record-source="">
						<OptionSelect
							label={t("ui.record.source_card")}
							className="w-full"
							value={nativeSource(sources, choice)?.id ?? ""}
							options={list.map((source) => ({
								value: source.id,
								label: `${source.name}, ${source.width} × ${source.height}`,
							}))}
							onChange={(source) => setChoice({ ...choice, source })}
						/>
					</div>
				)}
				<Segment
					label={t("ui.record.surface")}
					value={choice.kind}
					options={[
						{ value: "display", label: t("ui.record.surfaces.monitor") },
						{ value: "window", label: t("ui.record.surfaces.window") },
					]}
					onChange={(kind) =>
						setChoice({
							...choice,
							kind: kind === "window" ? "window" : "display",
							source: "",
						})
					}
				/>
				<div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto]">
					<DestinationField destination={destination} />
					<div className="grid gap-1 text-sm">
						<span aria-hidden="true">{t("ui.editor.record.fps")}</span>
						<OptionSelect
							label={t("ui.editor.record.fps")}
							value={String(choice.fps)}
							options={FPS_CHOICES.map((fps) => ({
								value: String(fps),
								label: String(fps),
							}))}
							onChange={(fps) => setChoice({ ...choice, fps: Number(fps) })}
						/>
					</div>
				</div>
			</section>
			<section className={CARD} data-record-extras="">
				<h2 className="text-base font-semibold">{t("ui.record.sound_card")}</h2>
				<div className="divide-y divide-border">
					<TrackRow
						icon={Mic}
						track="microphone"
						name={t("ui.record.track.microphone")}
						detail={
							microphone?.name ??
							(sources.microphones.length === 0
								? t("ui.record.no_microphone")
								: t("ui.record.native_levels"))
						}
						checked={extras.microphone !== ""}
						disabled={sources.microphones.length === 0}
						onChange={(on) => set({ microphone: on ? "default" : "" })}
					>
						{extras.microphone !== "" && (
							<OptionSelect
								label={t("ui.record.microphone_device")}
								className="w-full"
								value={extras.microphone}
								options={[
									{
										value: "default",
										label: t("ui.editor.record.microphone_default"),
									},
									...sources.microphones.map((m) => ({
										value: m.id,
										label: m.name,
									})),
								]}
								onChange={(id) => set({ microphone: id })}
							/>
						)}
					</TrackRow>
					<TrackRow
						icon={Volume2}
						track="system"
						name={t("ui.record.track.system")}
						detail={
							sources.system_audio
								? t("ui.record.system_note")
								: t("ui.record.facts.unavailable")
						}
						checked={extras.systemAudio}
						disabled={!sources.system_audio}
						onChange={(on) => set({ systemAudio: on })}
					/>
					<TrackRow
						icon={Camera}
						track="camera"
						name={t("ui.record.track.camera")}
						detail={
							camera?.name ??
							(sources.cameras.length === 0
								? t("ui.editor.record.camera_missing")
								: t("ui.record.camera_track"))
						}
						checked={extras.camera !== ""}
						disabled={sources.cameras.length === 0}
						onChange={(on) =>
							set({ camera: on ? (sources.cameras[0]?.id ?? "") : "" })
						}
					>
						{extras.camera !== "" && sources.cameras.length > 1 && (
							<OptionSelect
								label={t("ui.record.camera_device")}
								className="w-full"
								value={extras.camera}
								options={sources.cameras.map((c) => ({
									value: c.id,
									label: c.name,
								}))}
								onChange={(id) => set({ camera: id })}
							/>
						)}
					</TrackRow>
					<TrackRow
						icon={MousePointerClick}
						track="events"
						name={t("ui.record.facts.clicks")}
						detail={t("ui.record.events_note")}
						checked={extras.events}
						onChange={(on) => set({ events: on })}
					/>
				</div>
			</section>
		</form>
	);
}

// The source the person picked, or the first of its kind.
export function nativeSource(
	sources: RecordingSourcesResult,
	choice: NativeChoice,
) {
	const list = choice.kind === "display" ? sources.displays : sources.windows;
	return list.find((source) => source.id === choice.source) ?? list[0];
}

// A check the person starts with a button: the browser asks for the device only then.
function CheckButton({
	control,
	start,
	stop,
	note,
	denied,
}: {
	control: DeviceControl;
	start: string;
	stop: string;
	note: string;
	denied: string;
}): ReactNode {
	const t = useT();
	const on = control.stream !== null;
	return (
		<>
			<div className="flex flex-wrap items-center gap-2">
				<Button
					type="button"
					variant="outline"
					size="sm"
					aria-busy={control.asking}
					onClick={control.toggle}
				>
					{on || control.asking ? t(stop) : t(start)}
				</Button>
				<span className="min-w-0 flex-1 basis-48 text-xs text-text-muted">
					{t(note)}
				</span>
			</div>
			{control.denied && (
				<p role="alert" className="text-sm text-danger-text">
					{t(denied)}
				</p>
			)}
		</>
	);
}

function DevicePicker({
	control,
	label,
	value,
	onChange,
}: {
	control: DeviceControl;
	label: string;
	value: string | undefined;
	onChange(id: string): void;
}): ReactNode {
	if (control.devices.length < 2) return null;
	const chosen = control.devices.some((d) => d.deviceId === value)
		? value
		: control.devices[0]?.deviceId;
	return (
		<OptionSelect
			label={label}
			className="w-full"
			value={chosen ?? ""}
			options={control.devices.map((d) => ({
				value: d.deviceId,
				label: d.label,
			}))}
			onChange={onChange}
		/>
	);
}

const SURFACES = ["monitor", "window", "browser"] as const;

// The setup of a browser capture (frames 24a and 24f). The kind of surface is where the picker of the browser
// opens; the person chooses what to share there.
export function BrowserSetup({
	capability,
	choice,
	setChoice,
	destination,
	microphone,
	camera,
	onStart,
}: {
	capability: Capability;
	choice: CaptureChoice;
	setChoice(choice: CaptureChoice): void;
	destination: Destination;
	microphone: DeviceControl;
	camera: DeviceControl;
	onStart(): void;
}): ReactNode {
	const t = useT();
	const level = useAudioLevel(microphone.stream);
	if (!capability.ok) {
		return (
			<section className={CARD}>
				<h2 className="text-base font-semibold">
					{t("ui.record.source_card")}
				</h2>
				<p
					role="alert"
					className="text-sm"
					data-record-browser-blocked={capability.reason}
				>
					{t(blockedKey(capability.reason))}
				</p>
			</section>
		);
	}
	return (
		<form
			id={SETUP_FORM}
			className="grid min-w-0 gap-4"
			data-record-browser=""
			onSubmit={(event) => {
				event.preventDefault();
				onStart();
			}}
		>
			<section className={CARD}>
				<h2 className="text-base font-semibold">
					{t("ui.record.source_card")}
				</h2>
				<Segment
					label={t("ui.record.surface")}
					value={choice.surface ?? "monitor"}
					options={SURFACES.map((surface) => ({
						value: surface,
						label: t(`ui.record.surfaces.${surface}`),
					}))}
					onChange={(next) => {
						const surface = SURFACES.find((s) => s === next);
						if (surface !== undefined) setChoice({ ...choice, surface });
					}}
				/>
				<p className="text-sm text-text-muted">
					{t("ui.record.source_browser")}
				</p>
				<DestinationField destination={destination} />
			</section>
			<section className={CARD} data-record-extras="">
				<h2 className="text-base font-semibold">{t("ui.record.sound_card")}</h2>
				<div className="divide-y divide-border">
					<TrackRow
						icon={Mic}
						track="microphone"
						name={t("ui.record.track.microphone")}
						detail={t(
							capability.microphone
								? "ui.record.browser_asks"
								: "ui.editor.record.browser.no_user_media",
						)}
						checked={choice.microphone && capability.microphone}
						disabled={!capability.microphone}
						onChange={(on) => {
							if (!on) microphone.release();
							setChoice({ ...choice, microphone: on });
						}}
					>
						{choice.microphone && capability.microphone && (
							<>
								<DevicePicker
									control={microphone}
									label={t("ui.record.microphone_device")}
									value={choice.microphoneId}
									onChange={(microphoneId) =>
										setChoice({ ...choice, microphoneId })
									}
								/>
								<CheckButton
									control={microphone}
									start="ui.record.mic_test"
									stop="ui.record.mic_stop"
									note="ui.record.mic_note"
									denied="ui.record.mic_denied"
								/>
								{microphone.stream !== null && (
									<LevelMeter
										level={level}
										label={t("ui.editor.record.meter_microphone")}
										kind="microphone-check"
									/>
								)}
							</>
						)}
					</TrackRow>
					<TrackRow
						icon={Volume2}
						track="system"
						name={t("ui.record.track.system")}
						detail={t("ui.record.facts.browser_audio")}
						checked={choice.displayAudio}
						onChange={(displayAudio) => setChoice({ ...choice, displayAudio })}
					/>
					<TrackRow
						icon={Camera}
						track="camera"
						name={t("ui.record.track.camera")}
						detail={t(
							capability.camera
								? "ui.record.camera_track"
								: "ui.editor.record.browser.no_user_media",
						)}
						checked={choice.camera && capability.camera}
						disabled={!capability.camera}
						onChange={(on) => {
							if (!on) camera.release();
							setChoice({ ...choice, camera: on });
						}}
					>
						{choice.camera && capability.camera && (
							<>
								<DevicePicker
									control={camera}
									label={t("ui.record.camera_device")}
									value={choice.cameraId}
									onChange={(cameraId) => setChoice({ ...choice, cameraId })}
								/>
								<CheckButton
									control={camera}
									start="ui.record.camera_preview"
									stop="ui.record.camera_stop"
									note="ui.record.camera_note"
									denied="ui.record.camera_denied"
								/>
							</>
						)}
					</TrackRow>
				</div>
			</section>
		</form>
	);
}
