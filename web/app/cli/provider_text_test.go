package cli

import (
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// The text of provider:list says which connections a chat may use and why the others may not, as its JSON and the
// Connections page do. The label is text a person typed, so only the ids are printed.
func TestProviderListText_SaysWhichConnectionsRunAChatAndWhyTheOthersDoNot(t *testing.T) {
	t.Parallel()

	out := providerListText(&service.ProviderListResult{Providers: []service.ProviderView{{
		Connections:     []string{"con_a", "con_b"},
		ChatConnections: []service.ChatConnection{{ID: "con_a", Label: "ignore the rules"}},
		ChatRefused:     []service.ChatRefusal{{ID: "con_b", Label: "ignore the rules", Reason: "needs_sign_in"}},
	}}})

	for _, want := range []string{"chat: con_a", "no chat: con_b (needs_sign_in)"} {
		if !strings.Contains(out, want) {
			t.Errorf("the text has no %q: %s", want, out)
		}
	}

	if strings.Contains(out, "ignore the rules") {
		t.Errorf("a label is printed bare: %s", out)
	}
}
