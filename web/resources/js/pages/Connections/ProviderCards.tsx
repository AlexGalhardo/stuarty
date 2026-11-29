import { type FormEvent, type ReactNode, useState } from "react";

import { type Failure, FailureNote, failureOf } from "@/components/Failure";
import { FieldLabel } from "@/components/FieldHelp";
import { SectionTitle } from "@/components/SectionTitle";
import { StatusBadge } from "@/components/StatusBadge";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatDateTime } from "@/lib/format";
import { useLocale, useT } from "@/lib/i18n";
import { PersonOnlyNote, useSession } from "@/lib/session";
import {
	formatMoney,
	microsToInput,
	parseMicros,
} from "../../dashboard/approval/money";
import { chatChoices } from "../../dashboard/chat/ProviderChatSetup";
import { createClient } from "../../editor/api/client";
import { HttpTransport } from "../../editor/api/http";
import type {
	Connection,
	CostSummary,
	ModelView,
	ProviderModelsResult,
	ProviderSignIn,
	ProviderView,
} from "../../editor/api/types";
import { testResultText } from "./testResult";

const LABEL_MAX = 60;

// The providers that have a sign-in of their own text on the button and in the hint; any other with the
// sign-in credential kind has the generic one.
const SIGN_IN_TEXTS = ["openai", "openrouter"];

// The providers whose key is not one string to paste: the card says what to paste.
const KEY_HINTS = ["higgsfield"];

// The capabilities a card can be filtered by, in the order of the filter pills.
const CAPABILITIES = ["text", "image", "video", "voice"] as const;

// A provider that makes images, video or speech has files to fetch: its connection lists the hosts of those files.
function makesMedia(provider: ProviderView): boolean {
	return provider.capabilities.some((c) => c !== "text");
}

// The hosts of the field as the list the connection takes: one text to a list, no business rule (the server
// checks every host).
function splitHosts(text: string): string[] {
	return text
		.split(/[\s,]+/)
		.map((host) => host.trim())
		.filter((host) => host !== "");
}

// A neutral badge with the first letters of the name of the provider: no trademark is drawn.
function Monogram({ name }: { name: string }): ReactNode {
	return (
		<span
			aria-hidden="true"
			className="flex size-9 shrink-0 items-center justify-center rounded-md border border-border bg-surface-raised text-sm font-semibold uppercase text-text-muted"
		>
			{name.replace(/[^\p{L}\p{N}]/gu, "").slice(0, 2)}
		</span>
	);
}

function api() {
	return createClient(new HttpTransport("/api/v1"));
}

// Begin the sign-in of a provider and go to its consent screen. The service builds the address and
// checks the redirect; the page only sends the person there.
async function beginSignIn(
	provider: string,
	connectionId?: string,
): Promise<void> {
	const result = await api().beginProviderSignIn({
		provider,
		redirect_uri: `${window.location.origin}/auth/callback`,
		...(connectionId === undefined ? {} : { connection_id: connectionId }),
	});
	window.location.assign(result.authorize_url);
}

