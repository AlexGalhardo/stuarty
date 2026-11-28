// What a person is about to import, as the library copy modal lists it: a file the browser holds, or a path the
// desktop shell handed over (SDD-011 section 14.13, SDD-012). The page never reads the bytes of a file; it hands
// the File to the upload route, and a path to the import route.

export type ImportItem =
	| { kind: "file"; file: File }
	| { kind: "path"; path: string };

export function itemsOfFiles(files: readonly File[]): ImportItem[] {
	return files.map((file) => ({ kind: "file", file }));
}

export function itemsOfPaths(paths: readonly string[]): ImportItem[] {
	return paths.map((path) => ({ kind: "path", path }));
}

// The label of an item: the base name only, never a directory (a path is personal data).
export function itemName(item: ImportItem): string {
	if (item.kind === "file") return item.file.name;
	const cut = Math.max(item.path.lastIndexOf("/"), item.path.lastIndexOf("\\"));
	return cut >= 0 ? item.path.slice(cut + 1) : item.path;
}

// What the browser says the file is; a path has no type until the service probes it.
export function itemType(item: ImportItem): string {
	return item.kind === "file" ? item.file.type : "";
}

export function itemSize(item: ImportItem): number | null {
	return item.kind === "file" ? item.file.size : null;
}
