package renderhost

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/plan"
)

// The spot-heal stamps of an image layer are in the plan, so the digests that key the caches of prepared layers
// see them, and are never in the render input: the module has no such member and refuses an unknown one (SDD-013
// section 2.2, 3.11.5).
func TestRenderInputLeavesTheStampsOut(t *testing.T) {
	t.Parallel()

	layer := plan.Layer{
		ItemID: "lyr_aaaaaaaaaa", Kind: plan.Media, AssetID: "sha256:aa", AssetKind: "image", Opacity: 1, Scale: 1,
		W: 10, H: 10, Heal: []plan.HealSpec{{X: 5, Y: 5, FromX: 20, FromY: 20, Radius: 4}},
	}

	inPlan, err := json.Marshal(layer)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(inPlan), `"heal"`) {
		t.Fatalf("the stamps are not in the plan JSON: %s", inPlan)
	}

	raw, err := json.Marshal(RenderInput{
		Output: Output{Width: 16, Height: 16, Scale: 1},
		Plan:   plan.FramePlan{Width: 16, Height: 16, Background: "#000000", Layers: []plan.Layer{layer}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(raw), "heal") {
		t.Fatalf("the stamps reached the render input: %s", raw)
	}
}
