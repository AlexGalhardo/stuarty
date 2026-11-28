import { renderToString } from "react-dom/server";
import { describe, expect, test } from "vitest";

import { I18nProvider } from "@/lib/i18n";
import en_catalog from "../../lang/en.json";
import pt_catalog from "../../lang/pt-BR.json";
import { itemsOfFiles } from "./importItems";
import { LibraryCopyBody } from "./LibraryCopyModal";

const en = {
	"ui.assets.copy.title": "Import to the library",
	"ui.assets.copy.prompt":
		"Do you want to keep a copy of this import in your Stuarty asset library?",
	"ui.assets.copy.files": "Files to import",
	"ui.assets.copy.keep": "Keep copy in library",
	"ui.assets.copy.only_here": "Use only here",
	"ui.assets.copy.cancel": "Cancel",
};
function markup(
	messages: Record<string, string>,
	locale: string,
	where: "library" | "here",
): string {
	const items = itemsOfFiles([
		new File(["x".repeat(2048)], "reaction.mov", { type: "video/quicktime" }),
	]);
	return renderToString(
		<I18nProvider messages={messages} locale={locale} locales={[locale]}>
			<LibraryCopyBody
				items={items}
				where={where}
				onChoose={() => undefined}
				onCancel={() => undefined}
			/>
		</I18nProvider>,
	);
}

describe("the library copy modal", () => {
	test("lists the file with its type and size", () => {
		const html = markup(en, "en", "library");
		expect(html).toContain("reaction.mov");
		expect(html).toContain("video/quicktime");
		expect(html).toContain("2,048 B");
	});

	test("the catalogues carry the exact question in both languages", () => {
		expect(en_catalog.ui.assets.copy.prompt).toBe(
			"Do you want to keep a copy of this import in your Stuarty asset library?",
		);
		expect(pt_catalog.ui.assets.copy.prompt).toBe(
			"Você quer guardar uma cópia desse import na sua biblioteca de assets do Stuarty?",
		);
	});

	test("the library only keeps or cancels; an editor can also use the file only there", () => {
		const library = markup(en, "en", "library");
		expect(library).toContain("library-copy-keep");
		expect(library).not.toContain("library-copy-only-here");
		const here = markup(en, "en", "here");
		expect(here).toContain("library-copy-keep");
		expect(here).toContain("library-copy-only-here");
	});
});
