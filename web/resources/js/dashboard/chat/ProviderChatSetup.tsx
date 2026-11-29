import { Link } from "@inertiajs/react";
import { type FormEvent, type ReactNode, useEffect, useState } from "react";

import { type Failure, FailureNote } from "@/components/Failure";
import { FieldLabel } from "@/components/FieldHelp";
import { LoadingState } from "@/components/LoadingState";
import { Notice } from "@/components/Notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/lib/i18n";
import type {
	ModelView,
	ProviderListResult,
	ProviderModelsResult,
} from "../../editor/api/types";

const SELECT =
	"h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50";

interface Choice {
	connectionId: string;
	text: string;
}

// The connections the service says a chat may use. It decides, so a ChatGPT sign-in is never in the list. Each is
// named by its label and its provider, with its id only when another one reads the same.
export function chatChoices(list: ProviderListResult): Choice[] {
	const choices = list.providers.flatMap((p) =>
		(p.chat_connections ?? []).map((c) => ({
			connectionId: c.id,
			text: `${c.label} · ${p.name}`,
		})),
	);
	return choices.map((choice) =>
		choices.filter((other) => other.text === choice.text).length > 1
			? { ...choice, text: `${choice.text} · ${choice.connectionId}` }
			: choice,
	);
}

// What the read of the models is doing: a wait of unknown length is the skeleton and the sentence of the design
// system, and a failure that appears is announced.
export function ModelsStatus({
	reading,
	failed,
}: {
	reading: boolean;
	failed: boolean;
}): ReactNode {
	const t = useT();
	if (reading) {
		return <LoadingState message={t("ui.chat.provider_models_reading")} />;
	}
	if (!failed) return null;
	return (
		<Notice
			role="alert"
			tone="warning"
			title={t("ui.chat.provider_models_failed")}
		/>
	);
}

