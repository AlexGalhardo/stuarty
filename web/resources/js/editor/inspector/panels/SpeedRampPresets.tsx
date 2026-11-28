import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { useT } from "@/lib/i18n";
import {
	SPEED_RAMP_PRESETS,
	speedRampOperations,
} from "../../commands/builders";
import { useCanEdit } from "../../commands/useActions";
import { useFieldCommit } from "../useFieldCommit";

// The speed ramp presets of CapCut and Premiere: one button each, one `clip.set_speed_ramp`. The core turns the
// preset into the curve, so the chart below the buttons shows exactly what was applied.
export default function SpeedRampPresets({
	itemId,
	ripple,
}: {
	itemId: string;
	ripple: boolean;
}): ReactNode {
	const t = useT();
	const canEdit = useCanEdit();
	const send = useFieldCommit();
	return (
		<fieldset
			aria-label={t("ui.editor.clip.speed_ramp_presets")}
			data-speed-ramp-presets
			className="m-0 flex flex-wrap gap-1 border-0 p-0"
		>
			{SPEED_RAMP_PRESETS.map((preset) => (
				<Button
					key={preset}
					type="button"
					size="sm"
					variant="outline"
					disabled={!canEdit}
					data-speed-ramp-preset={preset}
					onClick={() => void send(speedRampOperations(itemId, preset, ripple))}
				>
					{t(`ui.editor.clip.speed_ramp.${preset}`)}
				</Button>
			))}
		</fieldset>
	);
}
