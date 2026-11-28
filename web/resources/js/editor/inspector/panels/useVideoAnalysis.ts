import { useCallback, useState } from "react";

import { ApiError } from "../../api/errors";
import type { VideoAnalysisArgs } from "../../api/types";
import { useRuntime } from "../../state/EditorContext";
import type { FieldError } from "../fields/commitField";

export type AnalysisPhase = "idle" | "running" | "done" | "failed";

export interface AnalysisState {
	phase: AnalysisPhase;
	progress: number;
	// The name the job gave the stored analysis; a track of a box is attached by it.
	track: string;
	// Why it failed, as the service said it, for the localized message.
	error: FieldError | null;
}

const IDLE: AnalysisState = {
	phase: "idle",
	progress: 0,
	track: "",
	error: null,
};

const POLL_MS = 1000;

const wait = (ms: number): Promise<void> =>
	new Promise((resolve) => setTimeout(resolve, ms));

const errorOf = (error: unknown): FieldError =>
	error instanceof ApiError
		? {
				code: error.code,
				message: error.message,
				hint: error.hint,
				details: error.details,
			}
		: {
				code: "E_INTERNAL",
				message: error instanceof Error ? error.message : String(error),
			};

// Runs a video_analysis job (SDD-004 section 3.19) and waits for it: the start answers when the job ends or after 20
// s, and a job still running is read again every second. `run` says whether it succeeded; the commands that use the
// analysis are sent by the caller, and the service finds the stored analysis itself.
export function useVideoAnalysis(): {
	state: AnalysisState;
	run: (args: VideoAnalysisArgs) => Promise<AnalysisState>;
} {
	const runtime = useRuntime();
	const [state, setState] = useState<AnalysisState>(IDLE);

	const run = useCallback(
		async (args: VideoAnalysisArgs): Promise<AnalysisState> => {
			const finish = (next: AnalysisState): AnalysisState => {
				setState(next);
				return next;
			};
			setState({ ...IDLE, phase: "running" });
			try {
				let job = await runtime.client.startVideoAnalysis(
					runtime.projectId,
					args,
				);
				while (job.state === "queued" || job.state === "running") {
					setState({ ...IDLE, phase: "running", progress: job.progress });
					await wait(POLL_MS);
					job = await runtime.client.getJob(job.job_id);
				}
				if (job.state !== "succeeded") {
					return finish({
						...IDLE,
						phase: "failed",
						error: job.error ?? { code: "E_CANCELLED", message: job.state },
					});
				}
				return finish({
					...IDLE,
					phase: "done",
					progress: 1,
					track: job.result?.video_analysis?.track ?? "",
				});
			} catch (error) {
				return finish({ ...IDLE, phase: "failed", error: errorOf(error) });
			}
		},
		[runtime],
	);

	return { state, run };
}
