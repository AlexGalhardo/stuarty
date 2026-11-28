import { Download, FolderPlus } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";

import { type Failure, FailureNote, failureOf } from "@/components/Failure";
import { FieldLabel } from "@/components/FieldHelp";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useLocale, useT } from "@/lib/i18n";
import { localizeLintFinding } from "@/lib/localizeError";
import { fileUrl } from "../api/soundApi";
import type { Finding, SoundExportResult } from "../api/types";
import { useSound, useSoundApi } from "../state/context";

const FORMATS = ["wav", "flac", "mp3", "aac", "opus"] as const;
type Format = (typeof FORMATS)[number];
// The names of the formats are the names of the files, the same in every language.
const FORMAT_NAME: Record<Format, string> = {
	wav: "WAV",
	flac: "FLAC",
	mp3: "MP3",
	aac: "AAC",
	opus: "Opus",
};
const LOSSY: readonly Format[] = ["mp3", "aac", "opus"];

function lufs(value: number | null): string {
	return value === null ? "--" : value.toFixed(1);
}

// The export dialog (SDD-026 section 7): the format, the depth or the bit rate, the tags, the loudness it will be
// rendered to and, when it is done, what the engine measured in the file and where it is.
function ExportDialog({ onClose }: { onClose(): void }): ReactNode {
	const t = useT();
	const locale = useLocale();
	const api = useSoundApi();
	const doc = useSound((s) => s.doc);
	const [format, setFormat] = useState<Format>("wav");
	const [depth, setDepth] = useState("24");
	const [bitrate, setBitrate] = useState("192");
	const [title, setTitle] = useState("");
	const [artist, setArtist] = useState("");
	const [toLibrary, setToLibrary] = useState(false);
	const [busy, setBusy] = useState(false);
	const [failure, setFailure] = useState<Failure | null>(null);
	const [result, setResult] = useState<SoundExportResult | null>(null);
	const [projects, setProjects] = useState<{ id: string; name: string }[]>([]);
	const [project, setProject] = useState("");
	const [sent, setSent] = useState(false);

	useEffect(() => {
		let live = true;
		api
			.listProjects()
			.then((res) => {
				if (!live) return;
				setProjects(res.projects);
				setProject(res.projects[0]?.id ?? "");
			})
			.catch(() => undefined);
		return () => {
			live = false;
		};
	}, [api]);

	if (doc === null) return null;
	const findings = doc.findings;
	const lossy = LOSSY.includes(format);
	const hasDepth = format === "wav" || format === "flac";

	const exportWith = (library: boolean): Promise<SoundExportResult> =>
		api.exportSound(doc.sound_id, {
			format,
			...(hasDepth ? { bit_depth: Number(depth) } : {}),
			...(lossy ? { bitrate_kbps: Number(bitrate) } : {}),
			...(title === "" ? {} : { title }),
			...(artist === "" ? {} : { artist }),
			to_library: library,
		});

	const run = async (): Promise<void> => {
		setBusy(true);
		setFailure(null);
		setResult(null);
		setSent(false);
		try {
			setResult(await exportWith(toLibrary));
		} catch (error) {
			setFailure(failureOf(error));
		} finally {
			setBusy(false);
		}
	};

	// A project takes a file of the library by its hash: an export that was not kept there is kept now (the same
	// options give the same bytes, so it is the same file).
	const send = async (): Promise<void> => {
		if (result === null || project === "") return;
		setBusy(true);
		setFailure(null);
		try {
			let kept = result;
			if (kept.asset === undefined) {
				kept = await exportWith(true);
				setResult(kept);
			}
			if (kept.asset !== undefined) {
				await api.attachExportToProject(project, kept.asset);
				setSent(true);
			}
		} catch (error) {
			setFailure(failureOf(error));
		} finally {
			setBusy(false);
		}
	};

	return (
		<Dialog open onOpenChange={(next) => !next && onClose()}>
			<DialogContent data-testid="sound-export-dialog">
				<DialogTitle>{t("ui.sound.export.title")}</DialogTitle>
				<DialogDescription>{t("ui.sound.export.hint")}</DialogDescription>

				<fieldset className="flex flex-col gap-1 border-0 p-0">
					<legend className="mb-1 text-sm font-medium">
						{t("ui.sound.export.format")}
					</legend>
					<div className="flex flex-wrap gap-4">
						{FORMATS.map((f) => (
							<label key={f} className="flex items-center gap-1 text-sm">
								<input
									type="radio"
									name="sound-export-format"
									value={f}
									checked={format === f}
									data-testid={`sound-export-format-${f}`}
									onChange={() => setFormat(f)}
								/>
								{FORMAT_NAME[f]}
							</label>
						))}
					</div>
				</fieldset>

				<div className="flex flex-wrap items-end gap-3">
					{hasDepth && (
						<div className="flex flex-col gap-1">
							<Label htmlFor="sound-export-depth">
								{t("ui.sound.export.depth")}
							</Label>
							<select
								id="sound-export-depth"
								value={depth}
								onChange={(event) => setDepth(event.target.value)}
								className="h-8 rounded-lg border border-input bg-background px-2 text-sm"
							>
								{(format === "wav" ? ["16", "24", "32"] : ["16", "24"]).map(
									(d) => (
										<option key={d} value={d}>
											{t("ui.sound.export.bits", { bits: d })}
										</option>
									),
								)}
							</select>
						</div>
					)}
					{lossy && (
						<div className="flex w-28 flex-col gap-1">
							<FieldLabel
								htmlFor="sound-export-bitrate"
								label={t("ui.sound.export.bitrate")}
								help={t("ui.sound.export.bitrate_help")}
							/>
							<Input
								id="sound-export-bitrate"
								inputMode="numeric"
								placeholder={t("ui.sound.export.bitrate_ph")}
								value={bitrate}
								onChange={(event) => setBitrate(event.target.value)}
							/>
						</div>
					)}
				</div>

				<div className="grid gap-3 sm:grid-cols-2">
					<div className="flex flex-col gap-1">
						<FieldLabel
							htmlFor="sound-export-title"
							label={t("ui.sound.export.tag_title")}
							help={t("ui.sound.export.tag_help")}
						/>
						<Input
							id="sound-export-title"
							placeholder={t("ui.sound.export.tag_title_ph")}
							value={title}
							onChange={(event) => setTitle(event.target.value)}
						/>
					</div>
					<div className="flex flex-col gap-1">
						<FieldLabel
							htmlFor="sound-export-artist"
							label={t("ui.sound.export.tag_artist")}
							help={t("ui.sound.export.tag_help")}
						/>
						<Input
							id="sound-export-artist"
							placeholder={t("ui.sound.export.tag_artist_ph")}
							value={artist}
							onChange={(event) => setArtist(event.target.value)}
						/>
					</div>
				</div>

				<label className="flex items-center gap-2 text-sm">
					<input
						type="checkbox"
						checked={toLibrary}
						data-testid="sound-export-to-library"
						onChange={(event) => setToLibrary(event.target.checked)}
					/>
					{t("ui.sound.export.to_library")}
				</label>

				<section aria-labelledby="sound-export-findings">
					<h3 id="sound-export-findings" className="mb-1 text-sm font-medium">
						{t("ui.sound.export.findings")}
					</h3>
					{findings.length === 0 ? (
						<p className="text-sm text-muted-foreground">
							{t("ui.sound.export.no_findings")}
						</p>
					) : (
						<ul className="flex max-h-32 flex-col gap-1 overflow-y-auto">
							{findings.map((finding: Finding) => {
								const localized = localizeLintFinding(t, finding, locale);
								return (
									<li
										key={`${finding.code}-${finding.item ?? ""}`}
										className="rounded-md border border-border bg-surface p-2 text-sm"
									>
										<strong>
											{t(
												finding.severity === "error"
													? "ui.sound.export.error"
													: "ui.sound.export.warning",
											)}
										</strong>
										{": "}
										<span lang={localized.localized ? undefined : "en"}>
											<UntrustedText>{localized.message}</UntrustedText>
										</span>
									</li>
								);
							})}
						</ul>
					)}
				</section>

				{failure !== null && <FailureNote failure={failure} />}

				{result !== null && (
					<div
						data-testid="sound-export-result"
						className="flex flex-col gap-2 rounded-md border border-border bg-surface p-3 text-sm"
					>
						<p className="m-0">
							{t("ui.sound.export.done", {
								format: result.format,
								bytes: result.bytes,
								chapters: result.chapters,
							})}
						</p>
						<p
							className="m-0 font-mono text-xs"
							data-testid="sound-export-loudness"
						>
							{t("ui.sound.export.measured", {
								lufs: lufs(result.final.integrated_lufs),
								peak: lufs(result.final.true_peak_dbtp),
							})}
						</p>
						<div className="flex flex-wrap items-center gap-2">
							<Button asChild size="sm" variant="outline">
								<a
									href={fileUrl(result.sound_id, result.path)}
									download
									data-testid="sound-export-download"
								>
									<Download aria-hidden="true" />
									{t("ui.sound.export.download")}
								</a>
							</Button>
							{projects.length > 0 && (
								<>
									<select
										aria-label={t("ui.sound.export.project")}
										value={project}
										onChange={(event) => setProject(event.target.value)}
										className="h-8 rounded-lg border border-input bg-background px-2 text-sm"
									>
										{projects.map((p) => (
											<option key={p.id} value={p.id}>
												{p.name}
											</option>
										))}
									</select>
									<Button
										type="button"
										size="sm"
										variant="outline"
										disabled={busy}
										data-testid="sound-export-send"
										onClick={() => void send()}
									>
										<FolderPlus aria-hidden="true" />
										{t("ui.sound.export.send")}
									</Button>
								</>
							)}
							{sent && (
								<span role="status" className="text-xs text-success-text">
									{t("ui.sound.export.sent")}
								</span>
							)}
						</div>
					</div>
				)}

				<div className="flex justify-end gap-2">
					<Button type="button" variant="outline" onClick={onClose}>
						{t("ui.sound.export.close")}
					</Button>
					<Button
						type="button"
						disabled={busy}
						data-testid="sound-export-run"
						onClick={() => void run()}
					>
						{t("ui.sound.export.run")}
					</Button>
				</div>
			</DialogContent>
		</Dialog>
	);
}

export function ExportTool(): ReactNode {
	const t = useT();
	const doc = useSound((s) => s.doc);
	const [open, setOpen] = useState(false);
	return (
		<>
			<Button
				type="button"
				size="sm"
				className="h-8 px-3 font-semibold"
				disabled={doc === null}
				onClick={() => setOpen(true)}
				data-testid="sound-export-open"
			>
				<Download aria-hidden="true" />
				{t("ui.sound.export.open")}
			</Button>
			{open && <ExportDialog onClose={() => setOpen(false)} />}
		</>
	);
}
