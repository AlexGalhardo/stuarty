import { Head, Link } from "@inertiajs/react";
import { AudioWaveform, Mic, Square, Upload } from "lucide-react";
import {
	type ChangeEvent,
	type DragEvent,
	type FormEvent,
	type ReactNode,
	useCallback,
	useEffect,
	useMemo,
	useRef,
	useState,
} from "react";

import { EmptyState } from "@/components/EmptyState";
import { type Failure, FailureNote, failureOf } from "@/components/Failure";
import { FieldLabel } from "@/components/FieldHelp";
import { ListRow } from "@/components/ListRow";
import { LoadingState } from "@/components/LoadingState";
import { PageHeader } from "@/components/PageHeader";
import { SectionTitle } from "@/components/SectionTitle";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/cn";
import {
	canPickFiles,
	DESKTOP_READY_EVENT,
	getDesktopBridge,
} from "@/lib/desktopBridge";
import { useT } from "@/lib/i18n";
import { HttpTransport } from "../../editor/api/http";
import { API_BASE, createSoundApi } from "../../sound-editor/api/soundApi";
import type {
	SoundCreateResult,
	SoundSummary,
} from "../../sound-editor/api/types";
import { TakeRecorder } from "../../sound-editor/takeRecorder";

const NAME_MAX = 120;

type Loaded =
	| { state: "loading" }
	| { state: "failed"; failure: Failure }
	| { state: "ready"; sounds: SoundSummary[] };

function SoundRows({ sounds }: { sounds: readonly SoundSummary[] }): ReactNode {
	const t = useT();
	return (
		<ul
			data-testid="sound-list"
			className="divide-y divide-border overflow-hidden rounded-lg border border-border bg-surface"
		>
			{sounds.map((sound) => (
				<ListRow
					key={sound.sound_id}
					leading={<AudioWaveform aria-hidden="true" className="size-5" />}
					title={
						<Link
							href={`/edit-sound/${sound.sound_id}`}
							className="after:absolute after:inset-0 hover:underline"
						>
							<UntrustedText>{sound.name}</UntrustedText>
						</Link>
					}
					meta={t("ui.sound.index.meta", {
						seconds: Math.round(sound.duration_ms / 1000),
						tracks: sound.tracks,
					})}
					className="relative"
				/>
			))}
		</ul>
	);
}

// The project of `?project=<id>` (SDD-026 section 10): the list shows its sounds and a new sound is linked to it.
// The server checks the id; the page only carries it.
export function projectOfSearch(search: string): string | undefined {
	const id = new URLSearchParams(search).get("project");
	return id === null || id === "" ? undefined : id;
}

