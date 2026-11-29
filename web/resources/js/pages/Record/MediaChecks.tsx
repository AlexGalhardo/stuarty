import { type ReactNode, useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { meterValue } from "../../editor/record/recordFlow";

// How often the level is read for the eye. The number is never stored and never sent: a meter is not a measurement.
const LEVEL_MS = 100;

// The peak of the sound of a stream the browser gave, 0 to 1000, drawn only while the stream lives.
export function useAudioLevel(stream: MediaStream | null): number {
	const [level, setLevel] = useState(0);
	useEffect(() => {
		if (stream === null || stream.getAudioTracks().length === 0) {
			setLevel(0);
			return;
		}
		const context = new AudioContext();
		const analyser = context.createAnalyser();
		analyser.fftSize = 512;
		context.createMediaStreamSource(stream).connect(analyser);
		const data = new Uint8Array(analyser.fftSize);
		const timer = window.setInterval(() => {
			analyser.getByteTimeDomainData(data);
			let peak = 0;
			for (const sample of data) peak = Math.max(peak, Math.abs(sample - 128));
			setLevel(Math.round((peak / 128) * 1000));
		}, LEVEL_MS);
		return () => {
			window.clearInterval(timer);
			void context.close();
		};
	}, [stream]);
	return level;
}

export function LevelMeter({
	level,
	label,
	kind,
}: {
	level: number;
	label: string;
	kind: string;
}): ReactNode {
	return (
		<label className="flex items-center gap-2 text-sm">
			<span className="w-32 shrink-0">{label}</span>
			<meter
				className="h-2 w-full"
				min={0}
				max={1000}
				value={meterValue(level)}
				aria-label={label}
				data-record-meter={kind}
			/>
		</label>
	);
}

type Device = "microphone" | "camera";

// A stream of the microphone or the camera that the person starts with a button, only to look at and listen to
// before recording. Its tracks stop when the person stops the check, when the page leaves, and when a recording starts.
function useDeviceCheck(device: Device): {
	stream: MediaStream | null;
	denied: boolean;
	toggle(): void;
} {
	const [stream, setStream] = useState<MediaStream | null>(null);
	const [denied, setDenied] = useState(false);
	const held = useRef<MediaStream | null>(null);

	const release = (): void => {
		for (const track of held.current?.getTracks() ?? []) track.stop();
		held.current = null;
		setStream(null);
	};

	useEffect(
		() => () => {
			for (const track of held.current?.getTracks() ?? []) track.stop();
			held.current = null;
		},
		[],
	);

	return {
		stream,
		denied,
		toggle: () => {
			if (held.current !== null) {
				release();
				return;
			}
			setDenied(false);
			navigator.mediaDevices
				.getUserMedia(
					device === "microphone" ? { audio: true } : { video: true },
				)
				.then(
					(next) => {
						held.current = next;
						setStream(next);
					},
					() => setDenied(true),
				);
		},
	};
}

// What to try before the Start button of a recording in the browser: the level of the microphone and the picture
// of the camera, each started by its own button, so the browser asks for the device only when the person says so.
export function MediaChecks({
	microphone,
	camera,
}: {
	microphone: boolean;
	camera: boolean;
}): ReactNode {
	const t = useT();
	const mic = useDeviceCheck("microphone");
	const cam = useDeviceCheck("camera");
	const level = useAudioLevel(mic.stream);
	const video = useRef<HTMLVideoElement>(null);

	useEffect(() => {
		if (video.current !== null) video.current.srcObject = cam.stream;
	}, [cam.stream]);

	if (!microphone && !camera) return null;
	return (
		<div className="grid gap-3 rounded-md border border-border p-3">
			{microphone && (
				<div className="grid gap-2" data-record-mic-check="">
					<div className="flex flex-wrap items-center gap-2">
						<Button
							type="button"
							variant="outline"
							size="sm"
							aria-pressed={mic.stream !== null}
							onClick={mic.toggle}
						>
							{mic.stream === null
								? t("ui.record.mic_test")
								: t("ui.record.mic_stop")}
						</Button>
						<span className="text-xs text-text-muted">
							{t("ui.record.mic_note")}
						</span>
					</div>
					{mic.stream !== null && (
						<LevelMeter
							level={level}
							label={t("ui.editor.record.meter_microphone")}
							kind="microphone-check"
						/>
					)}
					{mic.denied && (
						<p role="alert" className="text-xs text-destructive">
							{t("ui.record.mic_denied")}
						</p>
					)}
				</div>
			)}
			{camera && (
				<div className="grid gap-2" data-record-camera-check="">
					<div className="flex flex-wrap items-center gap-2">
						<Button
							type="button"
							variant="outline"
							size="sm"
							aria-pressed={cam.stream !== null}
							onClick={cam.toggle}
						>
							{cam.stream === null
								? t("ui.record.camera_preview")
								: t("ui.record.camera_stop")}
						</Button>
						<span className="text-xs text-text-muted">
							{t("ui.record.camera_note")}
						</span>
					</div>
					<video
						ref={video}
						autoPlay
						muted
						playsInline
						aria-label={t("ui.record.camera_view")}
						className={
							cam.stream === null
								? "hidden"
								: "aspect-video w-full max-w-xs rounded-md bg-black"
						}
					/>
					{cam.denied && (
						<p role="alert" className="text-xs text-destructive">
							{t("ui.record.camera_denied")}
						</p>
					)}
				</div>
			)}
		</div>
	);
}
