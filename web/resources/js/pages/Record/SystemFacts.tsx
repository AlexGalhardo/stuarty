import { CircleCheck, CircleX } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";

import { useT } from "@/lib/i18n";
import type { RecordingSourcesResult } from "../../editor/api/types";
import {
	blockedKey,
	type Capability,
} from "../../editor/record/browserCapture";

type Permission = "granted" | "prompt" | "denied" | null;

// What the browser says about a device, read without asking for it: the Permissions API reports the state and
// raises no prompt. A browser that does not know the name answers with null and the row says nothing more.
function usePermission(
	name: "microphone" | "camera",
	enabled: boolean,
): Permission {
	const [state, setState] = useState<Permission>(null);
	useEffect(() => {
		if (!enabled || typeof navigator.permissions?.query !== "function") return;
		let active = true;
		let status: PermissionStatus | null = null;
		const read = (): void => {
			if (active && status !== null) setState(status.state);
		};
		navigator.permissions.query({ name: name as PermissionName }).then(
			(result) => {
				status = result;
				read();
				result.addEventListener("change", read);
			},
			() => undefined,
		);
		return () => {
			active = false;
			status?.removeEventListener("change", read);
		};
	}, [name, enabled]);
	return state;
}

interface Row {
	key: string;
	ok: boolean;
	detail: string;
}

// Frames 24b and 24f: what this system lets Stuarty record, from what the service or the browser reported and
// nothing else (SDD-025 section 21.5). Another system is not described.
export function SystemFacts({
	sources,
	capability,
}: {
	sources?: RecordingSourcesResult;
	capability?: Capability;
}): ReactNode {
	const t = useT();
	const browser = capability?.ok === true;
	const microphone = usePermission("microphone", browser);
	const camera = usePermission("camera", browser);
	const permission = (state: Permission): string =>
		state === null ? "" : `. ${t(`ui.record.permission.${state}`)}.`;

	const rows: Row[] = [];
	if (sources !== undefined) {
		const screens = sources.displays.length + sources.windows.length;
		rows.push(
			{
				key: "screen",
				ok: screens > 0,
				detail: t("ui.record.facts.screens", {
					displays: sources.displays.length,
					windows: sources.windows.length,
				}),
			},
			{
				key: "microphone",
				ok: sources.microphones.length > 0,
				detail: t("ui.record.facts.found", {
					count: sources.microphones.length,
				}),
			},
			{
				key: "system_audio",
				ok: sources.system_audio,
				detail: t(
					sources.system_audio
						? "ui.record.facts.available"
						: "ui.record.facts.unavailable",
				),
			},
			{
				key: "camera",
				ok: sources.cameras.length > 0,
				detail: t("ui.record.facts.found", { count: sources.cameras.length }),
			},
			{
				key: "clicks",
				ok: true,
				detail: t("ui.record.facts.native_clicks"),
			},
		);
	} else if (capability?.ok === true) {
		rows.push(
			{
				key: "screen",
				ok: true,
				detail: t("ui.record.facts.available"),
			},
			{
				key: "format",
				ok: true,
				detail: capability.mimeType,
			},
			{
				key: "microphone",
				ok: capability.microphone,
				detail:
					t(
						capability.microphone
							? "ui.record.facts.available"
							: "ui.record.facts.unavailable",
					) + permission(microphone),
			},
			{
				key: "camera",
				ok: capability.camera,
				detail:
					t(
						capability.camera
							? "ui.record.facts.available"
							: "ui.record.facts.unavailable",
					) + permission(camera),
			},
			{
				key: "system_audio",
				ok: true,
				detail: t("ui.record.facts.browser_audio"),
			},
			{
				key: "clicks",
				ok: false,
				detail: t("ui.record.facts.web_clicks"),
			},
		);
	} else if (capability !== undefined) {
		rows.push({
			key: "screen",
			ok: false,
			detail: t(blockedKey(capability.reason)),
		});
	}
	if (rows.length === 0) return null;

	const noClicks = rows.some((row) => row.key === "clicks" && !row.ok);
	// The icon says it to the eye; a detail that already says it is not read twice.
	const status = (row: Row): string => {
		const word = t(
			row.ok ? "ui.record.facts.available" : "ui.record.facts.unavailable",
		);
		return row.detail.startsWith(word) ? "" : `${word}. `;
	};

	return (
		<section
			className="grid gap-2 rounded-lg border border-border bg-surface p-4"
			data-record-facts=""
			aria-labelledby="record-facts"
		>
			<h2 id="record-facts" className="scroll-mt-20 text-base font-semibold">
				{t("ui.record.facts_title")}
			</h2>
			<table className="w-full text-left text-sm">
				<thead className="sr-only">
					<tr>
						<th scope="col">{t("ui.record.facts_feature")}</th>
						<th scope="col">{t("ui.record.facts_status")}</th>
					</tr>
				</thead>
				<tbody className="divide-y divide-border">
					{rows.map((row) => (
						<tr key={row.key} data-record-fact={row.key}>
							<th scope="row" className="py-2 pr-3 font-medium align-top">
								{t(`ui.record.facts.${row.key}`)}
							</th>
							<td className="py-2 text-text-muted">
								<span className="flex items-start gap-2">
									{row.ok ? (
										<CircleCheck
											aria-hidden="true"
											className="mt-0.5 size-4 shrink-0 text-success-text"
										/>
									) : (
										<CircleX
											aria-hidden="true"
											className="mt-0.5 size-4 shrink-0 text-danger-text"
										/>
									)}
									<span>
										<span className="sr-only">{status(row)}</span>
										{row.detail}
									</span>
								</span>
							</td>
						</tr>
					))}
				</tbody>
			</table>
			{noClicks && (
				<p className="text-sm text-text-muted">
					{t("ui.record.facts_no_clicks")}
				</p>
			)}
		</section>
	);
}

const NOTES = ["tab", "limits", "indicator"] as const;

// Frame 24f: what a person must know before they record in a browser.
export function BrowserNotes(): ReactNode {
	const t = useT();
	return (
		<div className="grid gap-4 md:grid-cols-3" data-record-web-notes="">
			{NOTES.map((note) => (
				<section
					key={note}
					className="grid content-start gap-2 rounded-lg border border-border bg-surface p-4"
				>
					<h2 className="text-base font-semibold">
						{t(`ui.record.web_notes.${note}_title`)}
					</h2>
					<p className="text-sm text-text-muted">
						{t(`ui.record.web_notes.${note}_text`)}
					</p>
				</section>
			))}
		</div>
	);
}
