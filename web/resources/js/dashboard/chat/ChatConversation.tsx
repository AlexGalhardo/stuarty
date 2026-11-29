import { Link } from "@inertiajs/react";
import {
	type FormEvent,
	type KeyboardEvent,
	type ReactNode,
	useEffect,
	useId,
	useRef,
	useState,
} from "react";
import { FailureNote } from "@/components/Failure";
import { FieldLabel } from "@/components/FieldHelp";
import { Notice } from "@/components/Notice";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useLocale, useT } from "@/lib/i18n";
import { PersonOnlyNote, useSession } from "@/lib/session";
import { formatMoney, parseMicros } from "../approval/money";
import ActivityStrip from "./ActivityStrip";
import ChatEventView from "./ChatEventView";
import { canSend, isBusy, isVisible, openRequests } from "./chatState";
import StarterPrompts from "./StarterPrompts";
import type { ChatPanelState } from "./useChat";

const SELECT =
	"h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50";

const isPersonTurn = (e: { kind: string }): boolean =>
	e.kind === "user_message";

// The conversation: the project and the agent, what was said, and the box to say more. It draws
// what the service says; whether a message may be sent is the state the server reports.
export default function ChatConversation({
	chat,
	composerRef,
}: {
	chat: ChatPanelState;
	composerRef: React.RefObject<HTMLTextAreaElement | null>;
}): ReactNode {
	const t = useT();
	const { privileged } = useSession();
	const ids = useId();
	const [text, setText] = useState("");
	const [profile, setProfile] = useState("");
	const [budget, setBudget] = useState("1");
	const [autoEditsOf, setAutoEditsOf] = useState<string | null>(null);
	const locale = useLocale();
	const [confirmDelete, setConfirmDelete] = useState(false);
	const log = useRef<HTMLDivElement | null>(null);
	const stuck = useRef(true);
	const lastTop = useRef(0);

	const { session, events, profiles } = chat;
	const state = session?.state ?? null;
	const waiting = new Set(
		openRequests(events).map((e) => e.permission?.request_id ?? ""),
	);
	const names = profiles?.profiles.map((p) => p.name) ?? [];
	const chosen =
		profile !== "" && names.includes(profile) ? profile : (names[0] ?? "");
	const live = session?.live === true;
	const onProvider = session?.mode === "api_key" || session?.mode === "oauth";
	// the switch is of one session: another one starts with it off
	const sessionId = session?.id ?? null;
	const autoEdits = sessionId !== null && autoEditsOf === sessionId;
	// a provider profile starts a session that waits for the approval of its budget (SDD-015 section 12)
	const providerChosen =
		profiles?.profiles.some(
			(p) => p.name === chosen && (p.mode === "api_key" || p.mode === "oauth"),
		) === true;
	// what is not an amount starts nothing: sent as 0, the service would take it as its default budget
	const budgetMicros = parseMicros(budget) ?? 0;
	const budgetMissing = providerChosen && budgetMicros <= 0;
	// What drives a chat is refused to a session that is not a person's; reading and exporting it are not.
	const personOnly = privileged ? undefined : `${ids}-person-only`;

	// follow the conversation while the person is at the bottom of it
	// biome-ignore lint/correctness/useExhaustiveDependencies: scroll after every new event
	useEffect(() => {
		const el = log.current;
		if (el !== null && stuck.current) el.scrollTop = el.scrollHeight;
	}, [events]);

	const submit = async (event: FormEvent): Promise<void> => {
		event.preventDefault();
		const message = text.trim();
		if (message === "" || !canSend(state) || chat.busy) return;
		setText("");
		await chat.send(message, onProvider ? autoEdits : undefined);
	};

	const onKey = (event: KeyboardEvent<HTMLTextAreaElement>): void => {
		if (
			event.key === "Enter" &&
			!event.shiftKey &&
			!event.nativeEvent.isComposing
		) {
			void submit(event);
		}
	};

	return (
		// In a short window (a phone on its side, 400 % zoom) what does not fit scrolls, so the composer is always
		// reachable; the padding keeps the focus ring of the log from being cut at the edge
		<div className="-mx-1 flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-1">
			<div className="grid grid-cols-2 gap-2">
				<div className="flex flex-col gap-1">
					<Label htmlFor={`${ids}-project`} className="text-xs">
						{t("ui.chat.project")}
					</Label>
					<select
						id={`${ids}-project`}
						className={SELECT}
						value={chat.projectId ?? ""}
						onChange={(event) => chat.selectProject(event.target.value)}
					>
						{chat.projects.map((p) => (
							<option key={p.id} value={p.id}>
								{p.name}
							</option>
						))}
					</select>
				</div>
				<div className="flex flex-col gap-1">
					<Label htmlFor={`${ids}-agent`} className="text-xs">
						{t("ui.chat.agent_label")}
					</Label>
					<select
						id={`${ids}-agent`}
						className={SELECT}
						value={chosen}
						onChange={(event) => setProfile(event.target.value)}
					>
						{names.map((n) => (
							<option key={n} value={n}>
								{n}
							</option>
						))}
					</select>
				</div>
			</div>
			{providerChosen && (
				<div className="flex flex-col gap-1" data-testid="chat-budget">
					<FieldLabel
						htmlFor={`${ids}-budget`}
						label={t("ui.chat.budget_label")}
						help={t("ui.chat.budget_field_help")}
					/>
					<Input
						id={`${ids}-budget`}
						placeholder={t("ui.chat.budget_ph")}
						inputMode="decimal"
						value={budget}
						aria-invalid={budgetMissing}
						onChange={(event) => setBudget(event.target.value)}
					/>
					<p className="text-xs text-text-muted">{t("ui.chat.budget_help")}</p>
				</div>
			)}
			{session !== null &&
				session.mode !== undefined &&
				session.mode !== "local_acp" &&
				state === "starting" && (
					<Notice
						tone="info"
						title={t("ui.chat.budget_pending")}
						data-testid="chat-budget-pending"
					>
						<Link href="/approvals" className="underline">
							{t("ui.chat.open_approvals")}
						</Link>
					</Notice>
				)}
			<div className="flex flex-wrap items-center gap-2">
				<Button
					size="sm"
					disabled={
						!privileged ||
						chat.busy ||
						chat.projectId === null ||
						chosen === "" ||
						budgetMissing
					}
					aria-describedby={personOnly}
					onClick={() =>
						void chat.start(chosen, providerChosen ? budgetMicros : undefined)
					}
				>
					{live ? t("ui.chat.new_session") : t("ui.chat.start")}
				</Button>
				{isBusy(state) && (
					<Button
						size="sm"
						variant="outline"
						disabled={!privileged || chat.busy}
						aria-describedby={personOnly}
						onClick={() => void chat.cancel(false)}
					>
						{t("ui.chat.stop")}
					</Button>
				)}
				{live && (
					<Button
						size="sm"
						variant="ghost"
						disabled={!privileged || chat.busy}
						aria-describedby={personOnly}
						onClick={() => void chat.cancel(true)}
					>
						{t("ui.chat.end_session")}
					</Button>
				)}
				{session !== null && (
					<>
						<Button
							size="sm"
							variant="ghost"
							disabled={chat.busy}
							onClick={() => void chat.exportMarkdown()}
						>
							{t("ui.chat.export")}
						</Button>
						{confirmDelete ? (
							<Button
								size="sm"
								variant="destructive"
								disabled={!privileged || chat.busy}
								aria-describedby={personOnly}
								onClick={() => {
									setConfirmDelete(false);
									void chat.removeSession();
								}}
							>
								{t("ui.chat.delete_confirm")}
							</Button>
						) : (
							<Button
								size="sm"
								variant="ghost"
								disabled={!privileged || chat.busy}
								aria-describedby={personOnly}
								onClick={() => setConfirmDelete(true)}
							>
								{t("ui.chat.delete")}
							</Button>
						)}
					</>
				)}
			</div>
			<p className="text-xs text-text-muted" data-testid="chat-state">
				{session === null
					? t("ui.chat.no_session")
					: `${t(`ui.chat.state_${state ?? "idle"}`)} · ${
							live
								? chat.live
									? t("ui.chat.live")
									: t("ui.chat.reconnecting")
								: t("ui.chat.not_running")
						}`}
				{session?.end_reason !== undefined && session.end_reason !== "" && (
					<>
						{" · "}
						{t(`ui.chat.ended_${session.end_reason}`)}
					</>
				)}
				{session !== null && (
					<>
						{" · "}
						<UntrustedText>{session.title}</UntrustedText>
					</>
				)}
			</p>
			{session !== null && onProvider && (
				<div
					className="flex flex-col gap-1 text-xs text-text-muted"
					data-testid="chat-provider-session"
				>
					<p>
						<UntrustedText>
							{t("ui.chat.session_provider", { model: session.model ?? "" })}
						</UntrustedText>{" "}
						{t("ui.chat.provider_privacy")}
					</p>
					{session.budget_currency !== undefined && (
						<p>
							{t("ui.chat.budget_left", {
								amount: formatMoney(
									{
										micros: session.budget_left_micros ?? 0,
										currency: session.budget_currency,
									},
									locale,
								),
							})}
						</p>
					)}
					{live && (
						<label
							htmlFor={`${ids}-auto-edits`}
							className="flex items-center gap-2"
						>
							<input
								id={`${ids}-auto-edits`}
								type="checkbox"
								checked={autoEdits}
								disabled={!privileged}
								aria-describedby={personOnly}
								onChange={(event) =>
									setAutoEditsOf(event.target.checked ? session.id : null)
								}
							/>
							{t("ui.chat.edits_auto_label")}
						</label>
					)}
				</div>
			)}
			<FailureNote failure={chat.failure} />
			{session !== null && <ActivityStrip activity={chat.activity} />}
			<div
				ref={log}
				role="log"
				aria-label={t("ui.chat.conversation")}
				aria-live="polite"
				aria-relevant="additions text"
				// biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable log must be reachable by keyboard
				tabIndex={0}
				onScroll={(event) => {
					const el = event.currentTarget;
					// A scroll event can arrive after more content did, far from the new bottom: only a move up
					// means the person left it.
					if (el.scrollHeight - el.scrollTop - el.clientHeight < 48) {
						stuck.current = true;
					} else if (el.scrollTop < lastTop.current) {
						stuck.current = false;
					}
					lastTop.current = el.scrollTop;
				}}
				className="min-h-40 flex-1 overflow-y-auto rounded-lg border border-border bg-surface-sunken p-2 focus-visible:ring-3 focus-visible:ring-ring/50"
				data-testid="chat-log"
			>
				<ol className="flex flex-col gap-2">
					{events.filter(isVisible).map((event) => (
						<ChatEventView
							key={event.seq}
							event={event}
							open={waiting.has(event.permission?.request_id ?? "")}
							busy={chat.busy}
							personOnly={personOnly}
							agent={session?.profile ?? null}
							activity={chat.activity}
							onAnswer={(id, answer) => void chat.answer(id, answer)}
						/>
					))}
				</ol>
			</div>
			{session !== null && canSend(state) && !events.some(isPersonTurn) && (
				<StarterPrompts
					kind={chat.projects.find((p) => p.id === chat.projectId)?.kind}
					onPick={(sentence) => {
						setText(sentence);
						composerRef.current?.focus();
					}}
				/>
			)}
			<form
				onSubmit={(event) => void submit(event)}
				className="flex flex-col gap-2"
			>
				<Label htmlFor={`${ids}-message`} className="text-xs">
					{t("ui.chat.composer_label")}
				</Label>
				<Textarea
					id={`${ids}-message`}
					ref={composerRef}
					placeholder={t("ui.help.g3.chat_composer_ph")}
					value={text}
					maxLength={20000}
					disabled={!privileged || !canSend(state)}
					aria-describedby={personOnly}
					onChange={(event) => setText(event.target.value)}
					onKeyDown={onKey}
					className="min-h-16"
				/>
				<div className="flex items-center justify-between gap-2">
					<span className="text-xs text-text-muted">
						{t("ui.chat.composer_hint")}
					</span>
					<Button
						type="submit"
						size="sm"
						disabled={
							!privileged || !canSend(state) || chat.busy || text.trim() === ""
						}
						aria-describedby={personOnly}
					>
						{t("ui.chat.send")}
					</Button>
				</div>
				<PersonOnlyNote id={`${ids}-person-only`} />
			</form>
		</div>
	);
}