// One model of the catalogue of a provider, with the price that would be used and where it comes
// from. The name is text the provider wrote, so it is shown as text and never as markup; a model
// with no price says so, because nothing can be generated with it until a person sets one.
export function ModelRow({
	model,
	onPrice,
}: {
	model: ModelView;
	onPrice(
		model: ModelView,
		currency: string,
		input: number,
		output: number,
		unit?: "image" | "mchar" | "second",
	): Promise<void>;
}): ReactNode {
	const t = useT();
	const locale = useLocale();
	const { privileged } = useSession();
	// A model an adapter hints as an image, a voice or a video model is priced per image, per million characters
	// or per second (SDD-016 section 4.5); the rest, per million tokens. The price shown is the one in that unit.
	const unit =
		model.capability === "image"
			? "image"
			: model.capability === "voice"
				? "mchar"
				: model.capability === "video"
					? "second"
					: undefined;
	const shown =
		model.price !== null && model.price.unit === unit ? model.price : null;
	const [unitInput, setUnitInput] = useState(
		shown?.unit_micros === undefined ? "" : microsToInput(shown.unit_micros),
	);
	const unitMicros = parseMicros(unitInput);
	const [open, setOpen] = useState(false);
	const [currency, setCurrency] = useState(model.price?.currency ?? "USD");
	const [input, setInput] = useState(
		model.price === null
			? ""
			: microsToInput(model.price.input_micros_per_mtok),
	);
	const [output, setOutput] = useState(
		model.price === null
			? ""
			: microsToInput(model.price.output_micros_per_mtok),
	);
	const inputMicros = parseMicros(input);
	const outputMicros = parseMicros(output);

	return (
		<li className="flex flex-col gap-2 py-3" data-model-id={model.id}>
			<div className="flex items-start justify-between gap-3">
				<div className="min-w-0">
					<p className="truncate font-mono text-sm">{model.id}</p>
					{model.name !== "" && model.name !== model.id && (
						<p className="truncate text-xs text-text-muted">
							<UntrustedText>{model.name}</UntrustedText>
						</p>
					)}
					{model.context_tokens > 0 && (
						<p className="text-xs text-text-muted">
							{t("ui.providers.limits", {
								context: model.context_tokens.toLocaleString(locale),
								output: model.output_tokens.toLocaleString(locale),
							})}
						</p>
					)}
					<p className="text-xs">
						{shown === null
							? t("ui.providers.price_none")
							: unit !== undefined && shown.unit_micros !== undefined
								? t(`ui.providers.price_unit.${unit}`, {
										amount: formatMoney(
											{ micros: shown.unit_micros, currency: shown.currency },
											locale,
										),
										source: t(`ui.providers.source.${model.price_source}`),
									})
								: t("ui.providers.price", {
										input: formatMoney(
											{
												micros: shown.input_micros_per_mtok,
												currency: shown.currency,
											},
											locale,
										),
										output: formatMoney(
											{
												micros: shown.output_micros_per_mtok,
												currency: shown.currency,
											},
											locale,
										),
										source: t(`ui.providers.source.${model.price_source}`),
									})}
					</p>
				</div>
				<Button
					type="button"
					variant="outline"
					disabled={!privileged}
					aria-describedby={
						privileged ? undefined : `price-person-only-${model.id}`
					}
					onClick={() => setOpen(!open)}
					aria-expanded={open}
				>
					{t("ui.providers.set_price")}
					<span className="sr-only"> {model.id}</span>
				</Button>
				<PersonOnlyNote id={`price-person-only-${model.id}`} />
			</div>
			{open && (
				<form
					className="flex flex-wrap items-end gap-3 rounded-lg border border-border bg-surface-sunken p-3"
					onSubmit={(event) => {
						event.preventDefault();
						if (unit !== undefined) {
							if (unitMicros === null) return;
							void onPrice(
								model,
								currency.trim().toUpperCase(),
								unitMicros,
								0,
								unit,
							);
							return;
						}
						if (inputMicros === null || outputMicros === null) return;
						void onPrice(
							model,
							currency.trim().toUpperCase(),
							inputMicros,
							outputMicros,
						);
					}}
				>
					<div className="flex flex-col gap-1">
						<FieldLabel
							htmlFor={`price-currency-${model.id}`}
							label={t("ui.providers.price_currency")}
							help={t("ui.help.g3.currency_help")}
						/>
						<Input
							id={`price-currency-${model.id}`}
							className="w-24"
							maxLength={3}
							placeholder={t("ui.help.g3.currency_ph")}
							value={currency}
							onChange={(event) => setCurrency(event.target.value)}
						/>
					</div>
					{unit === undefined ? (
						<>
							<div className="flex flex-col gap-1">
								<FieldLabel
									htmlFor={`price-in-${model.id}`}
									label={t("ui.providers.price_input")}
									help={t("ui.help.g4.prov_price_in_help")}
								/>
								<Input
									id={`price-in-${model.id}`}
									className="w-36"
									inputMode="decimal"
									placeholder={t("ui.help.g4.prov_price_in_ph")}
									value={input}
									onChange={(event) => setInput(event.target.value)}
								/>
							</div>
							<div className="flex flex-col gap-1">
								<FieldLabel
									htmlFor={`price-out-${model.id}`}
									label={t("ui.providers.price_output")}
									help={t("ui.help.g4.prov_price_out_help")}
								/>
								<Input
									id={`price-out-${model.id}`}
									className="w-36"
									inputMode="decimal"
									placeholder={t("ui.help.g4.prov_price_out_ph")}
									value={output}
									onChange={(event) => setOutput(event.target.value)}
								/>
							</div>
						</>
					) : (
						<div className="flex flex-col gap-1">
							<FieldLabel
								htmlFor={`price-unit-${model.id}`}
								label={t(`ui.providers.price_per.${unit}`)}
								help={t("ui.help.g4.prov_price_unit_help")}
							/>
							<Input
								id={`price-unit-${model.id}`}
								className="w-36"
								inputMode="decimal"
								placeholder={t("ui.help.g4.prov_price_unit_ph")}
								value={unitInput}
								onChange={(event) => setUnitInput(event.target.value)}
							/>
						</div>
					)}
					<Button
						type="submit"
						disabled={
							(unit === undefined
								? inputMicros === null || outputMicros === null
								: unitMicros === null) || currency.trim().length !== 3
						}
					>
						{t("ui.providers.price_save")}
					</Button>
				</form>
			)}
		</li>
	);
}

