import { Head } from "@inertiajs/react";
import type { ReactNode } from "react";

import { useT } from "@/lib/i18n";
import FullLayout from "../../image-editor/FullLayout";
import SoundEditor from "../../sound-editor/SoundEditor";

// The editor of one audio document (SDD-012 section 26). The controller sends only the id; the editor reads the
// document through the API. It takes the whole window, with no dashboard frame, as the other editors do.
export default function Show({ audioId }: { audioId: string }): ReactNode {
	const t = useT();

	return (
		<>
			<Head title={t("ui.sound.editor.title")} />
			<SoundEditor audioId={audioId} />
		</>
	);
}

Show.layout = (page: ReactNode): ReactNode => <FullLayout>{page}</FullLayout>;
