import { Bot, Settings2, X } from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";

import { LoadingState } from "@/components/LoadingState";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import { useShell } from "../../shell/ShellContext";
import ChatConversation from "./ChatConversation";
import ProfileSetup from "./ProfileSetup";

const NO_PROFILES = {
	profiles: [],
	suggestions: [],
	can_write: false,
	available: false,
};

// The chat panel of the right dock (SDD-017, RF-313): the Chat button of the top bar opens the
// conversation with the agent the user hosts. The project it talks about is the one in the address
// when there is one, else the one the person picked last (the shell reads it, so the scene bar and
// the panel show the same session). It sends the person's words to the server and draws what
// comes back; everything the agent writes is text.
export default function ChatDock(): ReactNode {
	const t = useT();
	const {
		chat,
		chatOpen: open,
		setChatOpen: setOpen,
		chatConnection,
		clearChatConnection,
		chatButton: toggle,
	} = useShell();
	const [asked, setAsked] = useState(false);
	// The setup is open because the person asked for it here, or picked a connection on the Connections page.
	const managing = asked || chatConnection !== null;
	const setManaging = (on: boolean): void => {
		setAsked(on);
		if (!on) clearChatConnection();
	};
	const composer = useRef<HTMLTextAreaElement | null>(null);
	const heading = useRef<HTMLHeadingElement | null>(null);
	const closed = useRef(false);
	const ready = chat.profiles !== null;
	const connected = (chat.profiles?.profiles.length ?? 0) > 0;
	const showSetup = ready && (!connected || managing);

	// The panel takes the focus when it opens (the button that had it is gone), the composer takes it when
	// the conversation is ready, and the button gets it back on close
	useEffect(() => {
		if (open) heading.current?.focus();
	}, [open]);
	// A connection picked with the panel already open moves the focus to it as well
	useEffect(() => {
		if (chatConnection !== null) heading.current?.focus();
	}, [chatConnection]);
	const { needProfiles } = chat;
	useEffect(() => {
		if (open) needProfiles();
	}, [open, needProfiles]);
	useEffect(() => {
		if (open && connected && !managing) composer.current?.focus();
		if (!open && closed.current) {
			closed.current = false;
			toggle.current?.focus();
		}
	}, [open, connected, managing, toggle]);

	const close = (): void => {
		closed.current = true;
		setManaging(false);
		setOpen(false);
	};

	// Closed, the panel is nothing: the Chat button of the top bar opens it (SDD-012 section 23.4).
	if (!open) return null;

	return (
		<aside
			id="chat-panel"
			aria-label={t("ui.chat.title")}
			data-testid="chat-panel"
			onKeyDown={(event) => {
				if (event.key === "Escape") close();
			}}
			className="flex h-dvh w-full flex-col gap-3 border-s border-border bg-surface p-4 z-50 max-md:fixed max-md:inset-0 md:sticky md:top-0 md:w-[26rem]"
		>
			<header className="flex items-center justify-between gap-2 border-b border-border pb-3">
				<div className="flex items-center gap-2">
					<span
						aria-hidden="true"
						className="flex size-8 items-center justify-center rounded-md bg-agent-soft text-agent-text"
					>
						<Bot className="size-4" />
					</span>
					<h2 ref={heading} tabIndex={-1} className="text-lg font-semibold">
						{t("ui.chat.title")}
					</h2>
				</div>
				<div className="flex items-center gap-1">
					{ready && connected && (
						<Button
							type="button"
							size="icon-sm"
							variant="ghost"
							aria-pressed={managing}
							aria-label={t("ui.chat.manage")}
							onClick={() => setManaging(!managing)}
							data-testid="chat-manage"
						>
							<Settings2 aria-hidden="true" />
						</Button>
					)}
					<Button
						type="button"
						size="icon-sm"
						variant="ghost"
						aria-label={t("ui.chat.close")}
						onClick={close}
						data-testid="chat-close"
					>
						<X aria-hidden="true" />
					</Button>
				</div>
			</header>
			{!ready ? (
				<LoadingState message={t("ui.chat.loading")} />
			) : showSetup ? (
				<section
					aria-label={t("ui.chat.manage")}
					// biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be reachable by keyboard
					tabIndex={0}
					className="min-h-0 flex-1 overflow-y-auto focus-visible:ring-3 focus-visible:ring-ring/50"
				>
					<ProfileSetup
						profiles={chat.profiles ?? NO_PROFILES}
						busy={chat.busy}
						failure={chat.failure}
						onSave={chat.saveProfile}
						connection={chatConnection}
						onSaveProvider={async (name, connectionId, model) => {
							const saved = await chat.saveProviderProfile(
								name,
								connectionId,
								model,
							);
							// Set up from the Connections page, the next step is the conversation
							if (saved && chatConnection !== null) setManaging(false);
							return saved;
						}}
						listProviders={chat.listProviders}
						listModels={chat.listModels}
						onRemove={(name) => void chat.removeProfile(name)}
					/>
				</section>
			) : (
				<ChatConversation chat={chat} composerRef={composer} />
			)}
		</aside>
	);
}