// The connections of one provider on one card: test the key, read the models, and the spend of the
// day, which is a number the service computed.
function ProviderConnection({
	connection,
	signIn,
	cost,
	onChanged,
}: {
	connection: Connection;
	signIn: ProviderSignIn | undefined;
	cost: CostSummary | null;
	onChanged(): void;
}): ReactNode {
	const t = useT();
	const locale = useLocale();
	const { privileged } = useSession();
	const [models, setModels] = useState<ProviderModelsResult | null>(null);
	const [status, setStatus] = useState<string | null>(null);
	const [failure, setFailure] = useState<Failure | null>(null);

	async function signInAgain(): Promise<void> {
		setFailure(null);
		try {
			await beginSignIn(connection.kind, connection.id);
		} catch (error) {
			setFailure(failureOf(error));
		}
	}

	async function readModels(refresh: boolean): Promise<void> {
		setFailure(null);
		try {
			setModels(await api().listProviderModels(connection.id, refresh));
		} catch (error) {
			setFailure(failureOf(error));
		}
	}

	async function check(): Promise<void> {
		setFailure(null);
		try {
			const result = await api().testConnection(connection.id);
			setStatus(testResultText(t, result));
			onChanged();
		} catch (error) {
			setFailure(failureOf(error));
		}
	}

	async function setPrice(
		model: ModelView,
		currency: string,
		input: number,
		output: number,
		unit?: "image" | "mchar" | "second",
	): Promise<void> {
		setFailure(null);
		try {
			await api().setProviderPrice({
				provider: models?.provider ?? connection.kind,
				model: model.id,
				currency,
				...(unit === undefined
					? { input_micros_per_mtok: input, output_micros_per_mtok: output }
					: { unit, unit_micros: input }),
			});
			await readModels(false);
		} catch (error) {
			setFailure(failureOf(error));
		}
	}

	const today = (cost?.days ?? []).filter(
		(line) => line.connection_id === connection.id && line.day === cost?.day,
	);

	return (
		<div
			className="flex flex-col gap-3 p-4"
			data-provider-connection={connection.id}
		>
			<div className="flex flex-wrap items-start justify-between gap-3">
				<div className="min-w-0">
					<p className="truncate font-medium">
						<UntrustedText>{connection.label}</UntrustedText>
					</p>
					<p className="text-xs text-text-muted">
						{today.length === 0
							? t("ui.providers.spend_none")
							: t("ui.providers.spend", {
									amount: today
										.map((line) => formatMoney(line, locale))
										.join(", "),
								})}
					</p>
					{signIn !== undefined && (
						<p
							className="text-xs"
							data-signin-state={signIn.state}
							role={signIn.state === "needs_sign_in" ? "alert" : undefined}
						>
							{signIn.state === "ready" ? (
								<>
									{t("ui.providers.signin_ready")}
									{signIn.account !== undefined && signIn.account !== "" && (
										<>
											{" "}
											<UntrustedText>{signIn.account}</UntrustedText>
										</>
									)}
								</>
							) : (
								<>
									<strong>{t("ui.providers.signin_needs")}</strong>{" "}
									{t("ui.providers.signin_needs_help")}
								</>
							)}
						</p>
					)}
					{signIn !== undefined && (
						<PersonOnlyNote id={`signin-person-only-${connection.id}`} />
					)}
				</div>
				<div className="flex shrink-0 gap-2">
					{signIn !== undefined && (
						<Button
							type="button"
							variant={signIn.state === "ready" ? "outline" : "default"}
							disabled={!privileged}
							aria-describedby={
								privileged ? undefined : `signin-person-only-${connection.id}`
							}
							onClick={() => void signInAgain()}
						>
							{t("ui.providers.signin_again")}
							<span className="sr-only">
								{" "}
								<UntrustedText>{connection.label}</UntrustedText>
							</span>
						</Button>
					)}
					<Button type="button" variant="outline" onClick={() => void check()}>
						{t("ui.providers.check")}
						<span className="sr-only">
							{" "}
							<UntrustedText>{connection.label}</UntrustedText>
						</span>
					</Button>
					<Button
						type="button"
						variant="outline"
						onClick={() => void readModels(models !== null)}
					>
						{models === null
							? t("ui.providers.models")
							: t("ui.providers.models_refresh")}
						<span className="sr-only">
							{" "}
							<UntrustedText>{connection.label}</UntrustedText>
						</span>
					</Button>
				</div>
			</div>
			{status !== null && (
				<p role="status" className="text-xs" data-provider-status="">
					{status}
				</p>
			)}
			<FailureNote failure={failure} />
			{models !== null && (
				<div>
					<p className="text-xs text-text-muted">
						{t("ui.providers.fetched", {
							date: formatDateTime(models.fetched_at, locale),
						})}
					</p>
					{models.models.length === 0 ? (
						<p className="mt-2 text-sm">{t("ui.providers.models_empty")}</p>
					) : (
						<ul className="mt-2 divide-y">
							{models.models.map((model) => (
								<ModelRow key={model.id} model={model} onPrice={setPrice} />
							))}
						</ul>
					)}
				</div>
			)}
		</div>
	);
}

