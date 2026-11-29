import { describe, expect, test } from "vitest";

import { failureOfJob, revealsFailure } from "./Failure";

test("the error of a job keeps the details that name a refused host", () => {
	const details = { reason: "media_host", host: "cdn.example.com" };
	expect(
		failureOfJob({
			code: "E_CONNECTION_DESTINATION",
			message: "m",
			hint: "h",
			retryable: false,
			details,
		}),
	).toEqual({
		code: "E_CONNECTION_DESTINATION",
		message: "m",
		hint: "h",
		details,
	});
});

describe("revealsFailure", () => {
	test("brings a note into view inside a dialog", () => {
		const note = {
			closest: (selector: string) =>
				selector === '[role="dialog"]' ? {} : null,
		};
		expect(revealsFailure(note)).toBe(true);
	});

	test("leaves the page where it is for a note on a page (VV-431)", () => {
		expect(revealsFailure({ closest: () => null })).toBe(false);
		expect(revealsFailure(null)).toBe(false);
	});
});
