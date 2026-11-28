package command

import (
	"fmt"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/plan"
	"github.com/AlexGalhardo/stuarty/core/timeline"
)

// splitSound is a clip at frame 60 with a J cut of 20 frames and an L cut of 30, at the given speed.
func splitSound(num, den int) *timeline.Document {
	return base().clip(itemA, vidTr, 60, 90, 60, func(it *timeline.Item) {
		it.AudioLead, it.AudioTail, it.Speed = 20, 30, timeline.Rational{Num: num, Den: den}
	}).d
}

func edited(t *testing.T, doc *timeline.Document, name, args string) *timeline.Document {
	t.Helper()

	ids := &seqIDs{}

	res, err := Default().Apply(doc, op2(name, args), Env{NewIDs: ids.next})
	if err != nil {
		t.Fatal(err)
	}

	if vs := timeline.Validate(res.Doc); len(vs) != 0 {
		t.Fatal(vs)
	}

	return res.Doc
}

func TestACutKeepsTheSplitSoundAtTheOuterEnds(t *testing.T) {
	doc := edited(t, splitSound(1, 1), "item.split", fmt.Sprintf(`{"item_id": %q, "at": "100f", "new_id": %q}`, itemA, itemB))
	left, right := doc.Items[itemA], doc.Items[itemB]

	if left.AudioLead != 20 || left.AudioTail != 0 || right.AudioLead != 0 || right.AudioTail != 30 {
		t.Errorf("left %d/%d and right %d/%d", left.AudioLead, left.AudioTail, right.AudioLead, right.AudioTail)
	}

	// At every frame the sound is heard once.
	for f := 40; f < 180; f++ {
		if n := len(plan.Audio(doc, f, f+1)); n != 1 {
			t.Fatalf("%d sounds at frame %d", n, f)
		}
	}

	// A first piece that starts later than the clip did has no J cut: it would play the silence that was cut.
	it := splitSound(1, 1).Items[itemA]
	pieces := silencePieces(&it, []piece{{70, 100}, {110, 130}, {140, 150}}, []string{itemB, itemC}, true)

	for i, want := range [][2]int{{0, 0}, {0, 0}, {0, 30}} {
		if got := [2]int{pieces[i].AudioLead, pieces[i].AudioTail}; got != want {
			t.Errorf("piece %d has lead and tail %v, want %v", i, got, want)
		}
	}
}

func TestSetFPSRescalesTheSplitSound(t *testing.T) {
	it := edited(t, splitSound(1, 1), "settings.set_fps", `{"fps": "60"}`).Items[itemA]
	if it.AudioLead != 40 || it.AudioTail != 60 {
		t.Errorf("lead %d and tail %d, want 40 and 60", it.AudioLead, it.AudioTail)
	}
}

// The extracted audio starts, ends and reads the source where the sound of the clip did.
func TestExtractAudioKeepsTheSplitSound(t *testing.T) {
	for _, speed := range [][2]int{{1, 1}, {3, 2}} {
		before := splitSound(speed[0], speed[1])
		clip := before.Items[itemA]
		clip.Keyframes = timeline.Keyframes{"volume": {{T: 0, Value: 1.0, Easing: "linear"}, {T: 50, Value: 0.5, Easing: "linear"}}}
		before.Items[itemA] = clip

		doc := edited(
			t, before, "item.extract_audio",
			fmt.Sprintf(`{"item_id": %q, "track_id": %q, "id": %q}`, itemA, audTr, itemB),
		)
		if it := doc.Items[itemA]; it.AudioLead != 0 || it.AudioTail != 0 {
			t.Errorf("the clip kept lead %d and tail %d", it.AudioLead, it.AudioTail)
		}

		was, is := plan.Audio(before, 0, 400), plan.Audio(doc, 0, 400)
		if len(was) != 1 || len(is) != 1 {
			t.Fatalf("%d and %d sounds", len(was), len(is))
		}

		if was[0].StartSample != is[0].StartSample || was[0].Samples != is[0].Samples ||
			was[0].SourceStart != is[0].SourceStart || fmt.Sprint(was[0].Gain) != fmt.Sprint(is[0].Gain) {
			t.Errorf("speed %v: the sound was %+v and is %+v", speed, was[0], is[0])
		}
	}
}