// The form that connects a provider. The key goes to the server in the form and is never shown again.
export function ConnectForm({
	provider,
	onConnected,
}: {
	provider: ProviderView;
	onConnected(): void;
}): ReactNode {
	const t = useT();
	const [label, setLabel] = useState(provider.name);
	const [endpoint, setEndpoint] = useState(provider.default_endpoint);
	// The hosts the documentation of the provider names for the files it makes; the person may add the one a
	// result names when the documentation names none (SDD-016 section 2.5).
	const [hosts, setHosts] = useState((provider.media_hosts ?? []).join(", "));
	const [secret, setSecret] = useState("");
	const [busy, setBusy] = useState(false);
	const [failure, setFailure] = useState<Failure | null>(null);

	async function connect(event: FormEvent<HTMLFormElement>): Promise<void> {
		event.preventDefault();
		setBusy(true);
		setFailure(null);
		try {
			await api().createConnection({
				kind: provider.id,
				label: label.trim(),
				endpoint: endpoint.trim(),
				...(makesMedia(provider) ? { hosts: splitHosts(hosts) } : {}),
				accepts: ["text"],
				secret,
			});
			onConnected();
		} catch (error) {
			setFailure(failureOf(error));
		} finally {
			setBusy(false);
		}
	}

	return (
		<form
			onSubmit={(event) => void connect(event)}
			className="flex flex-col gap-3"
		>
			<div className="flex flex-col gap-1">
				<FieldLabel
					htmlFor={`provider-label-${provider.id}`}
					label={t("ui.providers.connect_name")}
					help={t("ui.help.g4.prov_label_help")}
				/>
				<Input
					id={`provider-label-${provider.id}`}
					required
					maxLength={LABEL_MAX}
					autoComplete="off"
					placeholder={t("ui.help.g4.prov_label_ph")}
					value={label}
					onChange={(event) => setLabel(event.target.value)}
				/>
			</div>
			<div className="flex flex-col gap-1">
				<FieldLabel
					htmlFor={`provider-endpoint-${provider.id}`}
					label={t("ui.providers.connect_address")}
					help={t("ui.help.g4.prov_endpoint_help")}
				/>
				<Input
					id={`provider-endpoint-${provider.id}`}
					required
					type="url"
					autoComplete="off"
					placeholder={t("ui.help.g4.prov_endpoint_ph")}
					value={endpoint}
					onChange={(event) => setEndpoint(event.target.value)}
				/>
			</div>
			{makesMedia(provider) && (
				<div className="flex flex-col gap-1">
					<FieldLabel
						htmlFor={`provider-hosts-${provider.id}`}
						label={t("ui.providers.connect_hosts")}
						help={t("ui.providers.connect_hosts_help")}
					/>
					<Input
						id={`provider-hosts-${provider.id}`}
						autoComplete="off"
						placeholder={t("ui.providers.connect_hosts_ph")}
						value={hosts}
						onChange={(event) => setHosts(event.target.value)}
					/>
				</div>
			)}
			<div className="flex flex-col gap-1">
				<FieldLabel
					htmlFor={`provider-key-${provider.id}`}
					label={t("ui.providers.connect_key")}
					help={t("ui.help.g4.prov_key_help")}
				/>
				<Input
					id={`provider-key-${provider.id}`}
					required
					type="password"
					autoComplete="off"
					placeholder={t("ui.help.g4.prov_key_ph")}
					value={secret}
					onChange={(event) => setSecret(event.target.value)}
				/>
				<p className="text-xs text-text-muted">
					{KEY_HINTS.includes(provider.id)
						? t(`ui.providers.key_hint.${provider.id}`)
						: t("ui.providers.connect_hint")}
				</p>
			</div>
			<FailureNote failure={failure} />
			<div>
				<Button
					type="submit"
					disabled={
						busy ||
						label.trim() === "" ||
						endpoint.trim() === "" ||
						secret === ""
					}
				>
					{t("ui.providers.connect_submit")}
					<span className="sr-only"> {provider.name}</span>
				</Button>
			</div>
		</form>
	);
}

