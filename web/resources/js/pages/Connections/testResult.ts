import type { ConnectionTestResult } from "../../editor/api/types";

// What the test of a connection says. A test that made no request has no status: the service says that the
// credential was not checked, and the page never says that the destination answered.
export function testResultText(
	t: (key: string, params?: Record<string, string>) => string,
	result: Pick<ConnectionTestResult, "ok" | "status">,
): string {
	if (result.ok && result.status === 0) {
		return t("ui.connections.test_not_checked");
	}
	return t(
		result.ok ? "ui.connections.test_ok" : "ui.connections.test_failed",
		{
			status: String(result.status),
		},
	);
}
