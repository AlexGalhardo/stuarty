import { describe, expect, test, vi } from "vitest";

import { drawForTest } from "@/workflow/drawForTest";
import Index from "./Index";

vi.mock("@inertiajs/react", () => ({
	Head: ({ title }: { title: string }) => <title>{title}</title>,
	Link: ({
		children,
		href,
		className,
	}: {
		children: unknown;
		href: string;
		className?: string;
	}) => (
		<a href={href} className={className}>
			{children as string}
		</a>
	),
}));

describe("EditSound/Index", () => {
	test("the launcher has the drop zone, the microphone and a new empty sound, in both languages", () => {
		const en = drawForTest(<Index />, "en");
		expect(en).toContain('data-testid="edit-sound-dropzone"');
		expect(en).toContain('data-testid="edit-sound-file-input"');
		expect(en).toContain('data-testid="edit-sound-record"');
		expect(en).toContain('data-testid="sound-new-form"');
		expect(en).toContain("Drop a sound file here");

		const pt = drawForTest(<Index />, "pt-BR");
		expect(pt).toContain("Solte um arquivo de som aqui");
	});
});
