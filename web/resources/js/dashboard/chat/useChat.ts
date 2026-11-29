import { useCallback, useEffect, useRef, useState } from "react";

import { type Failure, failureOf } from "@/components/Failure";
import type { ProjectSummary } from "@/types";
import { createClient } from "../../editor/api/client";
import { ApiError } from "../../editor/api/errors";
import { HttpTransport } from "../../editor/api/http";
import type {
	AgentProfileListResult,
	ChatActivity,
	ChatEvent,
	ChatSession,
	ProviderListResult,
	ProviderModelsResult,
} from "../../editor/api/types";
import {
	activityStamp,
	applyChatEvent,
	applySnapshot,
	chooseProject,
	stateOf,
} from "./chatState";

export interface ChatPanelState {
	profiles: AgentProfileListResult | null;
	projects: ProjectSummary[];
	projectId: string | null;
	session: ChatSession | null;
	events: ChatEvent[];
	// the skill and the tool of the session as the service reports them (read again when an event may have changed
	// them); null until the first answer, and when the read fails
	activity: ChatActivity | null;
	// the stream of the session is open: what the agent says arrives by itself
	live: boolean;
	failure: Failure | null;
	busy: boolean;
	selectProject(id: string): void;
	// asks for the list of agent profiles, which is slow to build: read when the panel opens, not on every page
	needProfiles(): void;
	start(profile: string, budgetMicros?: number): Promise<void>;
	// editsWithoutAsking is the switch of a provider session (SDD-017 section 14.4)
	send(text: string, editsWithoutAsking?: boolean): Promise<void>;
	cancel(end: boolean): Promise<void>;
	answer(
		requestId: string,
		answer: "allow" | "reject" | "cancel",
	): Promise<void>;
	exportMarkdown(): Promise<void>;
	removeSession(): Promise<void>;
	saveProfile(name: string, command: string, args: string[]): Promise<boolean>;
	// a provider profile (SDD-017 section 14.1) and what the form of one needs
	saveProviderProfile(
		name: string,
		connectionId: string,
		model: string,
	): Promise<boolean>;
	listProviders(): Promise<ProviderListResult>;
	listModels(connectionId: string): Promise<ProviderModelsResult>;
	removeProfile(name: string): Promise<void>;
}

const STORED_PROJECT = "stuarty.chat.project";
const ACTIVITY_DELAY_MS = 120;

function parseFrame(data: string): ChatEvent | null {
	try {
		const raw: unknown = JSON.parse(data);
		if (
			typeof raw === "object" &&
			raw !== null &&
			typeof (raw as { seq?: unknown }).seq === "number" &&
			typeof (raw as { kind?: unknown }).kind === "string"
		) {
			return raw as ChatEvent;
		}
	} catch {
		// a frame that is not JSON is dropped
	}
	return null;
}

