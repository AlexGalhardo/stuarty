import { type RefObject, useEffect, useRef, useState } from "react";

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
const REFRESH_MS = 400;

// The live video scopes (Waveform, Vectorscope, RGB Parade) under the preview. They only look at the pixels the
// preview canvas already shows, a few times a second while open, and draw them on a canvas of their own: nothing
// is sent anywhere and no command reads them. A preview that draws with WebGL cannot be read back, and the
// scope says so.
export default function VideoScopes({
	host,
}: {
	host: RefObject<HTMLDivElement | null>;
}): React.ReactNode {
	const t = useT();
	const [open, setOpen] = useState(false);
	const [kind, setKind] = useState<ScopeKind>("waveform");
	const [readable, setReadable] = useState(true);
	const picture = useRef<HTMLCanvasElement>(null);
	const sample = useRef<HTMLCanvasElement | null>(null);

	useEffect(() => {
		if (!open) return;
		const draw = (): void => {
			const source = host.current?.querySelector("canvas");
			const target = picture.current?.getContext("2d");
			if (!source || !target || source.width === 0 || source.height === 0) {
				return;
			}
			const scale = Math.min(SAMPLE_SIDE / source.width, 1);
			const width = Math.max(Math.round(source.width * scale), 1);
			const height = Math.max(Math.round(source.height * scale), 1);
			sample.current ??= document.createElement("canvas");
			sample.current.width = width;
			sample.current.height = height;
			const reader = sample.current.getContext("2d", {
				willReadFrequently: true,
			});
			if (reader === null) return;
			try {
				reader.drawImage(source, 0, 0, width, height);
				const pixels = reader.getImageData(0, 0, width, height);
				const bytes = scopePicture(kind, pixels.data, width, height);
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
	}, [open, kind, host]);

	return (
		<div className="flex flex-col gap-1" data-video-scopes>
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
				<>
					<canvas
						ref={picture}
						width={SCOPE_WIDTH}
						height={SCOPE_HEIGHT}
						role="img"
						aria-label={t(`ui.editor.preview.scope.${kind}`)}
						className="max-w-full rounded border border-border bg-black"
						data-scope-canvas
					/>
					{!readable && (
						<p role="status" className="text-xs text-muted-foreground">
							{t("ui.editor.preview.scopes_unreadable")}
						</p>
					)}
				</>
			)}
		</div>
	);
}