// The first way to connect an agent: chat with a provider the person already connected (SDD-017 section 14,
// ADR-0054). It lists the connections of the providers that can run a chat, reads the models of the one picked
// and saves a profile that names the connection and the model: no program, no path. Sign in with ChatGPT is not
// offered for a chat (D-164): the note says so, and the service refuses it as well.
//
// Reading the models asks the provider, so it is done when the person chooses a connection here or asks for them: a
// connection that came picked from the Connections page is in the form and nothing is read for it.
export default function ProviderChatSetup({
	connection = null,
	busy,
	failure,
	listProviders,
	listModels,
	onSave,
}: {
	connection?: string | null;
	busy: boolean;
	failure: Failure | null;
	listProviders(): Promise<ProviderListResult>;
	listModels(connectionId: string): Promise<ProviderModelsResult>;
	onSave(name: string, connectionId: string, model: string): Promise<boolean>;
}): ReactNode {
	const t = useT();
	const [choices, setChoices] = useState<Choice[] | null>(null);
	const [connectionId, setConnectionId] = useState("");
	// How many times the person asked for models; zero is a connection that came picked and was not read
	const [attempt, setAttempt] = useState(0);
	const [reading, setReading] = useState(false);
	const [modelsFailed, setModelsFailed] = useState(false);
	const [models, setModels] = useState<ModelView[]>([]);
	const [model, setModel] = useState("");
	const [name, setName] = useState("");
	const [loadFailed, setLoadFailed] = useState(false);

	useEffect(() => {
		let alive = true;
		listProviders()
			.then((list) => {
				if (!alive) return;
				const found = chatChoices(list);
				setChoices(found);
				if (found.some((c) => c.connectionId === connection)) {
					setConnectionId(connection ?? "");
				}
			})
			.catch(() => {
				if (alive) setLoadFailed(true);
			});
		return () => {
			alive = false;
		};
	}, [listProviders, connection]);

	useEffect(() => {
		// Nothing of another connection is shown or saved while the list of this one is read, or when it cannot be
		setModels([]);
		setModel("");
		setModelsFailed(false);
		if (connectionId === "" || attempt === 0) {
			setReading(false);
			return;
		}
		let alive = true;
		setReading(true);
		listModels(connectionId)
			.then((r) => {
				if (!alive) return;
				const usable = r.models.filter((m) => m.no_tools !== true);
				setModels(usable);
				setModel(usable[0]?.id ?? "");
			})
			.catch(() => {
				if (alive) setModelsFailed(true);
			})
			.finally(() => {
				if (alive) setReading(false);
			});
		return () => {
			alive = false;
		};
	}, [connectionId, attempt, listModels]);

	const submit = async (event: FormEvent): Promise<void> => {
		event.preventDefault();
		if (await onSave(name.trim(), connectionId, model)) {
			setName("");
		}
	};

	return (
		<section
			aria-labelledby="chat-provider-title"
			className="flex flex-col gap-3"
			data-testid="chat-provider-setup"
		>
			<h3 id="chat-provider-title" className="text-sm font-medium">
				{t("ui.chat.provider_title")}
			</h3>
			<p className="text-xs text-text-muted">{t("ui.chat.provider_text")}</p>
			<ol
				className="flex list-decimal flex-col gap-1 pl-5 text-sm"
				data-testid="chat-provider-ways"
			>
				<li>
					<Link href="/connections" className="underline">
						{t("ui.chat.provider_way_sign_in")}
					</Link>
				</li>
				<li>
					<Link href="/connections" className="underline">
						{t("ui.chat.provider_way_key")}
					</Link>
				</li>
			</ol>
			<FailureNote failure={failure} />
			{loadFailed && (
				<Notice tone="warning" title={t("ui.chat.provider_load_failed")} />
			)}
			{choices !== null && choices.length === 0 && (
				<Notice
					tone="info"
					title={t("ui.chat.provider_none_title")}
					data-testid="chat-provider-none"
				>
					{t("ui.chat.provider_none")}
				</Notice>
			)}
			{choices !== null && choices.length > 0 && (
				<form
					onSubmit={(event) => void submit(event)}
					className="flex flex-col gap-3"
					data-testid="chat-provider-form"
				>
					<div className="flex flex-col gap-1">
						<Label htmlFor="chat-provider-connection" className="text-xs">
							{t("ui.chat.provider_connection")}
						</Label>
						<select
							id="chat-provider-connection"
							className={SELECT}
							value={connectionId}
							onChange={(event) => {
								setConnectionId(event.target.value);
								setAttempt((n) => n + 1);
							}}
						>
							<option value="">{t("ui.chat.provider_pick")}</option>
							{choices.map((c) => (
								<option key={c.connectionId} value={c.connectionId}>
									{c.text}
								</option>
							))}
						</select>
					</div>
					<div className="flex flex-col gap-1">
						<Label htmlFor="chat-provider-model" className="text-xs">
							{t("ui.chat.provider_model")}
						</Label>
						<select
							id="chat-provider-model"
							className={SELECT}
							value={model}
							disabled={models.length === 0}
							onChange={(event) => setModel(event.target.value)}
						>
							{models.map((m) => (
								<option key={m.id} value={m.id}>
									{m.id}
								</option>
							))}
						</select>
						<ModelsStatus reading={reading} failed={modelsFailed} />
						{connectionId !== "" && (attempt === 0 || modelsFailed) && (
							<div className="flex flex-col items-start gap-1">
								<p
									id="chat-provider-read-note"
									className="text-xs text-text-muted"
								>
									{t("ui.chat.provider_models_note")}
								</p>
								<Button
									type="button"
									variant="outline"
									size="sm"
									aria-describedby="chat-provider-read-note"
									onClick={() => setAttempt((n) => n + 1)}
									data-testid="chat-provider-read-models"
								>
									{t("ui.chat.provider_models_read")}
								</Button>
							</div>
						)}
					</div>
					<div className="flex flex-col gap-1">
						<FieldLabel
							htmlFor="chat-provider-name"
							label={t("ui.chat.profile_name")}
							help={t("ui.chat.provider_name_help")}
						/>
						<Input
							id="chat-provider-name"
							placeholder={t("ui.chat.provider_name_ph")}
							value={name}
							maxLength={32}
							autoComplete="off"
							onChange={(event) => setName(event.target.value)}
						/>
					</div>
					<Notice tone="info" title={t("ui.chat.provider_privacy_title")}>
						{t("ui.chat.provider_privacy")}
					</Notice>
					<Button
						type="submit"
						disabled={
							busy || name.trim() === "" || connectionId === "" || model === ""
						}
					>
						{t("ui.chat.save_profile")}
					</Button>
				</form>
			)}
			<p
				className="text-xs text-text-muted"
				data-testid="chat-provider-chatgpt"
			>
				{t("ui.chat.provider_chatgpt_note")}
			</p>
		</section>
	);
}
