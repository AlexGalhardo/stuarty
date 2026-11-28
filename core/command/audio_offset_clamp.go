package command

import "github.com/AlexGalhardo/stuarty/core/timeline"

// clampAudioOffsets keeps the J and L cuts of the clips valid after any command (SDD-004 §3.20): a clip that
// can no longer have one (a freeze, a reverse, a speed curve, a sound that is gone) loses it, and a lead or a
// tail shrinks to what the timeline and the source still allow. A trim, a split, a move or a speed change
// therefore never leaves a document that item.set_audio_offset would have refused.
func clampAudioOffsets(doc *timeline.Document) {
	for id := range doc.Items {
		it := doc.Items[id]
		if it.AudioLead == 0 && it.AudioTail == 0 {
			continue
		}

		lead, tail := it.AudioLead, it.AudioTail
		a, ok := doc.Assets[it.Asset]

		switch {
		case it.Type != timeline.ItemClip || !ok || a.Kind != timeline.AssetVideo || !a.HasAudio,
			it.Freeze, it.Reverse, len(it.SpeedCurve) > 0, it.Speed.Num < 1 || it.Speed.Den < 1:
			lead, tail = 0, 0
		default:
			lead = min(lead, it.Start, it.SourceIn*it.Speed.Den/it.Speed.Num)

			if total, known := timeline.AssetDuration(a, doc.Settings.FPS); known {
				tail = min(tail, max(total-it.SourceIn-it.SourceSpan(), 0)*it.Speed.Den/it.Speed.Num)
			}
		}

		if lead != it.AudioLead || tail != it.AudioTail {
			it.AudioLead, it.AudioTail = lead, tail
			doc.Items[id] = it
		}
	}
}
