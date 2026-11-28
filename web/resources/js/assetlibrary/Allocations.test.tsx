import { renderToString } from "react-dom/server";
import { describe, expect, test, vi } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import type { AssetResult } from "../editor/api/types";
import { Allocations } from "./AssetLibrary";

vi.mock("@inertiajs/react", () => ({
	Head: () => null,
	router: {},
	Link: ({ href, children }: { href: string; children: unknown }) => (
		<a href={href}>{children as string}</a>
	),
}));

const messages = {
	"ui.assets.detail.library_only":
		"Library only: no project or image uses this file yet.",
	"ui.assets.detail.remove_library": "Remove from library",
	"ui.assets.detail.unlink": "Take out of {project}",
	"ui.assets.detail.target.timeline": "Timeline",
	"ui.assets.detail.target.image": "Image",
	"ui.assets.detail.target.project_pending": "Waiting in the project",
};

const asset = (extra: Partial<AssetResult>): AssetResult => ({
	hash: `sha256:${"a".repeat(64)}`,
	name: "cover.png",
	kind: "image",
	bytes: 10,
	size_text: "10 B",
	state: "ready",
	projects: 0,
	text: "",
	...extra,
});

function markup(a: AssetResult): string {
	return renderToString(
		<I18nProvider messages={messages} locale="en" locales={["en"]}>
			<Allocations asset={a} onUnlink={() => undefined} />
		</I18nProvider>,
	);
}

describe("where a file is used", () => {
	test("says library only, and offers to remove it from the library, when nothing uses it", () => {
		const html = markup(
			asset({ library_only: true, allocations: [], uses: [] }),
		);
		expect(html).toContain("asset-library-only");
		expect(html).toContain(
			"Library only: no project or image uses this file yet.",
		);
		expect(html).toContain("asset-remove-library");
	});

	test("names each project with its timeline, and the image that uses the file", () => {
		const html = markup(
			asset({
				library_only: false,
				projects: 1,
				uses: [
					{
						project_id: "prj_a",
						name: "Launch Video",
						timelines: ["prj_t1"],
						asset_id: "ast_1",
						allocations: [
							{
								project_id: "prj_a",
								project_name: "Launch Video",
								target_kind: "timeline",
								target_id: "prj_t1",
								target_title: "Main Cut",
							},
						],
					},
				],
				allocations: [
					{
						project_id: "prj_a",
						project_name: "Launch Video",
						target_kind: "timeline",
						target_id: "prj_t1",
						target_title: "Main Cut",
					},
					{
						project_id: "",
						project_name: "",
						target_kind: "image",
						target_id: "img_1",
						target_title: "YouTube Cover",
					},
				],
			}),
		);
		expect(html).toContain("/projects/prj_a");
		expect(html).toContain("Launch Video");
		expect(html).toContain("Timeline");
		expect(html).toContain("Main Cut");
		expect(html).toContain("Take out of Launch Video");
		expect(html).toContain("/images/img_1");
		expect(html).toContain("YouTube Cover");
		expect(html).not.toContain("asset-library-only");
	});
});
