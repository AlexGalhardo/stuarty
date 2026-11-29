package chat

import (
	"errors"
	"slices"
	"time"
)

// Mode is how a session runs (SDD-017 section 14.1, ADR-0054): the local agent over ACP, or the runner of
// Stuarty over a connection of the providers layer. The mode of a provider session is the credential kind
// of its connection when it starts.
type Mode string

// The modes of a session.
const (
	ModeLocalACP Mode = "local_acp"
	ModeOAuth    Mode = "oauth"
	ModeAPIKey   Mode = "api_key"
)

// Valid reports whether m is a mode.
func (m Mode) Valid() bool { return m == ModeLocalACP || m == ModeOAuth || m == ModeAPIKey }

// Provider reports whether the session runs the runner of Stuarty over a connection.
func (m Mode) Provider() bool { return m == ModeOAuth || m == ModeAPIKey }

// ModeOfCredential is the mode of a provider session over a credential kind (`api_key` or `oauth`), and false for
// any other kind.
func ModeOfCredential(kind string) (Mode, bool) {
	switch Mode(kind) {
	case ModeOAuth, ModeAPIKey:
		return Mode(kind), true
	case ModeLocalACP:
	}

	return "", false
}

// The limits of a provider session (SDD-017 section 14.3, D-164 question 7). They are constants: nothing
// raises them, and a person may only lower the steps of one session.
const (
	// MaxSteps is the most tool steps of one turn. A step is one model request that returns tool calls.
	MaxSteps = 25
	// MaxTurn is the wall time of one turn.
	MaxTurn = 15 * time.Minute
	// MaxToolResultBytes is the most of a tool result that is sent to the model; the rest is cut and marked.
	MaxToolResultBytes = 32 << 10
)

// StepsFor is the number of steps a session may take in a turn when a person asked for want: want is a
// lowering only, so 0, a negative number or one above MaxSteps gives MaxSteps.
func StepsFor(want int) int {
	if want <= 0 || want > MaxSteps {
		return MaxSteps
	}

	return want
}