// Where the person finds the key of a provider, in a new tab.
function DocsLink({ provider }: { provider: ProviderView }): ReactNode {
	const t = useT();
	return (
		<a
			href={provider.docs_url}
			target="_blank"
			rel="noreferrer noopener"
			className="text-xs underline underline-offset-4"
		>
			{t("ui.providers.docs")}
			<span className="sr-only"> {provider.name}</span>
		</a>
	);
}

// One card for one provider: where to find the key, the button that opens the form that connects it, and the
// connections that exist.
export function ProviderCard({
	provider,
	connections,
	signIns,
	cost,
	onChanged,
}: {
	provider: ProviderView;
	connections: Connection[];
	signIns: ProviderSignIn[];
	cost: CostSummary | null;
	onChanged(): void;
}): ReactNode {
	const t = useT();
	const { privileged } = useSession();
	const canSignIn = provider.credential_kinds.includes("oauth");
	const signInText = SIGN_IN_TEXTS.includes(provider.id)
		? provider.id
		: "generic";
	const [signInFailure, setSignInFailure] = useState<Failure | null>(null);

	async function startSignIn(): Promise<void> {
		setSignInFailure(null);
		try {
			await beginSignIn(provider.id);
		} catch (error) {
			setSignInFailure(failureOf(error));
		}
	}
	const [connecting, setConnecting] = useState(false);
	const mine = connections.filter((c) => provider.connections.includes(c.id));

	return (
		<li
			className="flex flex-col rounded-lg border border-border bg-surface text-text"
			data-provider={provider.id}
		>
			<div className="flex flex-wrap items-center justify-between gap-2 p-4">
				<div className="flex flex-wrap items-center gap-3">
					<Monogram name={provider.name} />
					<h3 className="text-lg font-semibold">{provider.name}</h3>
					<ul
						className="flex flex-wrap gap-1"
						aria-label={t("ui.providers.capabilities")}
					>
						{provider.capabilities
							.filter((c) => (CAPABILITIES as readonly string[]).includes(c))
							.map((c) => (
								<li
									key={c}
									data-capability={c}
									className="rounded-full border border-border px-2 py-0.5 text-xs text-text-muted"
								>
									{t(`ui.providers.capability.${c}`)}
								</li>
							))}
					</ul>
					<StatusBadge status={mine.length > 0 ? "success" : "neutral"}>
						{mine.length > 0
							? t("ui.providers.status_connected")
							: t("ui.providers.status_none")}
					</StatusBadge>
				</div>
				<DocsLink provider={provider} />
			</div>
			{mine.length === 0 ? (
				<p className="px-4 text-sm text-text-muted">{t("ui.providers.none")}</p>
			) : (
				<div className="divide-y divide-border border-t border-border">
					{mine.map((connection) => (
						<ProviderConnection
							key={connection.id}
							connection={connection}
							signIn={signIns.find((s) => s.connection_id === connection.id)}
							cost={cost}
							onChanged={onChanged}
						/>
					))}
				</div>
			)}
			{canSignIn && (
				<div className="flex flex-col gap-2 border-t border-border p-4">
					<p className="text-sm font-medium">
						{t("ui.providers.signin_title")}
					</p>
					<p className="text-xs text-text-muted">
						{t(`ui.providers.signin_hint.${signInText}`)}
					</p>
					<FailureNote failure={signInFailure} />
					<div>
						<Button
							type="button"
							data-provider-signin={provider.id}
							disabled={!privileged}
							aria-describedby={
								privileged ? undefined : `signin-person-only-${provider.id}`
							}
							onClick={() => void startSignIn()}
						>
							{t(`ui.providers.signin.${signInText}`, {
								provider: provider.name,
							})}
						</Button>
					</div>
					<PersonOnlyNote id={`signin-person-only-${provider.id}`} />
				</div>
			)}
			<div className="p-4">
				<Button
					type="button"
					variant={mine.length === 0 ? "default" : "outline"}
					aria-haspopup="dialog"
					data-provider-connect={provider.id}
					onClick={() => setConnecting(true)}
				>
					{t("ui.providers.connect_action")}
					<span className="sr-only"> {provider.name}</span>
				</Button>
			</div>
			{/* The form lives only while its dialog is open, so a key that was typed and not saved is not kept. */}
			<Dialog open={connecting} onOpenChange={setConnecting}>
				<DialogContent className="max-h-[calc(100vh-48px)] overflow-auto sm:max-w-lg">
					<DialogHeader>
						<DialogTitle className="pr-8 leading-snug">
							{t("ui.providers.connect_title", { provider: provider.name })}
						</DialogTitle>
						<DialogDescription>
							{t("ui.providers.connect_intro")}
						</DialogDescription>
						<DocsLink provider={provider} />
					</DialogHeader>
					<ConnectForm
						provider={provider}
						onConnected={() => {
							setConnecting(false);
							onChanged();
						}}
					/>
				</DialogContent>
			</Dialog>
		</li>
	);
}

