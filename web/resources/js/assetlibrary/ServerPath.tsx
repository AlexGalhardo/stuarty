import { type FormEvent, type ReactNode, useId, useState } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/lib/i18n";
import { type ImportItem, itemsOfPaths } from "./importItems";

// A path on the machine of the server, for a server with no browser in front of it (a VPS, a script): collapsed
// under "Use server path", never the first way to import (epic 106, author decision D-160). Several lines are
// several files. The page does not read the path; the service checks it with the rules of media:import.
export function ServerPath({
	disabled = false,
	onItems,
}: {
	disabled?: boolean;
	onItems(items: ImportItem[]): void;
}): ReactNode {
	const t = useT();
	const id = useId();
	const [text, setText] = useState("");

	function submit(event: FormEvent<HTMLFormElement>): void {
		event.preventDefault();
		const paths = text
			.split(/\r?\n/)
			.map((line) => line.trim().replace(/^"(.*)"$/, "$1"))
			.filter((line) => line !== "");
		if (paths.length === 0) return;
		setText("");
		onItems(itemsOfPaths(paths));
	}

	return (
		<details data-testid="server-path">
			<summary className="cursor-pointer text-sm text-text-muted">
				{t("ui.assets.import.server_path")}
			</summary>
			<form className="mt-2 flex flex-col gap-2" onSubmit={submit}>
				<FieldLabel
					htmlFor={`${id}-path`}
					label={t("ui.assets.import.path_label")}
					help={t("ui.help.g3.import_path_help")}
				/>
				<Textarea
					id={`${id}-path`}
					rows={2}
					placeholder={t("ui.help.g3.import_path_ph")}
					autoComplete="off"
					value={text}
					onChange={(event) => setText(event.target.value)}
				/>
				<div>
					<Button
						type="submit"
						variant="outline"
						disabled={disabled || text.trim() === ""}
					>
						{t("ui.assets.import.path_submit")}
					</Button>
				</div>
			</form>
		</details>
	);
}
