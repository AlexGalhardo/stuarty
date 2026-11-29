import type { ReactNode } from "react";

import { FieldLabel } from "@/components/FieldHelp";
import { Input } from "@/components/ui/input";
import { useT } from "@/lib/i18n";
import { parseMicros } from "../approval/money";

// The budget a person typed, or null when it is not an amount above zero. It starts nothing then: sent as 0, the
// service would take it as its default budget (SDD-015 section 12).
export function budgetOf(text: string): number | null {
	const micros = parseMicros(text);
	return micros !== null && micros > 0 ? micros : null;
}

// The budget of the chat that is about to start on a provider.
export default function BudgetField({
	id,
	value,
	onChange,
}: {
	id: string;
	value: string;
	onChange(value: string): void;
}): ReactNode {
	const t = useT();
	return (
		<div className="flex flex-col gap-1" data-testid="chat-budget">
			<FieldLabel
				htmlFor={id}
				label={t("ui.chat.budget_label")}
				help={t("ui.chat.budget_field_help")}
			/>
			<Input
				id={id}
				placeholder={t("ui.chat.budget_ph")}
				inputMode="decimal"
				value={value}
				aria-invalid={budgetOf(value) === null}
				onChange={(event) => onChange(event.target.value)}
			/>
			<p className="text-xs text-text-muted">{t("ui.chat.budget_help")}</p>
		</div>
	);
}