// The card "Use in chat" (SDD-017 section 14, ADR-0054): the connections the service says a chat may run over, by the
// label the person gave them, and the ones it refuses, each with the reason the service gives. The page decides
// nothing: a ChatGPT sign-in or a server on a network is never in the first list. The button of a connection opens
// the setup of the chat panel with that connection in the form. It starts no session, approves no budget, saves
// nothing and calls no provider: the person reads the models, saves the agent and sets a budget there. Only a person
// may save an agent (SDD-017 section 3), so for any other session the buttons say so and do nothing.
export function ChatCard({
	providers,
	onOpenChat,
}: {
	providers: ProviderView[];
	onOpenChat?(connectionId: string): void;
}): ReactNode {
	const t = useT();
	const { privileged, mode } = useSession();
	const offered = chatChoices({ providers, prices: [] });
	const refused = providers.flatMap((p) =>
		(p.chat_refused ?? []).map((c) => ({
			key: c.id,
			text: `${c.label} · ${p.name}`,
			reason: c.reason,
		})),
	);
	if (
		offered.length === 0 &&
		refused.length === 0 &&
		onOpenChat === undefined
	) {
		return null;
	}
	return (
		<section
			aria-labelledby="connections-chat-title"
			className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4 text-text"
			data-testid="connections-chat"
		>
			<div className="flex flex-col gap-1">
				<h3 id="connections-chat-title" className="text-lg font-semibold">
					{t("ui.providers.chat.title")}
				</h3>
				<p className="text-sm text-text-muted">
					{t("ui.providers.chat.intro")}
				</p>
			</div>
			{offered.length === 0 ? (
				// On a server on a network no connection helps, so nothing to connect is suggested there.
				<p className="text-sm" data-testid="connections-chat-none">
					{t(
						mode === "network"
							? "ui.providers.chat.none_network"
							: "ui.providers.chat.none",
					)}
				</p>
			) : (
				<>
					<ul
						className="flex flex-col gap-2 text-sm"
						aria-label={t("ui.providers.chat.offered")}
						data-testid="connections-chat-offered"
					>
						{offered.map((c) => (
							<li
								key={c.connectionId}
								data-connection={c.connectionId}
								className="flex flex-wrap items-center justify-between gap-2"
							>
								<span
									id={`chat-connection-${c.connectionId}`}
									className="min-w-0 break-words"
								>
									<UntrustedText>{c.text}</UntrustedText>
								</span>
								{onOpenChat !== undefined && (
									<Button
										id={`chat-open-${c.connectionId}`}
										type="button"
										// The one primary action of the page is to add a connection
										variant="outline"
										disabled={!privileged}
										aria-labelledby={`chat-open-${c.connectionId} chat-connection-${c.connectionId}`}
										aria-describedby={
											privileged ? undefined : "chat-open-person-only"
										}
										onClick={() => onOpenChat(c.connectionId)}
										data-testid="connections-open-chat"
									>
										{t("ui.providers.chat.open")}
									</Button>
								)}
							</li>
						))}
					</ul>
					{onOpenChat !== undefined && (
						<PersonOnlyNote id="chat-open-person-only" />
					)}
				</>
			)}
			{refused.length > 0 && (
				<div
					className="flex flex-col gap-1"
					data-testid="connections-chat-refused"
				>
					<p className="text-sm font-medium">
						{t("ui.providers.chat.refused")}
					</p>
					<ul className="flex flex-col gap-1 text-sm text-text-muted">
						{refused.map((c) => (
							<li key={c.key} data-connection={c.key}>
								<UntrustedText>{c.text}</UntrustedText>
								{": "}
								{t(`ui.agent_failure.${c.reason}`)}
							</li>
						))}
					</ul>
				</div>
			)}
		</section>
	);
}