// ClipToolResult returns text cut to MaxToolResultBytes on a character boundary, with a mark when it was cut.
func ClipToolResult(text string) (string, bool) {
	if len(text) <= MaxToolResultBytes {
		return text, false
	}

	cut := MaxToolResultBytes
	for cut > 0 && !isRuneStart(text[cut]) {
		cut--
	}

	return text[:cut] + "\n[cut: the rest of this result was not sent to the model]", true
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

// DefaultContextTokens is the context of a model whose catalogue does not say it (SDD-017 section 14.3).
const DefaultContextTokens = 128_000

// DroppedResult takes the place of an old tool result that no longer fits the context of the model. The result
// itself stays in the history, since a call with none is refused.
const DroppedResult = "[this old result was dropped to fit the context of the model: call the tool again if needed]"

// DropResults is how many of the old tool results of a conversation, oldest first, become DroppedResult so that a
// request of total bytes fits limit, and false when it does not fit even with all of them dropped. A result that is
// not longer than DroppedResult saves nothing.
func DropResults(total int, old []int, limit int) (int, bool) {
	n := 0

	for ; n < len(old) && total > limit; n++ {
		total -= max(old[n]-len(DroppedResult), 0)
	}

	return n, total <= limit
}

// The reasons a turn of a provider session ends or a provider session cannot start (SDD-017 section 14.5).
// Each has a plain sentence in the language files under MessageKey.
const (
	ReasonConnectionMissing   = "connection_missing"
	ReasonNeedsSignIn         = "needs_sign_in"
	ReasonProviderAuth        = "provider_auth"
	ReasonRateLimited         = "rate_limited"
	ReasonPlanLimit           = "plan_limit"
	ReasonProviderUnavailable = "provider_unavailable"
	ReasonModelNoTools        = "model_no_tools"
	ReasonModelUnreadable     = "model_unreadable"
	ReasonPriceUnknown        = "price_unknown"
	ReasonBudgetPending       = "budget_pending"
	ReasonBudgetExhausted     = "budget_exhausted"
	ReasonBudgetRejected      = "budget_rejected"
	ReasonCostCeiling         = "cost_ceiling"
	ReasonStepLimit           = "step_limit"
	ReasonTimeLimit           = "time_limit"
	ReasonContextFull         = "context_full"
	ReasonAnswerCut           = "answer_cut"
	ReasonProviderRefused     = "provider_refused"
	ReasonLocalOnly           = "local_only"
	ReasonSignInNotSupported  = "sign_in_not_supported"
	ReasonCancelled           = "cancelled"
	ReasonLocked              = "locked"
)

// The reasons a local agent cannot start get a plain sentence too (SDD-017 section 14.5).
const (
	ReasonAgentNotFound       = "not_found"
	ReasonAgentSignInRequired = "sign_in_required"
	ReasonAgentProtocol       = "protocol_version"
	ReasonAgentNoHTTPMCP      = "no_http_mcp"
)

// The notices of the switch that runs edits without asking, as keys of the language files.
const (
	NoticeEditsAuto = "ui.agent_failure.edits_auto"
	NoticeEditsAsk  = "ui.agent_failure.edits_ask"
)

var reasonKeys = []string{
	ReasonConnectionMissing, ReasonNeedsSignIn, ReasonProviderAuth, ReasonRateLimited, ReasonPlanLimit,
	ReasonProviderUnavailable, ReasonModelNoTools, ReasonModelUnreadable, ReasonPriceUnknown, ReasonBudgetPending,
	ReasonBudgetExhausted, ReasonBudgetRejected, ReasonCostCeiling, ReasonStepLimit, ReasonTimeLimit,
	ReasonContextFull, ReasonAnswerCut, ReasonProviderRefused, ReasonLocalOnly, ReasonSignInNotSupported,
	ReasonCancelled, ReasonLocked, ReasonAgentNotFound, ReasonAgentSignInRequired, ReasonAgentProtocol,
	ReasonAgentNoHTTPMCP,
}

// Reasons lists every reason, for the tests of the language files.
func Reasons() []string { return slices.Clone(reasonKeys) }

// ReasonKnown reports whether r is a reason of this package.
func ReasonKnown(r string) bool { return slices.Contains(reasonKeys, r) }

// ReasonMessageKey is the key of the plain sentence of a reason in the language files.
func ReasonMessageKey(reason string) string { return "ui.agent_failure." + reason }

// ReasonEnds reports whether a reason ends the session and not only the turn: the others leave it idle for
// the next message.
func ReasonEnds(reason string) bool {
	switch reason {
	case ReasonConnectionMissing, ReasonNeedsSignIn, ReasonProviderAuth, ReasonBudgetRejected, ReasonLocked,
		ReasonLocalOnly, ReasonSignInNotSupported, ReasonModelNoTools, ReasonPriceUnknown:
		return true
	}

	return false
}

// CallClass says whether a call to a tool of Stuarty only reads.
type CallClass int

// The classes of a call.
const (
	// CallChange is every call that is not known to be a read: it needs the confirmation of a person.
	CallChange CallClass = iota
	// CallRead is a call known to change nothing.
	CallRead
)

// readCalls lists, for each tool of Stuarty's MCP server, what reads: "*" is every call of the tool, else the
// actions that read. A tool or an action that is not here changes something as far as the product knows, so it
// is confirmed. A test of web/app/mcp fails when a tool or an action of the definitions is not classified here
// or in changeCalls.
var readCalls = map[string][]string{
	"project_list":  {"*"},
	"project_get":   {"*"},
	"command_help":  {"*"},
	"media_inspect": {"*"},
	"view":          {"*"},
	"lint":          {"*"},
	"job_get":       {"*"},
	"connection":    {"*"},
	"history":       {"list", "activity", "diff", "checkpoints"},
	"image":         {"list", "show", "analyze"},
	"library":       {"search", "list", "get", "lint"},
	"project_item":  {"revisions"},
	"publication":   {"show", "list", "day"},
	"template":      {"list"},
}

// changeCalls is every tool and action that is not a read, written out so that a new tool or action must be
// classified on purpose: the test compares the two tables with the catalogue.
var changeCalls = map[string][]string{
	"project_create": {"*"},
	"project_trash":  {"*"},
	"edit":           {"*"},
	"media_import":   {"*"},
	"font_import":    {"*"},
	"job_start":      {"*"},
	"job_cancel":     {"*"},
	"history":        {"undo", "redo", "revert", "rename_checkpoint", "checkpoint", "remove_checkpoint"},
	"image":          {"create", "edit", "undo", "redo", "export", "import"},
	"library":        {"write", "render"},
	"project_item": {
		"add", "move", "rename", "trash", "restore", "brief", "briefing", "text", "revert", "check", "update",
		"promote", "skip", "unskip",
	},
	"publication": {"create", "schedule", "duplicate", "plan", "slot"},
	"template":    {"save", "new", "export", "import"},
}

// ClassifyCall is the class of a call of a tool of Stuarty with an action ("" when the tool has none). It is
// decided by this table and by nothing the model wrote besides the two names it sends to run the call: a tool
// that is not in the catalogue, or an action that is not listed for it, is a change.
func ClassifyCall(tool, action string) CallClass {
	actions, ok := readCalls[tool]
	if !ok {
		return CallChange
	}

	if slices.Contains(actions, "*") {
		return CallRead
	}

	if action != "" && slices.Contains(actions, action) {
		return CallRead
	}

	return CallChange
}

// CallTables returns copies of the two tables, for the test that compares them with the definitions.
func CallTables() (reads, changes map[string][]string) {
	reads, changes = map[string][]string{}, map[string][]string{}

	for k, v := range readCalls {
		reads[k] = slices.Clone(v)
	}

	for k, v := range changeCalls {
		changes[k] = slices.Clone(v)
	}

	return reads, changes
}

// MaxModelLength is the longest model id of a provider profile.
const MaxModelLength = 128

// The refusals of a provider profile besides ErrProfileName (SDD-017 section 14.1), one for each member.
var (
	ErrProviderConnection = errors.New("a provider profile names a connection, by its id")
	ErrProviderModel      = errors.New("a provider profile names a model, in at most 128 printable characters")
)

// CheckProviderProfile applies the syntactic rules to a provider profile as a person typed it: a valid name, a
// connection id and a model of printable text. The error says which member is wrong. That the connection exists
// and offers a chat is the service's.
func CheckProviderProfile(name, connectionID, model string) error {
	switch {
	case !ValidProfileName(name):
		return ErrProfileName
	case connectionID == "" || len(connectionID) > 64 || hasControl(connectionID):
		return ErrProviderConnection
	case model == "" || len(model) > MaxModelLength || hasControl(model):
		return ErrProviderModel
	}

	return nil
}

// alwaysConfirm are the tools whose calls a person confirms even when the session runs edits without asking:
// the ones that start a costly generation or a publication. They wait in the approval queue as well; this is the
// second gate (SDD-017 section 14.4).
var alwaysConfirm = []string{"job_start", "publication", "job_cancel"}

// AlwaysConfirm reports whether the calls of a tool are confirmed whatever the switch of the session says.
func AlwaysConfirm(tool string) bool { return slices.Contains(alwaysConfirm, tool) }
