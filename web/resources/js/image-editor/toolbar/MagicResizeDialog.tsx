import { type ReactNode, useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/lib/i18n";
import { useImage } from "../state/context";
import {
	clampSide,
	presetFor,
	RESIZE_PRESETS,
	resizeArgs,
} from "./resizePresets";

// Magic Resize (epic 114, SDD-021 section 3.3): the social formats as presets, or a size of the person. The
// reflow of the layers is the command canvas.smart_resize of the server; one Undo brings the old canvas back.
const SELECT_CLASS =
	"h-8 rounded-lg border border-input bg-background px-2 text-sm";

export function MagicResizeDialog({
	open,
	onOpenChange,
}: {
	open: boolean;
	onOpenChange(open: boolean): void;
}): ReactNode {
	const t = useT();
	const doc = useImage((s) => s.doc);
	const busy = useImage((s) => s.busy);
	const send = useImage((s) => s.send);
	const [preset, setPreset] = useState("custom");
	const [width, setWidth] = useState("");
	const [height, setHeight] = useState("");
	const [margin, setMargin] = useState("");

	useEffect(() => {
		if (!open || doc === null) return;
		setWidth(String(doc.width));
		setHeight(String(doc.height));
		setPreset(presetFor(doc.width, doc.height));
		setMargin("");
	}, [open, doc?.width, doc?.height, doc]);

	if (doc === null) return null;
	const w = clampSide(width);
	const h = clampSide(height);
	const typedMargin = margin.trim() === "" ? null : Math.max(Number(margin), 0);
	const args = resizeArgs(
		w,
		h,
		typedMargin !== null && Number.isFinite(typedMargin)
			? Math.round(typedMargin)
			: null,
		{ width: doc.width, height: doc.height },
	);
	const same = w === doc.width && h === doc.height;

	return (
		<Dialog open={open} onOpenChange={onOpenChange}>
			<DialogContent
				className="sm:max-w-[480px]"
				data-testid="image-magic-resize-dialog"
			>
				<DialogHeader>
					<DialogTitle>{t("ui.image.parity.resize.title")}</DialogTitle>
					<DialogDescription>
						{t("ui.image.parity.resize.intro")}
					</DialogDescription>
				</DialogHeader>
				<form
					className="flex flex-col gap-3"
					onSubmit={(event) => {
						event.preventDefault();
						if (args === null) return;
						void send([{ op: "canvas.smart_resize", args }]).then((result) => {
							if (result !== null) onOpenChange(false);
						});
					}}
				>
					<div className="flex flex-col gap-1">
						<Label htmlFor="magic-resize-format">
							{t("ui.image.parity.resize.format")}
						</Label>
						<select
							id="magic-resize-format"
							data-testid="image-magic-resize-format"
							value={preset}
							onChange={(event) => {
								const next = event.target.value;
								setPreset(next);
								const found = RESIZE_PRESETS.find((p) => p.id === next);
								if (found !== undefined) {
									setWidth(String(found.width));
									setHeight(String(found.height));
								}
							}}
							className={SELECT_CLASS}
						>
							{RESIZE_PRESETS.map((p) => (
								<option key={p.id} value={p.id}>
									{t(p.label)}
								</option>
							))}
							<option value="custom">
								{t("ui.image.parity.resize.custom")}
							</option>
						</select>
					</div>
					<div className="grid grid-cols-3 gap-2">
						<div className="flex flex-col gap-1">
							<Label htmlFor="magic-resize-width">
								{t("ui.image.parity.resize.width")}
							</Label>
							<Input
								id="magic-resize-width"
								data-testid="image-magic-resize-width"
								inputMode="numeric"
								placeholder={t("ui.help.g5.img_num_ph")}
								title={t("ui.help.g5.img_num_help")}
								value={width}
								onChange={(event) => {
									setWidth(event.target.value);
									setPreset("custom");
								}}
							/>
						</div>
						<div className="flex flex-col gap-1">
							<Label htmlFor="magic-resize-height">
								{t("ui.image.parity.resize.height")}
							</Label>
							<Input
								id="magic-resize-height"
								data-testid="image-magic-resize-height"
								inputMode="numeric"
								placeholder={t("ui.help.g5.img_num_ph")}
								title={t("ui.help.g5.img_num_help")}
								value={height}
								onChange={(event) => {
									setHeight(event.target.value);
									setPreset("custom");
								}}
							/>
						</div>
						<div className="flex flex-col gap-1">
							<Label htmlFor="magic-resize-margin">
								{t("ui.image.parity.resize.margin")}
							</Label>
							<Input
								id="magic-resize-margin"
								data-testid="image-magic-resize-margin"
								inputMode="numeric"
								placeholder={t("ui.help.g5.img_num_ph")}
								title={t("ui.help.g5.img_num_help")}
								value={margin}
								onChange={(event) => setMargin(event.target.value)}
							/>
						</div>
					</div>
					{same && (
						<p className="text-xs text-muted-foreground" role="note">
							{t("ui.image.parity.resize.same")}
						</p>
					)}
					<div className="flex justify-end">
						<Button
							type="submit"
							disabled={args === null || busy}
							data-testid="image-magic-resize-apply"
						>
							{t("ui.image.parity.resize.apply")}
						</Button>
					</div>
				</form>
			</DialogContent>
		</Dialog>
	);
}
