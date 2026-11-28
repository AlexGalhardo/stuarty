import { Link } from "@inertiajs/react";
import { ArrowLeft, History, MessagesSquare } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";

import UntrustedText from "@/components/UntrustedText";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/lib/i18n";
import NotificationBell from "../shell/NotificationBell";
import { useShell } from "../shell/ShellContext";
import { ExportTool } from "./export/ExportDialog";
import { useSound, useSoundStore } from "./state/context";
import VersionsTool from "./VersionsDialog";

function ChatButton(): ReactNode {
	const t = useT();
	const { chatOpen, openChat, chatButton } = useShell();
	return (
		<Button
			ref={chatButton}
			type="button"
			variant="outline"
			size="sm"
			className="h-8 px-3 font-semibold"
			aria-label={t("ui.chat.open")}
			aria-expanded={chatOpen}
			aria-controls="chat-panel"
			onClick={openChat}
			data-testid="chat-toggle"
		>
			<MessagesSquare aria-hidden="true" className="size-4" />
			{t("ui.shell.chat")}
		</Button>
	);
}

// The name of the sound, edited in place: Enter or leaving the field sends audio.set.
function NameField(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const name = doc?.name ?? "";
	const [draft, setDraft] = useState(name);
	useEffect(() => setDraft(name), [name]);
	const commit = (): void => {
		if (draft.trim() !== "" && draft !== name) {
			void store
				.getState()
				.send([{ op: "audio.set", args: { name: draft.trim() } }]);
		} else setDraft(name);
	};
	return (
		<Input
			aria-label={t("ui.sound.editor.name")}
			placeholder={t("ui.sound.editor.name_ph")}
			title={t("ui.sound.editor.name_help")}
			value={draft}
			data-testid="sound-name"
			className="h-8 w-56 min-w-0"
			onChange={(event) => setDraft(event.target.value)}
			onBlur={commit}
			onKeyDown={(event) => event.key === "Enter" && commit()}
		/>
	);
}

// The top bar: the way back, the name, the revision, the lint count, the versions and the export.
export default function TopBar(): ReactNode {
	const t = useT();
	const doc = useSound((s) => s.doc);
	const load = useSound((s) => s.load);
	return (
		<header className="flex min-h-12 shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-b border-border bg-ed-panel px-3 py-2 lg:h-12 lg:flex-nowrap lg:py-0">
			<img src="/icon.png" alt="" className="size-6 shrink-0" />
			<Button asChild variant="ghost" size="icon-sm">
				<Link href="/edit-sound" aria-label={t("ui.sound.editor.back")}>
					<ArrowLeft aria-hidden="true" />
				</Link>
			</Button>
			{doc === null ? (
				<h1 className="text-sm font-semibold">
					{t(
						load === "failed"
							? "ui.sound.editor.title"
							: "ui.sound.editor.loading",
					)}
				</h1>
			) : (
				<>
					<h1 className="sr-only">
						<UntrustedText>{doc.name}</UntrustedText>
					</h1>
					<NameField />
					<Badge
						variant="secondary"
						className="border-0 bg-surface-hover tabular-nums"
					>
						<History aria-hidden="true" />
						{t("ui.sound.editor.rev_short", { revision: doc.revision })}
					</Badge>
					{doc.lint.errors + doc.lint.warnings > 0 && (
						<Badge variant="secondary" data-testid="sound-lint">
							{t("ui.sound.editor.findings", {
								count: doc.lint.errors + doc.lint.warnings,
							})}
						</Badge>
					)}
				</>
			)}
			<span className="ml-auto" />
			<NotificationBell />
			<ChatButton />
			<VersionsTool />
			<ExportTool />
		</header>
	);
}
