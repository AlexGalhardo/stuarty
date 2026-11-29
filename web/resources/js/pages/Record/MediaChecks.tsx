import { type ReactNode, useEffect, useRef, useState } from "react";

import { meterValue } from "../../editor/record/recordFlow";
import { DEVICE_OFF, DeviceCheck, type DeviceState } from "./deviceCheck";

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
		<div className="flex items-center gap-2 text-sm">
			<span aria-hidden="true" className="w-36 shrink-0">
				{label}
			</span>
			<meter
				className="h-2 w-full min-w-16"
				min={0}
				max={1000}
				value={meterValue(level)}
				aria-label={label}
				data-record-meter={kind}
			/>
		</div>
	);
}

export interface DeviceControl extends DeviceState {
	// the devices of this kind the browser names; it names none before the person gives one
	devices: MediaDeviceInfo[];
	toggle(): void;
	release(): void;
}

// The check of a microphone or a camera (deviceCheck.ts) for the setup: it starts on a click, follows the device
// the person picks, and is released when the page is left.
export function useDeviceCheck(
	device: "microphone" | "camera",
	deviceId: string | undefined,
): DeviceControl {
	const [state, setState] = useState<DeviceState>(DEVICE_OFF);
	const [devices, setDevices] = useState<MediaDeviceInfo[]>([]);
	const picked = useRef(deviceId);
	const running = useRef(false);
	running.current = state.stream !== null;
	const ref = useRef<DeviceCheck | null>(null);
	ref.current ??= new DeviceCheck(() => {
		const media =
			picked.current === undefined ? true : { deviceId: picked.current };
		return navigator.mediaDevices.getUserMedia(
			device === "microphone" ? { audio: media } : { video: media },
		);
	}, setState);
	const check = ref.current;

	useEffect(() => () => check.release(), [check]);

	useEffect(() => {
		picked.current = deviceId;
		if (running.current) void check.start();
	}, [check, deviceId]);

	const live = state.stream !== null;
	useEffect(() => {
		const media = navigator.mediaDevices;
		if (typeof media?.enumerateDevices !== "function") return;
		let active = true;
		const kind = device === "microphone" ? "audioinput" : "videoinput";
		media.enumerateDevices().then(
			(all) => {
				const named = all.filter(
					(d) => d.kind === kind && d.deviceId !== "" && d.label !== "",
				);
				// the names are known only while the device is given, and stay on screen after the check stops
				if (active && (live || named.length > 0)) setDevices(named);
			},
			() => undefined,
		);
		return () => {
			active = false;
		};
	}, [device, live]);

	return {
		...state,
		devices,
		toggle: () => {
			if (state.stream !== null || state.asking) check.release();
			else void check.start();
		},
		release: () => check.release(),
	};
}
