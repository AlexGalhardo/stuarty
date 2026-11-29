import { renderToString } from "react-dom/server";
import { describe, expect, test } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import { messages } from "../../shell/testSupport";
import BudgetField, { budgetOf } from "./BudgetField";

function draw(value: string): string {
	const html = renderToString(
		<I18nProvider messages={messages} locale="en" locales={["en", "pt-BR"]}>
			<BudgetField id="budget" value={value} onChange={() => {}} />
		</I18nProvider>,
	);
	return /<input[^>]*>/.exec(html)?.[0] ?? "";
}

// Epic 107: the number a person reads is the number that is asked for, and what is not one starts no chat.
describe("the budget of a provider chat", () => {
	test("reads an amount with a point or a comma, exactly", () => {
		expect(budgetOf("1")).toBe(1_000_000);
		expect(budgetOf("1.5")).toBe(1_500_000);
		expect(budgetOf("1,5")).toBe(1_500_000);
		expect(budgetOf(" 0.000001 ")).toBe(1);
	});

	test("is nothing for zero, a negative number, text or no text", () => {
		for (const text of ["", " ", "0", "0,00", "-1", "abc", "1abc", "1.2.3"]) {
			expect(budgetOf(text), text).toBeNull();
		}
	});

	test("marks the field that is not an amount", () => {
		expect(draw("1,5")).toContain('aria-invalid="false"');
		expect(draw("0")).toContain('aria-invalid="true"');
		expect(draw("abc")).toContain('aria-invalid="true"');
	});
});
