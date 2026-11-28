import { describe, expect, test } from "vitest";

import { FX_KINDS } from "@/generated/audio-fx";
import en from "../../../lang/en.json";
import pt from "../../../lang/pt-BR.json";
import { paramKey } from "./FxRack";

type Catalogue = { ui: { sound: { fx: Record<string, unknown> } } };

function texts(
	catalogue: Catalogue,
	group: "param" | "param_help",
): Record<string, string> {
	return catalogue.ui.sound.fx[group] as Record<string, string>;
}

describe("FxRack parameters", () => {
	test("a band of the equaliser shares one text with its number", () => {
		expect(paramKey("b3_gain_db")).toEqual({ key: "band_gain_db", band: 3 });
		expect(paramKey("threshold_db")).toEqual({ key: "threshold_db", band: 0 });
	});

	test("every parameter of every effect has a label and a help text in both languages", () => {
		const missing: string[] = [];
		for (const kind of FX_KINDS) {
			for (const spec of kind.params) {
				if (/^b\d_type$/.test(spec.name)) continue;
				const { key } = paramKey(spec.name);
				for (const [lang, catalogue] of [
					["en", en],
					["pt-BR", pt],
				] as const) {
					for (const group of ["param", "param_help"] as const) {
						const text = texts(catalogue as Catalogue, group)[key];
						if (typeof text !== "string" || text === "")
							missing.push(`${lang} ${group}.${key} (${kind.kind})`);
					}
				}
			}
		}
		expect(missing).toEqual([]);
	});
});
