import { History } from "lucide-react";
import { type ReactNode, useState } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useT } from "@/lib/i18n";
import { useSound, useSoundStore } from "./state/context";

// The named versions of the sound (SDD-026 section 8): save the revision on screen under a name and go back to
// one. A revert is a new step, so undo takes it back.
function VersionsContent(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const checkpoints = useSound((s) => s.checkpoints);
	const busy = useSound((s) => s.busy);
	const [name, setName] = useState("");
	const save = (): void => {
		if (name.trim() === "") return;
		void store.getState().createCheckpoint(name.trim());
		setName("");
	};
	return (
		<>
			<DialogTitle>{t("ui.sound.versions.title")}</DialogTitle>
			<DialogDescription>{t("ui.sound.versions.hint")}</DialogDescription>
			<div className="flex flex-col gap-1">
				<FieldLabel
					htmlFor="sound-version-name"
					label={t("ui.sound.versions.name")}
					help={t("ui.sound.versions.name_help")}
				/>
				<div className="flex gap-2">
					<Input
						id="sound-version-name"
						placeholder={t("ui.sound.versions.name_ph")}
						value={name}
						onChange={(event) => setName(event.target.value)}
						onKeyDown={(event) => event.key === "Enter" && save()}
					/>
					<Button
						type="button"
						size="sm"
						disabled={name.trim() === ""}
						data-testid="sound-version-save"
						onClick={save}
					>
						{t("ui.sound.versions.save")}
					</Button>
				</div>
			</div>
			<ul className="m-0 flex max-h-64 list-none flex-col gap-1 overflow-y-auto p-0">
				{checkpoints.map((cp) => (
					<li
						key={cp.name}
						data-testid="sound-version"
						className="flex items-center gap-2 rounded-md border border-border bg-surface p-2 text-sm"
					>
						<span className="min-w-0 flex-1 truncate">
							<UntrustedText>{cp.name}</UntrustedText>
							<span className="ml-2 text-xs text-muted-foreground">
								{t("ui.sound.versions.revision", { revision: cp.revision })}
							</span>
						</span>
						<Button
							type="button"
							size="xs"
							variant="outline"
							disabled={busy}
							onClick={() => void store.getState().revertTo(cp.name)}
						>
							{t("ui.sound.versions.revert")}
						</Button>
						<Button
							type="button"
							size="xs"
							variant="ghost"
							onClick={() => void store.getState().removeCheckpoint(cp.name)}
						>
							{t("ui.sound.versions.remove")}
						</Button>
					</li>
				))}
			</ul>
			{checkpoints.length === 0 && (
				<p className="text-sm text-muted-foreground">
					{t("ui.sound.versions.empty")}
				</p>
			)}
		</>
	);
}

export default function VersionsTool(): ReactNode {
	const t = useT();
	const doc = useSound((s) => s.doc);
	const [open, setOpen] = useState(false);
	return (
		<>
			<Button
				type="button"
				variant="outline"
				size="sm"
				className="h-8 px-3 font-semibold"
				disabled={doc === null}
				data-testid="sound-versions-open"
				onClick={() => setOpen(true)}
			>
				<History aria-hidden="true" className="size-4" />
				{t("ui.sound.versions.open")}
			</Button>
			{open && (
				<Dialog open onOpenChange={(next) => !next && setOpen(false)}>
					<DialogContent data-testid="sound-versions-dialog">
						<VersionsContent />
					</DialogContent>
				</Dialog>
			)}
		</>
	);
}
