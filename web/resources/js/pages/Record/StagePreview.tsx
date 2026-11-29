import { type ReactNode, useEffect, useRef } from "react";

import type { TakeStyle } from "./PolishTake";

export function Live({
	stream,
	label,
}: {
	stream: MediaStream;
	label: string;
}): ReactNode {
	const video = useRef<HTMLVideoElement>(null);
	useEffect(() => {
		const element = video.current;
		if (element === null) return;
		element.srcObject = stream;
		return () => {
			element.srcObject = null;
		};
	}, [stream]);
	return (
		<video
			ref={video}
			autoPlay
			muted
			playsInline
			aria-label={label}
			className="size-full object-cover"
		/>
	);
}

function ScreenDrawing(): ReactNode {
	return (
		<span
			aria-hidden="true"
			className="flex size-full flex-col gap-[6%] bg-accent-soft"
		>
			<span className="flex h-[12%] items-center gap-1 bg-surface-sunken px-2">
				<span className="size-1.5 rounded-full bg-text-muted" />
				<span className="size-1.5 rounded-full bg-text-muted" />
				<span className="size-1.5 rounded-full bg-text-muted" />
			</span>
			<span className="mx-[8%] h-[6%] w-1/2 rounded bg-text-muted" />
			<span className="mx-[8%] h-[4%] w-3/4 rounded bg-border-strong" />
			<span className="mx-[8%] h-[4%] w-2/3 rounded bg-border-strong" />
		</span>
	);
}

function CameraDrawing(): ReactNode {
	return (
		<svg
			aria-hidden="true"
			viewBox="0 0 40 40"
			preserveAspectRatio="xMidYMax slice"
			className="size-full bg-surface-sunken text-text-muted"
			fill="currentColor"
		>
			<circle cx="20" cy="15" r="7" />
			<path d="M6 40a14 14 0 0 1 28 0z" />
		</svg>
	);
}

const CORNER: Record<TakeStyle["corner"], string> = {
	top_left: "left-[4%] top-[6%]",
	top_right: "right-[4%] top-[6%]",
	bottom_left: "bottom-[6%] left-[4%]",
	bottom_right: "bottom-[6%] right-[4%]",
};

const SCREEN: Record<TakeStyle["layout"], string> = {
	screen_only: "inset-0",
	pip: "inset-0",
	split: "inset-y-0 left-0 w-1/2",
	camera_focus: "w-[30%] aspect-video z-10 rounded-sm",
};

const CAMERA: Record<TakeStyle["layout"], string> = {
	screen_only: "hidden",
	pip: "aspect-square w-[16%] rounded-full",
	split: "inset-y-0 right-0 w-1/2",
	camera_focus: "inset-0",
};

// A picture of where the screen and the camera go (frames 24a and 24c), with the live streams of the browser when
// it gave them and a drawing otherwise. It is an illustration: the core places the items of the take.
export function StagePreview({
	style,
	screen,
	camera,
	label,
	screenLabel,
	cameraLabel,
	children,
}: {
	style: TakeStyle;
	screen: MediaStream | null;
	camera: MediaStream | null;
	label: string;
	screenLabel: string;
	cameraLabel: string;
	children?: ReactNode;
}): ReactNode {
	const { layout } = style;
	const inset =
		style.background !== "" && (layout === "screen_only" || layout === "pip");
	return (
		<figure
			className="relative aspect-video w-full overflow-hidden rounded-md border border-border bg-surface-sunken"
			style={
				style.background === ""
					? undefined
					: { backgroundColor: style.background }
			}
			data-record-preview={layout}
		>
			<figcaption className="sr-only">{label}</figcaption>
			<div
				className={`absolute overflow-hidden ${inset ? "inset-[6%]" : SCREEN[layout]} ${
					layout === "camera_focus" ? CORNER[style.corner] : ""
				}`}
			>
				{screen === null ? (
					<ScreenDrawing />
				) : (
					<Live stream={screen} label={screenLabel} />
				)}
			</div>
			<div
				className={`absolute overflow-hidden border border-border ${CAMERA[layout]} ${
					layout === "pip" ? CORNER[style.corner] : ""
				}`}
			>
				{camera === null ? (
					<CameraDrawing />
				) : (
					layout !== "screen_only" && (
						<Live stream={camera} label={cameraLabel} />
					)
				)}
			</div>
			{children}
		</figure>
	);
}