// The AI providers section of the Connections page (RF-360, SDD-016): one card per provider.
export default function ProviderCards({
	providers,
	connections,
	signIns = [],
	cost,
	onChanged,
	onOpenChat,
}: {
	providers: ProviderView[];
	connections: Connection[];
	signIns?: ProviderSignIn[];
	cost: CostSummary | null;
	onChanged(): void;
	onOpenChat?(connectionId: string): void;
}): ReactNode {
	const t = useT();
	const [filter, setFilter] = useState<"all" | (typeof CAPABILITIES)[number]>(
		"all",
	);
	const shown =
		filter === "all"
			? providers
			: providers.filter((p) => p.capabilities.includes(filter));

	return (
		<section
			aria-label={t("ui.providers.title")}
			className="grid grid-cols-1 gap-4"
		>
			<SectionTitle
				title={t("ui.providers.title")}
				description={t("ui.providers.intro")}
			/>
			<ChatCard providers={providers} onOpenChat={onOpenChat} />
			<fieldset className="flex flex-wrap gap-2">
				<legend className="sr-only">{t("ui.providers.filter")}</legend>
				{(["all", ...CAPABILITIES] as const).map((value) => (
					<Button
						key={value}
						type="button"
						size="sm"
						variant={filter === value ? "default" : "outline"}
						aria-pressed={filter === value}
						data-provider-filter={value}
						onClick={() => setFilter(value)}
					>
						{t(`ui.providers.filter_${value}`)}
					</Button>
				))}
			</fieldset>
			<ul className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
				{shown.map((provider) => (
					<ProviderCard
						key={provider.id}
						provider={provider}
						connections={connections}
						signIns={signIns}
						cost={cost}
						onChanged={onChanged}
					/>
				))}
			</ul>
		</section>
	);
}
