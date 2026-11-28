import { type ReactNode, useState } from "react";

import { type WheelRgb, wheelChannels, wheelPoint } from "../../commands/units";

// A colour wheel to drag (SDD-012 section 12.1): the knob is the tint of the
// group, away from the middle in the direction of its colour. The drag is a
// draft and one command goes when the pointer is released; a double click puts
// the tint back in the middle. It is for the pointer: the three sliders under
// it are the same values, with the keyboard.
export default function LggWheel({
	group,
	stored,
	disabled,
	commit,
}: {
	group: string;
	stored: WheelRgb;
	disabled: boolean;
	commit(next: WheelRgb): void;
}): ReactNode {
	const [draft, setDraft] = useState<{ x: number; y: number } | null>(null);
	const point = draft ?? wheelPoint(stored);
	const pointOf = (
		event: React.PointerEvent<HTMLElement>,
	): { x: number; y: number } => {
		const rect = event.currentTarget.getBoundingClientRect();
		const x = ((event.clientX - rect.left) / rect.width) * 2 - 1;
		const y = 1 - ((event.clientY - rect.top) / rect.height) * 2;
		const reach = Math.max(Math.hypot(x, y), 1);
		return { x: x / reach, y: y / reach };
	};
	return (
		<div
			aria-hidden="true"
			data-lgg-wheel={group}
			className={`relative mx-auto size-24 touch-none rounded-full border border-border ${
				disabled ? "opacity-40" : "cursor-crosshair"
			}`}
			style={{
				background:
					"radial-gradient(circle, rgb(128 128 128) 0%, rgb(128 128 128 / 0) 75%), conic-gradient(from 90deg, red, magenta, blue, cyan, lime, yellow, red)",
			}}
			onPointerDown={(event) => {
				if (disabled || event.button !== 0) return;
				event.currentTarget.setPointerCapture(event.pointerId);
				setDraft(pointOf(event));
			}}
			onPointerMove={(event) => {
				if (draft !== null) setDraft(pointOf(event));
			}}
			onPointerCancel={() => setDraft(null)}
			onPointerUp={(event) => {
				if (draft === null) return;
				const next = wheelChannels(pointOf(event), stored);
				setDraft(null);
				if (next.r !== stored.r || next.g !== stored.g || next.b !== stored.b) {
					commit(next);
				}
			}}
			onDoubleClick={() => {
				if (!disabled) commit(wheelChannels({ x: 0, y: 0 }, stored));
			}}
		>
			<span
				data-lgg-knob
				className="pointer-events-none absolute size-3 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-white bg-black/40 shadow"
				style={{
					left: `${(point.x + 1) * 50}%`,
					top: `${(1 - point.y) * 50}%`,
				}}
			/>
		</div>
	);
}
