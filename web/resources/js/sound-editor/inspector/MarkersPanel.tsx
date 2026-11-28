import { Flag, Trash2 } from "lucide-react";
import { type ReactNode, useState } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import UntrustedText from "@/components/UntrustedText";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useT } from "@/lib/i18n";
import { useSound, useSoundStore } from "../state/context";
import { formatTime } from "../timeline/geometry";

// The markers and the chapters (SDD-026 section 2): a marker is a named point; a chapter is one that is also
// written to the exported file. Adding one puts it at the playhead.
export default function MarkersPanel(): ReactNode {
	const t = useT();
	const store = useSoundStore();
	const doc = useSound((s) => s.doc);
	const playhead = useSound((s) => s.playhead);
	const [name, setName] = useState("");
	const [chapter, setChapter] = useState(true);
	if (doc === null) return null;

	const send = (op: string, args: Record<string, unknown>): void => {
		void store.getState().send([{ op, args }]);
	};
	const add = (): void => {
		if (name.trim() === "") return;
		send("marker.add", { at: playhead, name: name.trim(), chapter });
		setName("");
	};

	return (
		<section
			aria-label={t("ui.sound.markers.title")}
			data-testid="sound-markers"
			className="flex flex-col gap-2 border-t border-border p-3"
		>
			<h3 className="text-sm font-semibold">{t("ui.sound.markers.title")}</h3>
			<div className="flex flex-col gap-1">
				<FieldLabel
					htmlFor="sound-marker-name"
					label={t("ui.sound.markers.name")}
					help={t("ui.sound.markers.name_help")}
				/>
				<div className="flex gap-1">
					<Input
						id="sound-marker-name"
						placeholder={t("ui.sound.markers.name_ph")}
						value={name}
						onChange={(event) => setName(event.target.value)}
						onKeyDown={(event) => event.key === "Enter" && add()}
					/>
					<Button
						type="button"
						size="sm"
						disabled={name.trim() === ""}
						data-testid="sound-marker-add"
						onClick={add}
					>
						<Flag aria-hidden="true" className="size-4" />
						{t("ui.sound.markers.add")}
					</Button>
				</div>
				<div className="flex items-center gap-2 text-xs">
					<Switch
						aria-label={t("ui.sound.markers.chapter")}
						checked={chapter}
						onCheckedChange={setChapter}
					/>
					{t("ui.sound.markers.chapter")}
				</div>
			</div>
			<ul className="m-0 flex list-none flex-col gap-1 p-0">
				{doc.document.markers.map((marker) => (
					<li
						key={marker.id}
						data-testid="sound-marker-row"
						className="flex items-center gap-2 text-sm"
					>
						<span className="font-mono text-xs tabular-nums">
							{formatTime(marker.at, doc.sample_rate)}
						</span>
						<span className="min-w-0 flex-1 truncate">
							<UntrustedText>{marker.name}</UntrustedText>
						</span>
						<Switch
							checked={marker.chapter}
							aria-label={t("ui.sound.markers.chapter")}
							onCheckedChange={(next) =>
								send("marker.set", { marker_id: marker.id, chapter: next })
							}
						/>
						<Button
							type="button"
							variant="ghost"
							size="icon-xs"
							aria-label={t("ui.sound.markers.remove")}
							onClick={() => send("marker.remove", { marker_id: marker.id })}
						>
							<Trash2 aria-hidden="true" />
						</Button>
					</li>
				))}
			</ul>
		</section>
	);
}
