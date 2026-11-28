import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import {
	SCOPE_HEIGHT,
	SCOPE_KINDS,
	SCOPE_WIDTH,
	type ScopeKind,
	scopePicture,
} from "./scopes";

// The longest side of the sample taken from the preview canvas: a scope does not need the whole picture.
const SAMPLE_SIDE = 160;
const REFRESH_MS = 150;

// The live video scopes (Waveform, Vectorscope, RGB Parade) under the preview. They only look at the pixels the
// preview shows, a few times a second while open and visible, and draw them on a canvas of their own: nothing is sent
// anywhere and no command reads them. `read` is the read of the executor that draws, so they work with every one.
export default function VideoScopes({
	read,
}: {
	read: (side: number) => ImageData | null;
}): React.ReactNode {
	const t = useT();
	const [open, setOpen] = useState(false);
	const [kind, setKind] = useState<ScopeKind>("waveform");
	const [readable, setReadable] = useState(true);
	const picture = useRef<HTMLCanvasElement>(null);
	const source = useRef(read);
	source.current = read;

	useEffect(() => {
		if (!open) return;
		const draw = (): void => {
			const target = picture.current?.getContext("2d");
			if (!target || document.hidden) return;
			try {
				const frame = source.current(SAMPLE_SIDE);
				if (frame === null) return;
				const bytes = scopePicture(kind, frame.data, frame.width, frame.height);
				target.putImageData(
					new ImageData(bytes, SCOPE_WIDTH, SCOPE_HEIGHT),
					0,
					0,
				);
				setReadable(true);
			} catch {
				setReadable(false);
			}
		};
		draw();
		const timer = setInterval(draw, REFRESH_MS);
		return () => clearInterval(timer);
	}, [open, kind]);

	return (
		<div className="relative flex flex-col gap-1" data-video-scopes>
			<div className="flex flex-wrap items-center gap-1">
				<Button
					type="button"
					size="sm"
					variant="outline"
					aria-pressed={open}
					data-scopes-toggle
					onClick={() => setOpen(!open)}
				>
					{t("ui.editor.preview.scopes")}
				</Button>
				{open &&
					SCOPE_KINDS.map((option) => (
						<Button
							key={option}
							type="button"
							size="sm"
							variant={option === kind ? "secondary" : "ghost"}
							aria-pressed={option === kind}
							data-scope-kind={option}
							onClick={() => setKind(option)}
						>
							{t(`ui.editor.preview.scope.${option}`)}
						</Button>
					))}
			</div>
			{open && (
				// Over a corner of the stage and out of the flow: in it, the scope would
				// take the room of the picture it measures.
				<div className="pointer-events-none absolute right-0 bottom-full z-30 mb-1 flex w-64 flex-col gap-1">
					<canvas
						ref={picture}
						width={SCOPE_WIDTH}
						height={SCOPE_HEIGHT}
						role="img"
						aria-label={t(`ui.editor.preview.scope.${kind}`)}
						className="w-full rounded border border-border bg-black"
						data-scope-canvas
					/>
					{!readable && (
						<p role="status" className="text-xs text-muted-foreground">
							{t("ui.editor.preview.scopes_unreadable")}
						</p>
					)}
				</div>
			)}
		</div>
	);
}