// Edit Sound (SDD-012 section 26): drop a sound or a video here, record a take or begin with an empty mix, with no
// project (RF-341). `?asset=<hash>` opens a Sound Asset of the library straight in the editor, and `?project=<id>`
// links what is made here to that project.
export default function Index(): ReactNode {
	const t = useT();
	const api = useMemo(() => createSoundApi(new HttpTransport(API_BASE)), []);
	const [projectId] = useState(() =>
		typeof window === "undefined"
			? undefined
			: projectOfSearch(window.location.search),
	);
	const linked = useMemo(
		() => (projectId === undefined ? {} : { project_id: projectId }),
		[projectId],
	);
	const [loaded, setLoaded] = useState<Loaded>({ state: "loading" });
	const [name, setName] = useState("");
	const [busy, setBusy] = useState(false);
	const [label, setLabel] = useState<string | null>(null);
	const [failure, setFailure] = useState<Failure | null>(null);
	const [dragging, setDragging] = useState(false);
	const [recording, setRecording] = useState(false);
	const [desktopPick, setDesktopPick] = useState(() =>
		canPickFiles(getDesktopBridge()),
	);
	const fileRef = useRef<HTMLInputElement | null>(null);
	// A take of the launcher starts at once and becomes a sound when it stops; leaving the page throws it away and
	// closes the microphone.
	const openTake = useRef<(take: Blob) => void>(() => {});
	const take = useMemo(
		() =>
			new TakeRecorder(
				null,
				{
					begin: () => ({
						mixFrom: null,
						done: (blob) => openTake.current(blob),
					}),
				},
				{ countIn: 0 },
			),
		[],
	);
	useEffect(() => {
		const unsubscribe = take.subscribe(() =>
			setRecording(take.phase !== "idle"),
		);
		return () => {
			unsubscribe();
			take.discard();
		};
	}, [take]);
	const assetHandled = useRef(false);

	const opened = useCallback((result: SoundCreateResult): void => {
		if (result.state === "pending" || result.sound_id === undefined) {
			setFailure({ code: "E_ASSET_NOT_READY", message: result.text });
			setBusy(false);
			setLabel(null);
			return;
		}
		window.location.assign(`/edit-sound/${result.sound_id}`);
	}, []);

	const run = useCallback(
		async (
			text: string,
			task: () => Promise<SoundCreateResult>,
		): Promise<void> => {
			setBusy(true);
			setLabel(text);
			setFailure(null);
			try {
				opened(await task());
			} catch (error) {
				setFailure(failureOf(error));
				setBusy(false);
				setLabel(null);
			}
		},
		[opened],
	);

	const openFile = useCallback(
		(file: Blob, fileName: string) =>
			run(t("ui.sound.dropzone.uploading", { name: fileName }), () =>
				api.importFile(file, fileName, linked),
			),
		[api, linked, run, t],
	);
	openTake.current = (blob) => void openFile(blob, `take-${Date.now()}.webm`);

	const openPath = useCallback(
		(path: string) =>
			run(t("ui.sound.dropzone.opening"), () =>
				api.create({ path, wait_ms: 25000, ...linked }),
			),
		[api, linked, run, t],
	);

	// Auto-open when arriving via /edit-sound?asset=<hash>.
	useEffect(() => {
		if (assetHandled.current || typeof window === "undefined") return;
		const hash = new URLSearchParams(window.location.search).get("asset");
		if (!hash) return;
		assetHandled.current = true;
		void run(t("ui.sound.dropzone.opening_asset"), () =>
			api.create({ hash, wait_ms: 25000, ...linked }),
		);
	}, [api, linked, run, t]);

	// Desktop bridge integration for the native file picker and for files dropped on the window.
	useEffect(() => {
		let unsub: (() => void) | undefined;
		const attach = (): void => {
			const bridge = getDesktopBridge();
			setDesktopPick(canPickFiles(bridge));
			unsub?.();
			unsub = bridge?.onDropPaths?.((paths) => {
				if (paths.length > 0) void openPath(paths[0]);
			});
		};
		attach();
		window.addEventListener(DESKTOP_READY_EVENT, attach);
		return () => {
			window.removeEventListener(DESKTOP_READY_EVENT, attach);
			unsub?.();
		};
	}, [openPath]);

	useEffect(() => {
		let live = true;
		api
			.list(projectId)
			.then((result) => {
				if (live) setLoaded({ state: "ready", sounds: result.sounds });
			})
			.catch((error: unknown) => {
				if (live) setLoaded({ state: "failed", failure: failureOf(error) });
			});
		return () => {
			live = false;
		};
	}, [api, projectId]);

	async function choose(): Promise<void> {
		if (desktopPick) {
			const paths = await getDesktopBridge()?.pickFiles?.();
			if (paths && paths.length > 0) await openPath(paths[0]);
			return;
		}
		fileRef.current?.click();
	}

	function onFile(event: ChangeEvent<HTMLInputElement>): void {
		const file = event.target.files?.[0];
		event.target.value = "";
		if (file) void openFile(file, file.name);
	}

	function onDrop(event: DragEvent<HTMLElement>): void {
		event.preventDefault();
		setDragging(false);
		const file = event.dataTransfer.files?.[0];
		if (file) void openFile(file, file.name);
	}

	async function toggleRecording(): Promise<void> {
		if (recording) {
			take.stop();
			return;
		}
		await take.start();
		if (take.denied) {
			setFailure({
				code: "E_PERMISSION",
				message: t("ui.sound.record.denied"),
			});
		}
	}

	async function create(event: FormEvent<HTMLFormElement>): Promise<void> {
		event.preventDefault();
		await run(t("ui.sound.dropzone.creating"), () =>
			api.create(
				name.trim() === "" ? linked : { name: name.trim(), ...linked },
			),
		);
	}

	return (
		<>
			<Head title={t("ui.sound.index.title")} />
			<div className="mx-auto flex max-w-6xl flex-col gap-8">
				<PageHeader
					title={t("ui.sound.index.title")}
					description={t("ui.sound.index.intro")}
				/>

				<section
					aria-label={t("ui.sound.dropzone.section")}
					className="flex flex-col gap-3"
					onDragOver={(event) => {
						event.preventDefault();
						setDragging(true);
					}}
					onDragLeave={(event) => {
						event.preventDefault();
						setDragging(false);
					}}
					onDrop={onDrop}
				>
					<div
						data-testid="edit-sound-dropzone"
						className={cn(
							"flex flex-col items-center justify-center gap-4 rounded-xl border-2 border-dashed bg-surface px-6 py-8 text-center transition-colors",
							dragging
								? "border-primary bg-primary/5"
								: "border-border hover:border-primary/50",
						)}
					>
						<div className="flex size-12 items-center justify-center rounded-full bg-surface-sunken text-foreground">
							<Upload aria-hidden="true" className="size-6" />
						</div>
						<div className="flex max-w-md flex-col gap-1">
							<h2 className="text-base font-semibold text-foreground">
								{t("ui.sound.dropzone.title")}
							</h2>
							<p className="text-sm text-muted-foreground">
								{t("ui.sound.dropzone.subtitle")}
							</p>
						</div>
						<input
							ref={fileRef}
							type="file"
							accept="audio/*,video/*"
							tabIndex={-1}
							aria-label={t("ui.sound.dropzone.choose")}
							className="sr-only"
							data-testid="edit-sound-file-input"
							onChange={onFile}
						/>
						<div className="flex flex-wrap items-center justify-center gap-3">
							<Button
								type="button"
								disabled={busy}
								onClick={() => void choose()}
								data-testid="edit-sound-choose-file"
							>
								<AudioWaveform aria-hidden="true" className="size-4" />
								{t("ui.sound.dropzone.choose")}
							</Button>
							<Button
								type="button"
								variant={recording ? "destructive" : "outline"}
								disabled={busy}
								aria-pressed={recording}
								onClick={() => void toggleRecording()}
								data-testid="edit-sound-record"
							>
								{recording ? (
									<Square aria-hidden="true" className="size-4" />
								) : (
									<Mic aria-hidden="true" className="size-4" />
								)}
								{t(
									recording ? "ui.sound.record.stop" : "ui.sound.record.start",
								)}
							</Button>
						</div>
						{busy && label !== null && (
							<p
								role="status"
								className="text-sm font-medium text-muted-foreground"
							>
								{label}
							</p>
						)}
					</div>
					<FailureNote failure={failure} />
				</section>

				<section
					aria-label={t("ui.sound.index.new")}
					className="flex flex-col gap-3"
				>
					<SectionTitle title={t("ui.sound.index.new")} />
					<form
						onSubmit={(event) => void create(event)}
						className="flex flex-wrap items-end gap-3 rounded-lg border border-border bg-surface p-4"
						data-testid="sound-new-form"
					>
						<div className="flex flex-col gap-1">
							<FieldLabel
								htmlFor="sound-new-name"
								label={t("ui.sound.index.name")}
								help={t("ui.sound.index.name_help")}
							/>
							<Input
								id="sound-new-name"
								value={name}
								maxLength={NAME_MAX}
								onChange={(event) => setName(event.target.value)}
								placeholder={t("ui.sound.index.name_ph")}
							/>
						</div>
						<Button type="submit" disabled={busy}>
							{t("ui.sound.index.create")}
						</Button>
					</form>
				</section>

				<section
					aria-label={t("ui.sound.index.documents")}
					className="flex flex-col gap-3"
				>
					<SectionTitle title={t("ui.sound.index.documents")} />
					{loaded.state === "loading" && (
						<LoadingState message={t("ui.sound.index.loading")} />
					)}
					{loaded.state === "failed" && (
						<FailureNote failure={loaded.failure} />
					)}
					{loaded.state === "ready" && loaded.sounds.length === 0 && (
						<EmptyState
							icon={AudioWaveform}
							level={3}
							title={t("ui.sound.index.empty_title")}
							description={t("ui.sound.index.empty")}
						/>
					)}
					{loaded.state === "ready" && loaded.sounds.length > 0 && (
						<SoundRows sounds={loaded.sounds} />
					)}
				</section>
			</div>
		</>
	);
}
