import type { SpeedEasing } from "../api/types";

// The easing of a segment of a speed ramp at `x`, 0 to 1 (SDD-004 section 3.11):
// the shape the curve editor draws, and how the preview follows the ramp the
// plan carries.
export function speedEase(easing: SpeedEasing | undefined, x: number): number {
	switch (easing) {
		case "ease_in":
			return x ** 3;
		case "ease_out":
			return 1 - (1 - x) ** 3;
		case "ease_in_out":
			return x <= 0.5 ? 4 * x ** 3 : 1 - 4 * (1 - x) ** 3;
		default:
			return x;
	}
}
