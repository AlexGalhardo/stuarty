import type { Translate } from "@/lib/i18n";
import type { Recording } from "../api/types";

export interface NamedProject {
	// text from outside, shown as text, never as markup
	label: string;
	// false while the page cannot say where the take goes: the person cannot consent to it yet
	known: boolean;
	standalone: boolean;
}

// The project of a recording, from what the service says about it and nothing else (SDD-025 section 21.7).
export function namedProject(
	t: Translate,
	{ project, project_id: id }: Recording,
): NamedProject {
	if (project?.standalone === true) {
		return {
			label: t("ui.record.standalone"),
			known: true,
			standalone: true,
		};
	}
	const name = project?.name ?? "";
	return name === ""
		? {
				label: t("ui.record.unknown_project", { id }),
				known: false,
				standalone: false,
			}
		: { label: name, known: true, standalone: false };
}