// The state of the chat panel: the profiles, the project, the session and its events. It shows
// what the service says and sends the person's commands; nothing here decides what the agent may
// do (SDD-017). The events of a live session come over the stream, which opens with everything
// said so far, so a reconnect cannot leave a hole or repeat a line.
export function useChat(
	active: boolean,
	initialProject: string | null,
): ChatPanelState {
	const [profiles, setProfiles] = useState<AgentProfileListResult | null>(null);
	const [projects, setProjects] = useState<ProjectSummary[]>([]);
	const projectsRef = useRef(projects);
	projectsRef.current = projects;
	const [projectId, setProjectId] = useState<string | null>(initialProject);
	// The layout outlives a page: a visit to the page of another project makes the chat talk about that one,
	// or the scene bar would show (and answer) the session of the project left behind.
	useEffect(() => {
		if (initialProject !== null) setProjectId(initialProject);
	}, [initialProject]);
	const [session, setSession] = useState<ChatSession | null>(null);
	const [events, setEvents] = useState<ChatEvent[]>([]);
	const [live, setLive] = useState(false);
	const [activity, setActivity] = useState<ChatActivity | null>(null);
	const [failure, setFailure] = useState<Failure | null>(null);
	const [busy, setBusy] = useState(false);
	const [wantProfiles, setWantProfiles] = useState(false);
	const needProfiles = useCallback(() => setWantProfiles(true), []);
	const transport = useRef<HttpTransport | null>(null);
	if (transport.current === null) {
		transport.current = new HttpTransport("/api/v1");
	}
	const stream = useRef<{ close(): void } | null>(null);
	// counts what the person did to the session (start, delete): an answer to a list that was asked
	// before is older than that and must not undo it
	const actions = useRef(0);

	const api = useCallback(() => {
		if (transport.current === null) throw new Error("no transport");
		return createClient(transport.current);
	}, []);

	const activeRef = useRef(active);
	activeRef.current = active;
	const projectIdRef = useRef(projectId);
	projectIdRef.current = projectId;
	const openGenRef = useRef(0);

	const closeStream = useCallback(() => {
		openGenRef.current++;
		stream.current?.close();
		stream.current = null;
		setLive(false);
	}, []);

	const guard = useCallback(
		async <T>(work: () => Promise<T>): Promise<T | undefined> => {
			setFailure(null);
			setBusy(true);
			try {
				return await work();
			} catch (error) {
				setFailure(failureOf(error));
				return undefined;
			} finally {
				setBusy(false);
			}
		},
		[],
	);

	// The layout outlives a page, so a project that was trashed or deleted (by the person or by the agent) while
	// the panel held its id is still here when a read of it answers "not found" (VV-427). The list of projects is
	// read again and a project that exists is picked, instead of an error under a select that names another one.
	const projectGone = useCallback(
		async (gone: string): Promise<void> => {
			try {
				const res = await api().listProjects();
				setProjects(res.projects);
				setProjectId((was) =>
					was !== gone
						? was
						: chooseProject(
								res.projects.filter((p) => p.id !== gone),
								null,
								window.localStorage.getItem(STORED_PROJECT),
							),
				);
			} catch (error) {
				setFailure(failureOf(error));
			}
		},
		[api],
	);

	const refreshSession = useCallback(
		async (id: string): Promise<void> => {
			try {
				const res = await api().listChatSessions(id);
				if (!activeRef.current || projectIdRef.current !== id) return;
				setSession(res?.sessions?.[0] ?? null);
			} catch (error) {
				if (!activeRef.current || projectIdRef.current !== id) return;
				if (error instanceof ApiError && error.status === 404) {
					setSession(null);
					await projectGone(id);
				} else setFailure(failureOf(error));
			}
		},
		[api, projectGone],
	);

	const open = useCallback(
		(s: ChatSession) => {
			closeStream();
			const gen = ++openGenRef.current;
			setEvents([]);
			const http = transport.current;
			if (http === null || !activeRef.current) return;
			if (!s.live) {
				// an ended session is read, not followed
				api()
					.getChatTranscript(s.id)
					.then((res) => {
						if (gen !== openGenRef.current || !activeRef.current) return;
						setEvents((was) => applySnapshot(was, res.events ?? []));
					})
					.catch((error: unknown) => {
						if (gen !== openGenRef.current || !activeRef.current) return;
						setFailure(failureOf(error));
					});
				return;
			}
			stream.current = http.openStream(`/chat/sessions/${s.id}/events`, {
				onOpen: () => setLive(true),
				onMessage: (name, data) => {
					if (gen !== openGenRef.current || !activeRef.current) return;
					if (name !== "chat.event") return;
					const frame = parseFrame(data);
					if (frame === null) return;
					setEvents((was) => applyChatEvent(was, frame));
					if (frame.kind === "state" && frame.state?.state === "ended") {
						closeStream();
						void refreshSession(s.project_id);
					} else if (
						// a turn ended: what is left of the budget changed
						frame.kind === "state" &&
						frame.state?.state === "idle" &&
						s.budget_request_id !== undefined
					) {
						void refreshSession(s.project_id);
					}
				},
				onError: () => setLive(false),
			});
		},
		[api, closeStream, refreshSession],
	);

	// profiles and projects, read when the panel opens
	useEffect(() => {
		if (!active) return;
		let alive = true;
		api()
			.listProjects()
			.then((res) => {
				if (!alive) return;
				setProjects(res.projects);
				setProjectId((was) =>
					chooseProject(
						res.projects,
						was,
						window.localStorage.getItem(STORED_PROJECT),
					),
				);
			})
			.catch((error: unknown) => alive && setFailure(failureOf(error)));
		return () => {
			alive = false;
		};
	}, [active, api]);

	useEffect(() => {
		if (!active || !wantProfiles) return;
		let alive = true;
		api()
			.listAgentProfiles()
			.then((res) => alive && setProfiles(res))
			.catch((error: unknown) => alive && setFailure(failureOf(error)));
		return () => {
			alive = false;
		};
	}, [active, wantProfiles, api]);

	// the session of the project: the newest one, followed when it is live
	useEffect(() => {
		if (!active || projectId === null) return;
		let alive = true;
		const seen = actions.current;
		api()
			.listChatSessions(projectId)
			.then((res) => {
				if (!alive || actions.current !== seen) return;
				// a project made after the list was read (the agent can make one) is not in it yet
				if (!projectsRef.current.some((p) => p.id === projectId)) {
					void api()
						.listProjects()
						.then((all) => alive && setProjects(all.projects))
						.catch(() => undefined);
				}
				const latest = res?.sessions?.[0] ?? null;
				setSession(latest);
				if (latest === null) {
					closeStream();
					setEvents([]);
				} else {
					open(latest);
				}
			})
			.catch((error: unknown) => {
				if (!alive) return;
				if (error instanceof ApiError && error.status === 404) {
					void projectGone(projectId);
					return;
				}
				setFailure(failureOf(error));
			});
		return () => {
			alive = false;
		};
	}, [active, projectId, api, open, closeStream, projectGone]);

	// The activity is the service's read model: it is asked again when an event may have changed it (a skill was
	// read, a tool call began or moved on), with no polling, and a short wait gathers a burst of events into one read.
	const stamp = activityStamp(events);
	const sessionId = session?.id ?? null;
	// biome-ignore lint/correctness/useExhaustiveDependencies: the stamp is what says that the events changed the activity
	useEffect(() => {
		if (!active || sessionId === null) {
			setActivity(null);
			return;
		}
		let alive = true;
		const timer = window.setTimeout(() => {
			api()
				.getChatActivity(sessionId)
				.then((res) => alive && setActivity(res))
				// not reported is the truth when the service did not answer
				.catch(() => alive && setActivity(null));
		}, ACTIVITY_DELAY_MS);
		return () => {
			alive = false;
			window.clearTimeout(timer);
		};
	}, [active, sessionId, stamp, api]);

	useEffect(() => closeStream, [closeStream]);
	// Made inactive (the shell, in a tab that is not on the screen), the stream is let go; made active again,
	// the effect above reads the session again and its stream opens with everything said so far.
	useEffect(() => {
		if (!active) closeStream();
	}, [active, closeStream]);

	const selectProject = useCallback((id: string) => {
		window.localStorage.setItem(STORED_PROJECT, id);
		setProjectId(id);
	}, []);

	const start = useCallback(
		async (profile: string, budgetMicros?: number): Promise<void> => {
			if (projectId === null) return;
			const targetProject = projectId;
			actions.current++;
			const s = await guard(() =>
				api().startChatSession(targetProject, profile, budgetMicros),
			);
			if (
				s !== undefined &&
				activeRef.current &&
				projectIdRef.current === targetProject
			) {
				setSession(s);
				open(s);
			}
		},
		[api, guard, open, projectId],
	);

	const send = useCallback(
		async (text: string, editsWithoutAsking?: boolean): Promise<void> => {
			if (session === null) return;
			const s = await guard(() =>
				api().sendChatMessage(session.id, text, editsWithoutAsking),
			);
			if (s !== undefined) setSession(s);
		},
		[api, guard, session],
	);

	const cancel = useCallback(
		async (end: boolean): Promise<void> => {
			if (session === null) return;
			const s = await guard(() => api().cancelChat(session.id, end));
			if (s !== undefined) setSession(s);
		},
		[api, guard, session],
	);

	const answer = useCallback(
		async (
			requestId: string,
			choice: "allow" | "reject" | "cancel",
		): Promise<void> => {
			if (session === null) return;
			await guard(() =>
				api().answerChatPermission(session.id, requestId, choice),
			);
		},
		[api, guard, session],
	);

	const exportMarkdown = useCallback(async (): Promise<void> => {
		if (session === null) return;
		const res = await guard(() =>
			api().getChatTranscript(session.id, { format: "markdown" }),
		);
		if (res?.markdown === undefined) return;
		const url = URL.createObjectURL(
			new Blob([res.markdown], { type: "text/markdown" }),
		);
		const link = document.createElement("a");
		link.href = url;
		link.download = `chat-${session.id}.md`;
		link.click();
		URL.revokeObjectURL(url);
	}, [api, guard, session]);

	const removeSession = useCallback(async (): Promise<void> => {
		if (session === null) return;
		actions.current++;
		const removed = await guard(() => api().deleteChatSession(session.id));
		if (removed !== undefined) {
			closeStream();
			setSession(null);
			setEvents([]);
		}
	}, [api, closeStream, guard, session]);

	const reloadProfiles = useCallback(async (): Promise<void> => {
		setProfiles(await api().listAgentProfiles());
	}, [api]);

	const saveProfile = useCallback(
		async (name: string, command: string, args: string[]): Promise<boolean> => {
			const saved = await guard(async () => {
				const p = await api().setAgentProfile(name, command, args);
				await reloadProfiles();
				return p;
			});
			return saved !== undefined;
		},
		[api, guard, reloadProfiles],
	);

	const saveProviderProfile = useCallback(
		async (
			name: string,
			connectionId: string,
			model: string,
		): Promise<boolean> => {
			const saved = await guard(async () => {
				const p = await api().setProviderProfile(name, connectionId, model);
				await reloadProfiles();
				return p;
			});
			return saved !== undefined;
		},
		[api, guard, reloadProfiles],
	);

	const listProviders = useCallback(() => api().listProviders(), [api]);
	const listModels = useCallback(
		(connectionId: string) => api().listProviderModels(connectionId),
		[api],
	);

	const removeProfile = useCallback(
		async (name: string): Promise<void> => {
			await guard(async () => {
				await api().removeAgentProfile(name);
				await reloadProfiles();
			});
		},
		[api, guard, reloadProfiles],
	);

	// the state of the session as the events say it, ahead of the next refresh of the row
	const shown =
		session === null
			? null
			: { ...session, state: stateOf(events) ?? session.state };

	return {
		profiles,
		projects,
		projectId,
		session: shown,
		events,
		// an answer about another session is not this one's
		activity: activity?.session_id === sessionId ? activity : null,
		live,
		failure,
		busy,
		selectProject,
		needProfiles,
		start,
		send,
		cancel,
		answer,
		exportMarkdown,
		removeSession,
		saveProfile,
		saveProviderProfile,
		listProviders,
		listModels,
		removeProfile,
	};
}
