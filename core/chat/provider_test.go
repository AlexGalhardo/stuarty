package chat

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestModeOfCredential(t *testing.T) {
	t.Parallel()

	for kind, want := range map[string]Mode{"api_key": ModeAPIKey, "oauth": ModeOAuth} {
		got, ok := ModeOfCredential(kind)
		if !ok || got != want || !got.Provider() || !got.Valid() {
			t.Errorf("ModeOfCredential(%q) = %q, %v", kind, got, ok)
		}
	}

	for _, kind := range []string{"", "local_acp", "token", "API_KEY"} {
		if m, ok := ModeOfCredential(kind); ok {
			t.Errorf("ModeOfCredential(%q) = %q, want none", kind, m)
		}
	}

	if ModeLocalACP.Provider() || Mode("x").Valid() {
		t.Error("local_acp is not a provider mode and x is not a mode")
	}
}

func TestStepsForOnlyLowers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ want, got int }{{0, 25}, {-3, 25}, {1, 1}, {10, 10}, {25, 25}, {26, 25}, {1 << 30, 25}} {
		if got := StepsFor(tc.want); got != tc.got {
			t.Errorf("StepsFor(%d) = %d, want %d", tc.want, got, tc.got)
		}
	}
}

func TestClipToolResult(t *testing.T) {
	t.Parallel()

	short, cut := ClipToolResult("hello")
	if short != "hello" || cut {
		t.Fatalf("a short result must pass: %q %v", short, cut)
	}

	// A multi-byte character that straddles the limit must not be split.
	long := strings.Repeat("a", MaxToolResultBytes-1) + "é" + strings.Repeat("b", 100)

	out, cut := ClipToolResult(long)
	if !cut || !utf8.ValidString(out) {
		t.Fatalf("a long result is cut at a character: cut=%v valid=%v", cut, utf8.ValidString(out))
	}

	if len(out) > MaxToolResultBytes+200 || !strings.Contains(out, "[cut:") {
		t.Errorf("the cut is marked and bounded: %d bytes", len(out))
	}
}

func TestDropResultsDropsTheOldestUntilItFits(t *testing.T) {
	t.Parallel()

	mark := len(DroppedResult)

	for _, tc := range []struct {
		total int
		old   []int
		limit int
		n     int
		fits  bool
	}{
		{100, []int{50}, 100, 0, true},
		{2000, []int{1000 + mark, 500 + mark}, 1000, 1, true},
		{2000, []int{1000 + mark, 500 + mark}, 600, 2, true},
		{2000, []int{1000 + mark}, 600, 1, false},
		{2000, []int{1, 1000 + mark}, 1000, 2, true},
		{2000, nil, 1000, 0, false},
	} {
		if n, fits := DropResults(tc.total, tc.old, tc.limit); n != tc.n || fits != tc.fits {
			t.Errorf("DropResults(%d, %v, %d) = %d, %v", tc.total, tc.old, tc.limit, n, fits)
		}
	}
}

func TestClassifyCall(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		tool, action string
		want         CallClass
	}{
		{"project_get", "", CallRead},
		{"project_get", "anything", CallRead},
		{"library", "get", CallRead},
		{"library", "write", CallChange},
		{"library", "", CallChange},
		{"library", "GET", CallChange},
		{"history", "undo", CallChange},
		{"history", "list", CallRead},
		{"edit", "", CallChange},
		{"job_start", "text.generate", CallChange},
		{"publication", "schedule", CallChange},
		{"a_tool_that_does_not_exist", "list", CallChange},
		{"", "", CallChange},
	} {
		if got := ClassifyCall(tc.tool, tc.action); got != tc.want {
			t.Errorf("ClassifyCall(%q, %q) = %v, want %v", tc.tool, tc.action, got, tc.want)
		}
	}
}

func TestReasonsAreKnownAndHaveKeys(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}

	for _, r := range Reasons() {
		if seen[r] || !ReasonKnown(r) || !strings.HasPrefix(ReasonMessageKey(r), "ui.agent_failure.") {
			t.Errorf("reason %q is duplicated, unknown or has no key", r)
		}

		seen[r] = true
	}

	if ReasonKnown("nope") {
		t.Error("an unknown reason must not be known")
	}

	if ReasonEnds(ReasonStepLimit) || ReasonEnds(ReasonTimeLimit) || !ReasonEnds(ReasonNeedsSignIn) {
		t.Error("a limit ends the turn only; a lost connection ends the session")
	}
}

// Every reason, and every way a session ends, has a sentence in both languages: without one the panel shows the key.
func TestEveryReasonAndEndHasASentenceInBothLanguages(t *testing.T) {
	t.Parallel()

	ends := []EndReason{
		EndUser, EndExited, EndProtocol, EndTimeout, EndIdle, EndFlood, EndShutdown, EndStartFailed, EndLocked,
		EndBudgetRejected, EndConnection,
	}

	for _, file := range []string{"en.json", "pt-BR.json"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "web", "resources", "lang", file))
		if err != nil {
			t.Fatal(err)
		}

		var lang struct {
			UI struct {
				Failure map[string]string `json:"agent_failure"`
				Chat    map[string]any    `json:"chat"`
			} `json:"ui"`
		}

		if err := json.Unmarshal(raw, &lang); err != nil {
			t.Fatal(err)
		}

		edits := []string{
			strings.TrimPrefix(NoticeEditsAuto, ReasonMessageKey("")),
			strings.TrimPrefix(NoticeEditsAsk, ReasonMessageKey("")),
		}

		for _, r := range append(Reasons(), edits...) {
			if lang.UI.Failure[r] == "" {
				t.Errorf("%s has no ui.agent_failure.%s", file, r)
			}

			if key := ReasonMessageKey(r); file == "en.json" {
				if noticeSentences[key] != lang.UI.Failure[r] {
					t.Errorf("the export says %q for %s, the panel %q", noticeSentences[key], r, lang.UI.Failure[r])
				}

				md := RenderMarkdown(Transcript{Events: []Event{{Kind: KindNotice, Text: key}}})
				if strings.Contains(md, key) || !strings.Contains(md, noticeSentences[key]) {
					t.Errorf("the export shows the key %s", key)
				}
			}
		}

		for _, e := range ends {
			if s, _ := lang.UI.Chat["ended_"+string(e)].(string); s == "" {
				t.Errorf("%s has no ui.chat.ended_%s", file, e)
			}
		}
	}
}

func TestCheckProviderProfile(t *testing.T) {
	t.Parallel()

	if err := CheckProviderProfile("my-gpt", "con_abc", "gpt-x"); err != nil {
		t.Fatalf("a valid profile was refused: %v", err)
	}

	for _, tc := range []struct {
		name, connection, model string
		want                    error
	}{
		{"", "con_abc", "m", ErrProfileName},
		{"Bad Name", "con_abc", "m", ErrProfileName},
		{"ok", "", "m", ErrProviderConnection},
		{"ok", "con\n", "m", ErrProviderConnection},
		{"ok", "con_abc", "", ErrProviderModel},
		{"ok", "c", strings.Repeat("m", MaxModelLength+1), ErrProviderModel},
	} {
		if err := CheckProviderProfile(tc.name, tc.connection, tc.model); !errors.Is(err, tc.want) {
			t.Errorf("%+v = %v", tc, err)
		}
	}
}

func TestNewKindsAndReasonsAreValid(t *testing.T) {
	t.Parallel()

	if !KindUsage.Valid() || !EndBudgetRejected.Valid() || !EndConnection.Valid() {
		t.Error("the usage kind and the two new end reasons must be valid")
	}
}
