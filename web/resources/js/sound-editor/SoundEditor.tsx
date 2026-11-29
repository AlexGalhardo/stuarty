import { Loader2 } from "lucide-react";
import { type ReactNode, useEffect, useMemo } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { HttpTransport } from "../editor/api/http";
import AnalysisPanel from "./analysis/AnalysisPanel";
import { API_BASE, createSoundApi } from "./api/soundApi";
import ErrorBar from "./ErrorBar";
import FxRack from "./fx/FxRack";
import Inspector from "./inspector/Inspector";
import MarkersPanel from "./inspector/MarkersPanel";
import { SoundEditorProvider, useSound } from "./state/context";
import { createSoundStore } from "./state/store";
import TopBar from "./TopBar";
import Transport from "./Transport";
import Timeline from "./timeline/Timeline";

// How often the screen asks whether another actor changed the document (an agent, another window).
export const POLL_MS = 3000;

function Body(): ReactNode {
	const t = useT();
	const load = useSound((s) => s.load);
	const doc = useSound((s) => s.doc);
	const open = useSound((s) => s.open);
	return (
		<section
			aria-label={t("ui.sound.editor.title")}
			data-testid="sound-editor"
			className="flex min-h-0 flex-1 flex-col bg-ed-bg"
		>
			<TopBar />
			<ErrorBar />
			<Transport />
			{/* On a narrow screen the panels go under the time line, and the two scroll together. */}
			<div className="flex min-h-0 flex-1 flex-col overflow-y-auto md:flex-row md:overflow-y-visible">
				<div className="relative flex min-h-60 min-w-0 shrink-0 flex-col md:min-h-0 md:flex-1 md:shrink">
					<Timeline />
					{load === "failed" && (
						<div className="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-background/80">
							<p>{t("ui.sound.editor.failed")}</p>
							<Button
								type="button"
								variant="outline"
								size="sm"
								onClick={() => void open()}
							>
								{t("ui.sound.editor.retry")}
							</Button>
						</div>
					)}
					{doc === null && load === "loading" && (
						<p
							role="status"
							className="absolute inset-0 flex items-center justify-center gap-2 text-sm text-muted-foreground"
						>
							<Loader2 aria-hidden="true" className="size-4 animate-spin" />
							{t("ui.sound.editor.loading")}
						</p>
					)}
				</div>
				<aside
					aria-label={t("ui.sound.editor.panels")}
					className="flex shrink-0 flex-col border-border border-t bg-ed-panel md:w-80 md:overflow-y-auto md:border-t-0 md:border-l"
				>
					<Inspector />
					<FxRack />
					<AnalysisPanel />
					<MarkersPanel />
				</aside>
			</div>
		</section>
	);
}

// The Sound Editor of one audio document (SDD-012 section 26): a time line, a transport, the inspector, the effect
// rack, the meters and the markers. It sends commands and draws what the server answers.
export default function SoundEditor({
	audioId,
}: {
	audioId: string;
}): ReactNode {
	const transport = useMemo(() => new HttpTransport(API_BASE), []);
	const api = useMemo(() => createSoundApi(transport), [transport]);
	const store = useMemo(() => createSoundStore(api, audioId), [api, audioId]);

	useEffect(() => {
		void store.getState().open();
		const timer = window.setInterval(() => {
			if (document.visibilityState === "visible") void store.getState().poll();
		}, POLL_MS);
		return () => window.clearInterval(timer);
	}, [store]);

	return (
		<SoundEditorProvider store={store} api={api}>
			<Body />
		</SoundEditorProvider>
	);
}
