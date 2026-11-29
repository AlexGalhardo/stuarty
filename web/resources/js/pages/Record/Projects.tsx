import { type ReactNode, useCallback, useEffect, useState } from "react";

import type { Option } from "@/components/OptionSelect";
import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import type { ApiClient } from "../../editor/api/client";

const PAGE_OF_PROJECTS = 100;

// The projects a person can choose. It only fills the choices: what the project of a take is comes with the take
// (SDD-025 section 21.7), because a list can be loading, failed or without a project that exists.
export interface ProjectChoices {
	state: "loading" | "ready" | "failed";
	options: readonly Option[];
	reload(): void;
}

// Every project of the person, page by page.
export function useProjects(client: ApiClient): ProjectChoices {
	const [list, setList] = useState<Pick<ProjectChoices, "state" | "options">>({
		state: "loading",
		options: [],
	});
	const [asked, setAsked] = useState(0);
	useEffect(() => {
		let active = asked >= 0;
		const read = async (): Promise<void> => {
			const all: Option[] = [];
			let cursor: string | undefined;
			do {
				const page = await client.listProjects({
					limit: PAGE_OF_PROJECTS,
					...(cursor === undefined ? {} : { cursor }),
				});
				all.push(
					...page.projects.map((p) => ({
						value: p.id,
						label: p.name,
					})),
				);
				cursor = page.next_cursor ?? undefined;
			} while (active && cursor !== undefined);
			if (active) setList({ state: "ready", options: all });
		};
		void read().catch(() => {
			if (active) setList({ state: "failed", options: [] });
		});
		return () => {
			active = false;
		};
	}, [client, asked]);
	const reload = useCallback((): void => {
		setList({ state: "loading", options: [] });
		setAsked((n) => n + 1);
	}, []);
	return { ...list, reload };
}

// Why there is no project to choose yet. It draws nothing once the list is there.
export function ProjectsNote({
	projects,
}: {
	projects: ProjectChoices;
}): ReactNode {
	const t = useT();
	if (projects.state === "ready") return null;
	return (
		<div
			role="status"
			className="flex flex-wrap items-center gap-2 text-sm text-text-muted"
			data-record-projects={projects.state}
		>
			{t(`ui.record.projects_${projects.state}`)}
			{projects.state === "failed" && (
				<Button
					type="button"
					size="sm"
					variant="outline"
					onClick={projects.reload}
				>
					{t("ui.record.try_again")}
				</Button>
			)}
		</div>
	);
}
