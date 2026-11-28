package contract

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/cli"
	"github.com/AlexGalhardo/stuarty/web/app/mcp"
)

// row is one line of the parity table of SDD-003 section 7.1 for an operation of
// the first service. Pending is the task that delivers the operation: until
// then it has no Service method and its tool and command are stubs.
type row struct {
	method  string // the Service method
	tool    string // the MCP tool, empty when the operation has none
	command string // the CLI command
	route   string // "METHOD /path" of the HTTP API
	pending string
	// httpOnly marks an operation with no MCP tool and no CLI command, by design
	// (SDD-003 section 7.1, exception E-4): only the HTTP route reaches it.
	httpOnly bool
	// noMethod marks an operation that is not a Service method (SDD-003 section
	// 7.1, exception E-1: the event stream lives in the hub of the owner).
	noMethod bool
}

var parity = []row{
	{method: "ProjectList", tool: "project_list", command: "project:list", route: "GET /projects"},
	{method: "ProjectCreate", tool: "project_create", command: "project:create", route: "POST /projects"},
	{method: "ProjectUpdate", tool: "project_item", command: "project:update", route: "PATCH /projects/{}"},
	{method: "ProjectGet", tool: "project_get", command: "project:show", route: "GET /projects/{}"},
	{method: "ProjectTrash", tool: "project_trash", command: "project:trash", route: "POST /projects/{}/trash"},
	{method: "ProjectRestore", tool: "project_trash", command: "project:restore", route: "POST /projects/{}/restore"},
	{
		method: "StandaloneVideoList", tool: "project_list", command: "video:standalone-list",
		route: "GET /standalone/videos",
	},
	{
		method: "StandaloneVideoCreate", tool: "project_create", command: "video:quick-open",
		route: "POST /standalone/videos",
	},
	{method: "StandaloneVideoUpload", route: "POST /standalone/videos/upload", httpOnly: true},
	{
		method: "StandalonePromote", tool: "project_item", command: "video:promote",
		route: "POST /standalone/videos/{}/promote",
	},
	{
		method: "ImageOpenFromAsset", tool: "image", command: "image:quick-open",
		route: "POST /images/from-asset",
	},
	{method: "Edit", tool: "edit", command: "edit", route: "POST /projects/{}/edit"},
	{method: "CommandHelp", tool: "command_help", command: "command:help", route: "GET /commands"},
	{method: "HistoryList", tool: "history", command: "history", route: "GET /projects/{}/history"},
	{method: "Undo", tool: "history", command: "undo", route: "POST /projects/{}/undo"},
	{method: "Redo", tool: "history", command: "redo", route: "POST /projects/{}/redo"},
	{method: "HistoryRevert", tool: "history", command: "revert", route: "POST /projects/{}/revert"},
	{method: "HistoryDiff", tool: "history", command: "diff", route: "GET /projects/{}/diff"},
	{method: "CheckpointCreate", tool: "history", command: "checkpoint:create", route: "POST /projects/{}/checkpoints"},
	{method: "CheckpointList", tool: "history", command: "checkpoint:list", route: "GET /projects/{}/checkpoints"},
	{
		method: "CheckpointRename", tool: "history", command: "checkpoint:rename",
		route: "PATCH /projects/{}/checkpoints/{}",
	},
	{
		method: "CheckpointRemove", tool: "history", command: "checkpoint:remove",
		route: "DELETE /projects/{}/checkpoints/{}",
	},
	{method: "MediaImport", tool: "media_import", command: "media:import", route: "POST /projects/{}/media"},
	{method: "MediaInspect", tool: "media_inspect", command: "media:inspect", route: "GET /projects/{}/media/{}"},
	{method: "MediaList", tool: "media_inspect", command: "media:list", route: "GET /projects/{}/media"},
	{method: "MediaTrash", command: "media:trash", route: "POST /projects/{}/media/{}/trash"},
	{method: "MediaRestore", command: "media:restore", route: "POST /projects/{}/media/{}/restore"},
	{method: "TemplateList", tool: "template", command: "template:list", route: "GET /templates"},
	{method: "TemplateSave", tool: "template", command: "template:save", route: "POST /templates"},
	{
		method: "TemplateInstantiate", tool: "template", command: "template:new",
		route: "POST /templates/{}/instantiate",
	},
	{method: "TemplateExport", tool: "template", command: "template:export", route: "GET /templates/{}/file"},
	{method: "TemplateImport", tool: "template", command: "template:import", route: "POST /templates/import"},
	{method: "Lint", tool: "lint", command: "lint", route: "GET /projects/{}/lint"},
	{method: "JobStart", tool: "job_start", command: "export", route: "POST /projects/{}/jobs"},
	{method: "JobGet", tool: "job_get", command: "job:show", route: "GET /jobs/{}"},
	{method: "JobCancel", tool: "job_cancel", command: "job:cancel", route: "POST /jobs/{}/cancel"},
	{method: "JobList", tool: "job_get", command: "job:list", route: "GET /projects/{}/jobs"},
	{method: "ViewFrame", tool: "view", command: "view", route: "GET /projects/{}/frame"},
	{method: "ViewSheet", tool: "view", command: "view", route: "GET /projects/{}/sheet"},
	{method: "AudioMeasure", tool: "view", command: "view", route: "GET /projects/{}/audio-measure"},
	// The hand-off from an external motion engine (SDD-011 section 15): view with mode motion.
	{method: "MotionBrief", tool: "view", command: "motion:brief", route: "GET /projects/{}/motion/brief"},
	// The check has no tool: the tool list has no room for it (SDD-011 section 15.5).
	{method: "MotionCheck", command: "motion:check", route: "GET /projects/{}/motion/check"},
	// The replacement is a batch of clip.replace_media in one edit call over MCP: it has no tool of its own.
	{method: "MotionReplace", command: "motion:replace", route: "POST /projects/{}/motion/replace"},
	{method: "TrashEmpty", route: "POST /trash/empty", httpOnly: true},
	{method: "Doctor", command: "doctor", route: "GET /system"},
	{method: "SnapPoints", route: "GET /projects/{}/snap-points", httpOnly: true},
	{method: "FontList", command: "fonts", route: "GET /fonts"},
	// Edit by text (SDD-023): the two reads are sections of media_inspect for an agent; the cut is the command
	// transcript.delete_range of the edit tool.
	{method: "TranscriptView", tool: "media_inspect", command: "transcript:show", route: "GET /projects/{}/transcript"},
	{
		method: "TranscriptDetectFillers", tool: "media_inspect", command: "transcript:fillers",
		route: "GET /projects/{}/transcript/fillers",
	},
	// Vertical cuts (SDD-024 section 8): HTTP only, because the skill file and the first discovery call are at
	// their limits and a tool or a command would not fit (SDD-024 section 9).
	{method: "CutsPropose", route: "GET /projects/{}/cuts", httpOnly: true},
	{method: "AssetList", tool: "media_inspect", command: "asset:list", route: "GET /assets"},
	{method: "AssetGet", tool: "media_inspect", command: "asset:show", route: "GET /assets/{}"},
	{method: "AssetUses", command: "asset:uses", route: "GET /assets/{}/uses"},
	{method: "AssetSetInfo", tool: "media_import", command: "asset:set", route: "PUT /assets/{}"},
	{method: "AssetTag", tool: "media_import", command: "asset:tag", route: "POST /assets/{}/tags"},
	{method: "AssetRename", tool: "media_import", command: "asset:rename", route: "POST /assets/{}/rename"},
	{method: "AssetImport", tool: "media_import", command: "asset:import", route: "POST /assets/import"},
	// The bytes of a file cannot travel in a tool call or a command line: the upload is HTTP only (SDD-011 §14.13).
	{method: "AssetUpload", route: "POST /assets/upload", httpOnly: true},
	{method: "AssetUnlink", tool: "media_import", command: "asset:unlink", route: "POST /assets/{}/unlink"},
	// The path of a stored file is for a person: the command always refuses, there is no MCP tool, and the route
	// is absent in network mode (SDD-003 exception E-6, SDD-011 section 14.10).
	{method: "AssetReveal", command: "asset:path", route: "POST /assets/{}/reveal"},
	{method: "AuditList", command: "audit", route: "GET /audit"},
	{method: "ActivityList", tool: "history", command: "activity", route: "GET /history"},
	{method: "ExportFile", route: "GET /jobs/{}/file", httpOnly: true},
	// The CLI command tools:install is for the person at the terminal and has
	// no MCP tool (SDD-007 section 6.8, SDD-003 section 7.1).
	{method: "ToolsInstall", command: "tools:install", route: "POST /system/tools/install"},
	{method: "ToolsStatus", route: "GET /system/tools", httpOnly: true},
	// Key management is for a person who logged in, in network mode: no MCP tool
	// and no CLI command (SDD-000 section 1, SDD-007 section 4.2).
	{method: "KeyCreate", route: "POST /keys", httpOnly: true},
	{method: "KeyList", route: "GET /keys", httpOnly: true},
	{method: "KeyRevoke", route: "DELETE /keys/{}", httpOnly: true},
	{method: "Events", command: "events", route: "GET /projects/{}/events", noMethod: true},
	// Bundles move whole projects as files: no MCP tool (SDD-003 section 7.1,
	// exception E-3).
	{method: "ProjectBundleExport", command: "bundle:export", route: "POST /projects/{}/bundle"},
	{method: "ProjectBundleImport", command: "bundle:import", route: "POST /projects/import"},
	// The font import has the MCP tool font_import (VV-024); the brand kit has
	// none (SDD-000 section 1, exception E-3).
	{method: "FontImport", tool: "font_import", command: "font:import", route: "POST /fonts"},
	{method: "BrandKitGet", command: "brand:show", route: "GET /brand-kit"},
	{method: "BrandKitSet", command: "brand:set", route: "PUT /brand-kit"},
	// OpenTimelineIO moves a timeline as a file: no MCP tool (SDD-003 section 7.1, exception E-3).
	{method: "ProjectOtioExport", command: "otio:export", route: "GET /projects/{}/otio"},
	{method: "ProjectOtioImport", command: "otio:import", route: "POST /projects/{}/otio"},
	// The production of a project (SDD-003 section 2.3.1): the description is project_get with detail overview, a
	// copy is project_create with from, and the brief is project_item with action brief.
	{method: "ProjectDescribe", tool: "project_get", command: "project:describe", route: "GET /projects/{}/describe"},
	{
		method:  "ProjectDuplicate",
		tool:    "project_create",
		command: "project:duplicate",
		route:   "POST /projects/{}/duplicate",
	},
	{method: "ProjectItemAdd", tool: "project_item", command: "item:add", route: "POST /projects/{}/items"},
	{method: "ProjectItemMove", tool: "project_item", command: "item:move", route: "POST /projects/{}/items/{}/move"},
	{
		method: "ProjectItemRename", tool: "project_item", command: "item:rename",
		route: "POST /projects/{}/items/{}/rename",
	},
	{
		method:  "ProjectItemTrash",
		tool:    "project_item",
		command: "item:trash",
		route:   "POST /projects/{}/items/{}/trash",
	},
	{
		method: "ProjectItemRestore", tool: "project_item", command: "item:restore",
		route: "POST /projects/{}/items/{}/restore",
	},
	// The kind and the workflow of a project (epic 78): skipping a step is project_item with the action skip, or
	// unskip to put it back, and the step is the title.
	{
		method: "ProjectStepSkip", tool: "project_item", command: "project:step",
		route: "POST /projects/{}/steps/{}/skip",
	},
	{method: "BriefGet", tool: "project_item", command: "brief:show", route: "GET /projects/{}/brief"},
	{method: "BriefSet", tool: "project_item", command: "brief:set", route: "PUT /projects/{}/brief"},
	// The guided briefing (SDD-005 section 5.12.1): project_item with action briefing.
	{
		method:  "BriefingQuestions",
		tool:    "project_item",
		command: "briefing:questions",
		route:   "GET /briefing/questions",
	},
	{method: "BriefingAnswer", tool: "project_item", command: "briefing:answer", route: "PUT /projects/{}/briefing"},
	// Connections (SDD-014 section 10): the read-only tool lists or reads one; creating, removing and
	// testing one take a credential or reach the network, so they have no tool.
	{method: "ConnectionList", tool: "connection", command: "connection:list", route: "GET /connections"},
	{method: "ConnectionGet", tool: "connection", command: "connection:show", route: "GET /connections/{}"},
	{method: "ConnectionCreate", command: "connection:add", route: "POST /connections"},
	{method: "ConnectionRemove", command: "connection:remove", route: "DELETE /connections/{}"},
	{method: "ConnectionTest", command: "connection:test", route: "POST /connections/{}/test"},
	// The outbound webhooks (SDD-022): the read-only connection tool lists or reads them with webhooks true, host only;
	// registering one is a person's action, so the writes have no tool.
	{method: "WebhookEventList", command: "webhook:events", route: "GET /webhook-events"},
	{method: "WebhookList", tool: "connection", command: "webhook:list", route: "GET /webhooks"},
	{method: "WebhookGet", command: "webhook:show", route: "GET /webhooks/{}"},
	{method: "WebhookCreate", command: "webhook:add", route: "POST /webhooks"},
	{method: "WebhookUpdate", command: "webhook:update", route: "PATCH /webhooks/{}"},
	{method: "WebhookRemove", command: "webhook:remove", route: "DELETE /webhooks/{}"},
	{method: "WebhookRotateSecret", command: "webhook:rotate-secret", route: "POST /webhooks/{}/rotate-secret"},
	{method: "WebhookTest", command: "webhook:test", route: "POST /webhooks/{}/test"},
	{method: "WebhookDeliveryList", command: "webhook:deliveries", route: "GET /webhooks/{}/deliveries"},
	{
		method: "WebhookRedeliver", command: "webhook:redeliver",
		route: "POST /webhooks/{}/deliveries/{}/redeliver",
	},
	// The image documents of SDD-021: one MCP tool with an action per operation.
	{method: "ImageCreate", tool: "image", command: "image:create", route: "POST /images"},
	{method: "ImageList", tool: "image", command: "image:list", route: "GET /images"},
	{method: "ImageDescribe", tool: "image", command: "image:show", route: "GET /images/{}"},
	{method: "ImageEdit", tool: "image", command: "image:edit", route: "POST /images/{}/edit"},
	{method: "ImageUndo", tool: "image", command: "image:undo", route: "POST /images/{}/undo"},
	{method: "ImageRedo", tool: "image", command: "image:redo", route: "POST /images/{}/redo"},
	{method: "ImageExport", tool: "image", command: "image:export", route: "POST /images/{}/export"},
	{method: "ImageImport", tool: "image", command: "image:import", route: "POST /images/import"},
	// Revert, the diff and the checkpoints of an image (epic 50): the tool is history with domain image.
	{method: "ImageRevert", tool: "history", command: "image:revert", route: "POST /images/{}/revert"},
	{method: "ImageDiff", tool: "history", command: "image:diff", route: "GET /images/{}/diff"},
	{
		method: "ImageCheckpointCreate", tool: "history", command: "image:checkpoint:create",
		route: "POST /images/{}/checkpoints",
	},
	{
		method: "ImageCheckpointList", tool: "history", command: "image:checkpoint:list",
		route: "GET /images/{}/checkpoints",
	},
	{
		method: "ImageCheckpointRename", tool: "history", command: "image:checkpoint:rename",
		route: "PATCH /images/{}/checkpoints/{}",
	},
	{
		method: "ImageCheckpointRemove", tool: "history", command: "image:checkpoint:remove",
		route: "DELETE /images/{}/checkpoints/{}",
	},
	// The export presets, the check against one and the batch (SDD-004 sections 8.2 to 8.4). The MCP tools are the
	// ones that already exist (NFR-020 leaves no room for three more): command_help with domain export, lint with a
	// preset, and job_start with kind export_batch.
	{method: "ExportPresetList", tool: "command_help", command: "export:presets", route: "GET /export-presets"},
	{method: "ExportCheck", tool: "lint", command: "export:check", route: "GET /projects/{}/export-check"},
	{method: "ExportBatch", tool: "job_start", command: "export:batch", route: "POST /projects/{}/export-batches"},
	// The reads of the image editor screen (SDD-012 section 24.3): HTTP only, an agent has the text view.
	{method: "ImageImportFile", route: "POST /images/import/file", httpOnly: true},
	{method: "ImageFrame", route: "GET /images/{}/frame", httpOnly: true},
	{method: "ImageHistory", route: "GET /images/{}/history", httpOnly: true},
	{method: "ImageFile", route: "GET /images/{}/exports/{}", httpOnly: true},
	// The audio documents of SDD-026: edit, history and image take domain audio; the reads of the screen are HTTP only.
	{method: "SoundCreate", tool: "image", command: "sound:create", route: "POST /audio-docs"},
	{method: "SoundList", tool: "image", command: "sound:list", route: "GET /audio-docs"},
	{method: "SoundDescribe", tool: "image", command: "sound:show", route: "GET /audio-docs/{}"},
	{method: "SoundEdit", tool: "edit", command: "sound:edit", route: "POST /audio-docs/{}/edit"},
	{method: "SoundUndo", tool: "history", command: "sound:undo", route: "POST /audio-docs/{}/undo"},
	{method: "SoundRedo", tool: "history", command: "sound:redo", route: "POST /audio-docs/{}/redo"},
	{method: "SoundExport", tool: "image", command: "sound:export", route: "POST /audio-docs/{}/export"},
	{method: "SoundAnalyze", tool: "image", command: "sound:analyze", route: "GET /audio-docs/{}/loudness"},
	{method: "SoundRevert", tool: "history", command: "sound:revert", route: "POST /audio-docs/{}/revert"},
	{method: "SoundDiff", tool: "history", command: "sound:diff", route: "GET /audio-docs/{}/diff"},
	{
		method: "SoundCheckpointCreate", tool: "history", command: "sound:checkpoint:create",
		route: "POST /audio-docs/{}/checkpoints",
	},
	{
		method: "SoundCheckpointList", tool: "history", command: "sound:checkpoint:list",
		route: "GET /audio-docs/{}/checkpoints",
	},
	{
		method: "SoundCheckpointRename", tool: "history", command: "sound:checkpoint:rename",
		route: "PATCH /audio-docs/{}/checkpoints/{}",
	},
	{
		method: "SoundCheckpointRemove", tool: "history", command: "sound:checkpoint:remove",
		route: "DELETE /audio-docs/{}/checkpoints/{}",
	},
	{method: "SoundImportFile", route: "POST /audio-docs/import/file", httpOnly: true},
	{method: "SoundWaveform", route: "GET /audio-docs/{}/waveform", httpOnly: true},
	{method: "SoundSpectrogram", route: "GET /audio-docs/{}/spectrogram", httpOnly: true},
	{method: "SoundPreview", route: "GET /audio-docs/{}/preview", httpOnly: true},
	{method: "SoundHistory", route: "GET /audio-docs/{}/history", httpOnly: true},
	{method: "SoundFile", route: "GET /audio-docs/{}/exports/{}", httpOnly: true},
	// The approval queue (SDD-015 section 10): no MCP tool of its own, the read is job_get (approvals,
	// approval_id; D-093); deciding, writing a rule and setting a ceiling are for a person, have no tool,
	// and their commands always fail for an agent.
	{method: "ApprovalList", tool: "job_get", command: "approval:list", route: "GET /approvals"},
	{method: "ApprovalGet", tool: "job_get", command: "approval:show", route: "GET /approvals/{}"},
	{method: "ApprovalDecide", command: "approval:decide", route: "POST /approvals/{}/decide"},
	{method: "ApprovalRuleList", command: "approval:rule:list", route: "GET /approval-rules"},
	{method: "ApprovalRuleSet", command: "approval:rule:set", route: "POST /approval-rules"},
	{method: "ApprovalRuleRemove", command: "approval:rule:remove", route: "DELETE /approval-rules/{}"},
	// Screen recording (SDD-025 section 11): no MCP tool of its own, the tool list is at its byte budget. A recording
	// is read and listed with job_get and stopped with job_cancel; placement, starting,
	// adding to the project and Not now have no tool (the last three are for a person).
	{method: "RecordingSources", command: "recording:sources", route: "GET /recording/sources"},
	{method: "RecordingStart", command: "recording:start", route: "POST /recordings"},
	{method: "RecordingStop", tool: "job_cancel", command: "recording:stop", route: "POST /recordings/{}/stop"},
	{method: "RecordingPause", command: "recording:pause", route: "POST /recordings/{}/pause"},
	{method: "RecordingResume", command: "recording:resume", route: "POST /recordings/{}/resume"},
	{method: "RecordingEvents", command: "recording:events", route: "GET /recordings/{}/events"},
	{method: "RecordingCancel", command: "recording:cancel", route: "POST /recordings/{}/cancel"},
	{method: "RecordingGet", tool: "job_get", command: "recording:show", route: "GET /recordings/{}"},
	{method: "RecordingList", tool: "job_get", command: "recording:list", route: "GET /recordings"},
	{method: "RecordingConfirm", command: "recording:confirm", route: "POST /recordings/{}/confirm"},
	{method: "RecordingDismiss", command: "recording:dismiss", route: "POST /recordings/{}/dismiss"},
	{method: "RecordingPlace", command: "recording:place", route: "POST /recordings/{}/place"},
	// The agent flow of a recording (epic 64, SDD-025 section 19): no MCP tool, the tool list is at its byte budget.
	// An agent over MCP reads the plan, the marks and the proposals with job_get; it prepares, marks and proposes
	// through the CLI and HTTP, and a person decides.
	{method: "RecordingPrepare", command: "recording:prepare", route: "POST /recordings/prepare"},
	{method: "RecordingMark", command: "recording:mark", route: "POST /recordings/{}/marks"},
	{method: "RecordingProposeCuts", command: "recording:propose", route: "POST /recordings/{}/proposals"},
	{
		method: "RecordingProposalDecide", command: "recording:decide",
		route: "POST /recordings/{}/proposals/{}/decide",
	},
	// A capture of a browser cannot be driven from outside (SDD-025 section 18.3).
	{method: "RecordingUploadBegin", route: "POST /recordings/upload", httpOnly: true},
	{method: "RecordingUploadChunk", route: "PUT /recordings/{}/upload/{}/{}", httpOnly: true},
	{method: "RecordingUploadFinish", route: "POST /recordings/{}/finish", httpOnly: true},
	{method: "CostSummary", command: "cost:show", route: "GET /cost"},
	{method: "CostCeilingSet", command: "cost:ceiling", route: "PUT /cost/ceilings"},
	// Social networks and publishing (SDD-020 section 13): no MCP tool routes to them yet; an agent reaches them
	// through the CLI and HTTP. The sign-in redirect is the browser's: it has no command.
	{method: "SocialNetworkList", command: "social:network:list", route: "GET /social/networks"},
	{method: "SocialConnectBegin", command: "social:connect", route: "POST /social/connect"},
	{method: "SocialConnectComplete", route: "POST /social/complete", httpOnly: true},
	{method: "SocialAccountList", command: "social:account:list", route: "GET /social/accounts"},
	{method: "SocialAccountSelect", route: "POST /social/select", httpOnly: true},
	{method: "SocialPriceSet", route: "POST /social/price", httpOnly: true},
	{method: "PublishValidate", command: "publish:validate", route: "POST /publish/validate"},
	{method: "PublishNow", tool: "job_start", command: "publish:now", route: "POST /publish"},
	{method: "PublishStatus", tool: "job_get", command: "publish:status", route: "GET /publish/{}"},
	// The calendar of publications (SDD-020 section 29): the tool publication has an action for create, schedule,
	// show and list (author decision D-143, which revises D-094). Changing, sending now, retrying and cancelling
	// have no tool, and approval stays with a person.
	{method: "PublicationCreate", tool: "publication", command: "publication:create", route: "POST /publications"},
	{method: "PublicationGet", tool: "publication", command: "publication:show", route: "GET /publications/{}"},
	{method: "PublicationList", tool: "publication", command: "publication:list", route: "GET /publications"},
	{method: "PublicationUpdate", command: "publication:update", route: "PUT /publications/{}"},
	{
		method: "PublicationSchedule", tool: "publication", command: "publication:schedule",
		route: "POST /publications/{}/schedule",
	},
	{method: "PublicationSendNow", command: "publication:send-now", route: "POST /publications/{}/send-now"},
	{method: "PublicationRetry", command: "publication:retry", route: "POST /publications/{}/retry"},
	{method: "PublicationCancel", command: "publication:cancel", route: "POST /publications/{}/cancel"},
	// The day of the calendar (SDD-020 section 30A, D-146): four more actions of the tool publication. Marking a quiet
	// day and the .ics export have no tool: a person marks a day, and the file is a download.
	{
		method: "PublicationDuplicate", tool: "publication", command: "publication:duplicate",
		route: "POST /publications/{}/duplicate",
	},
	{method: "CalendarPlan", tool: "publication", command: "calendar:plan", route: "GET /calendar/plan"},
	{method: "CalendarDaySet", tool: "publication", command: "calendar:day", route: "PUT /calendar/days/{}"},
	{method: "CalendarQuietSet", command: "calendar:quiet", route: "PUT /calendar/quiet/{}"},
	{method: "CalendarSlotSave", tool: "publication", command: "calendar:slot", route: "PUT /calendar/slots"},
	{
		method: "CalendarSlotDelete", tool: "publication", command: "calendar:slot-remove",
		route: "DELETE /calendar/slots/{}",
	},
	{method: "CalendarExport", command: "calendar:export", route: "GET /calendar/export"},
	// The AI providers (SDD-016 section 10): a generation starts with job_start (kind text.generate), the
	// byte budget of the tool list leaves no room for a tool of its own. Setting a price is for a person.
	{method: "ProviderList", command: "provider:list", route: "GET /providers"},
	{method: "ProviderModels", command: "provider:models", route: "GET /connections/{}/models"},
	{method: "ProviderPriceSet", command: "provider:price", route: "PUT /providers/prices"},
	{method: "TextGenerate", tool: "job_start", command: "text:generate", route: "POST /text/generate"},
	// The texts of a production (SDD-019): no tool of their own, the budget of the tool list leaves no room.
	// project_item has the actions text (list, read, write), revisions, revert and check (caption or script),
	// and job_start the kind text.draft, which a person approves.
	{method: "TextList", tool: "project_item", command: "text:list", route: "GET /texts"},
	{method: "TextGet", tool: "project_item", command: "text:show", route: "GET /projects/{}/texts/{}"},
	{method: "TextWrite", tool: "project_item", command: "text:write", route: "POST /projects/{}/texts"},
	{method: "TextWrite", tool: "project_item", command: "text:write", route: "PUT /projects/{}/texts/{}"},
	{
		method: "TextRevisions", tool: "project_item", command: "text:revisions",
		route: "GET /projects/{}/texts/{}/revisions",
	},
	{method: "TextRevert", tool: "project_item", command: "text:revert", route: "POST /projects/{}/texts/{}/revert"},
	{method: "TextDraft", tool: "job_start", command: "text:draft", route: "POST /projects/{}/texts/{}/draft"},
	{method: "CaptionValidate", tool: "project_item", command: "caption:validate", route: "POST /captions/validate"},
	{method: "ScriptEstimate", tool: "project_item", command: "script:estimate", route: "POST /scripts/estimate"},
	// The blog (SDD-019 section 13, SDD-020 sections 47 and 48): the check of a post is on every surface; the three
	// routes of the published posts are for the system of the creator, with a key of the scope posts:read, so they
	// are HTTP only.
	{method: "PostCheck", tool: "project_item", command: "post:check", route: "GET /projects/{}/texts/{}/post"},
	{method: "PublishedPostList", route: "GET /posts", httpOnly: true},
	{method: "PublishedPostGet", route: "GET /posts/{}", httpOnly: true},
	{method: "PublishedPostMedia", route: "GET /posts/{}/media/{}", httpOnly: true},
	// Image and voice generation (SDD-016 section 6.1, epic 10): job_start again, with the kinds image.generate
	// and voice.generate; the voices of a connection are read with the CLI or HTTP, as its models are.
	{method: "ImageGenerate", tool: "job_start", command: "image:generate", route: "POST /image/generate"},
	{method: "VoiceGenerate", tool: "job_start", command: "voice:generate", route: "POST /voice/generate"},
	// Removing a background and generating into an image document (SDD-016 section 6.5, epic 30): job_start with
	// the kind image.edit.
	{method: "ImageModelEdit", tool: "job_start", command: "image:model-edit", route: "POST /images/{}/model-edit"},
	{method: "VoiceList", command: "voice:list", route: "GET /connections/{}/voices"},
	// Video generation (SDD-016 section 6.4, epic 11): job_start with the kind video.generate.
	{method: "VideoGenerate", tool: "job_start", command: "video:generate", route: "POST /video/generate"},
	// The sign-in to an AI provider (SDD-016 section 12) is made by a person in the browser: no tool, no command.
	{method: "ProviderSignInBegin", route: "POST /providers/signin", httpOnly: true},
	{method: "ProviderSignInComplete", route: "POST /providers/signin/complete", httpOnly: true},
	{method: "ProviderSignInList", route: "GET /providers/sign-ins", httpOnly: true},
	// The library (SDD-018): one MCP tool, library, serves the lists, reads, writes, searches, renders and
	// lints. Removing a note, importing and exporting skills read and write files by path (no tool), and
	// marking a skill as read is for a person at the browser (HTTP only).
	{method: "MemoryList", tool: "library", command: "memory:list", route: "GET /library/memory"},
	{method: "MemoryGet", tool: "library", command: "memory:show", route: "GET /library/memory/{}"},
	{method: "MemoryWrite", tool: "library", command: "memory:write", route: "POST /library/memory"},
	{method: "MemoryRemove", command: "memory:remove", route: "DELETE /library/memory/{}"},
	{method: "SkillList", tool: "library", command: "skill:list", route: "GET /library/skills"},
	{method: "SkillGet", tool: "library", command: "skill:show", route: "GET /library/skills/{}"},
	{method: "SkillWrite", tool: "library", command: "skill:write", route: "PUT /library/skills/{}"},
	{method: "SkillImport", command: "skill:import", route: "POST /library/skills/import"},
	{method: "SkillExport", command: "skill:export", route: "POST /library/skills/export"},
	{method: "SkillMarkReviewed", route: "POST /library/skills/{}/review", httpOnly: true},
	{method: "SkillLint", tool: "library", command: "skill:lint", route: "GET /library/skills/{}/lint"},
	{method: "PromptList", tool: "library", command: "prompt:list", route: "GET /library/prompts"},
	{method: "PromptGet", tool: "library", command: "prompt:show", route: "GET /library/prompts/{}"},
	{method: "PromptWrite", tool: "library", command: "prompt:write", route: "PUT /library/prompts/{}"},
	{method: "PromptRender", tool: "library", command: "prompt:render", route: "POST /library/prompts/{}/render"},
	{method: "LibrarySearch", tool: "library", command: "library:search", route: "GET /library/search"},
	{method: "LibraryReindex", command: "library:reindex", route: "POST /library/reindex"},
	// The hosted agent chat (SDD-017 section 10, SDD-003 exception E-7): no MCP tool, a hosted agent has no use
	// for the chat of another. The reads have a command; the profiles and the five operations that drive a session
	// are for a person in the browser (HTTP only).
	{method: "AgentProfileList", command: "agent:profiles", route: "GET /agents/profiles"},
	{method: "AgentProfileSet", route: "PUT /agents/profiles/{}", httpOnly: true},
	{method: "AgentProfileRemove", route: "DELETE /agents/profiles/{}", httpOnly: true},
	{method: "ChatSessionStart", route: "POST /projects/{}/chat/sessions", httpOnly: true},
	{method: "ChatSend", route: "POST /chat/sessions/{}/messages", httpOnly: true},
	{method: "ChatCancel", route: "POST /chat/sessions/{}/cancel", httpOnly: true},
	{method: "ChatAnswerPermission", route: "POST /chat/sessions/{}/permissions/{}", httpOnly: true},
	{method: "ChatSessionDelete", route: "DELETE /chat/sessions/{}", httpOnly: true},
	{method: "ChatSessionList", command: "chat:sessions", route: "GET /projects/{}/chat/sessions"},
	{method: "ChatSessionGet", command: "chat:session", route: "GET /chat/sessions/{}"},
	{method: "ChatTranscriptGet", command: "chat:transcript", route: "GET /chat/sessions/{}/transcript"},
	{method: "ChatActivityGet", command: "chat:activity", route: "GET /chat/sessions/{}/activity"},
	{method: "InboxList", command: "inbox:list", route: "GET /inbox"},
	// The stream of the inbox is not a Service operation (SDD-015 section 4.1).
	{route: "GET /inbox/events", httpOnly: true, noMethod: true},
	// The stream of a session is not a Service operation (SDD-017 section 8).
	{route: "GET /chat/sessions/{}/events", httpOnly: true, noMethod: true},
}

// notOperations are Service methods that are not operations an agent calls
// (SDD-003 section 7.1, exception E-2).
var notOperations = map[string]bool{"OpenFile": true, "PlanWindow": true}

var braces = regexp.MustCompile(`\{[^}]*\}`)

func TestParityTableCoversTheService(t *testing.T) {
	t.Parallel()

	known := map[string]bool{}
	for _, r := range parity {
		known[r.method] = true
	}

	svc := reflect.TypeFor[service.Service]()

	for m := range svc.Methods() {
		if !known[m.Name] && !notOperations[m.Name] {
			t.Errorf(
				"Service.%s is in no row of the parity table: give it a tool, a command and a route, or an exception of SDD-003 section 7.1",
				m.Name,
			)
		}
	}

	for _, r := range parity {
		_, has := svc.MethodByName(r.method)
		if r.noMethod {
			if has {
				t.Errorf("%s is marked as no Service method but the Service has it", r.method)
			}

			continue
		}

		if has == (r.pending != "") {
			t.Errorf("%s: pending=%q but the Service method exists=%v", r.method, r.pending, has)
		}
	}
}

func TestEveryOperationIsReachableOnEverySurface(t *testing.T) {
	d := newHTTP(t).(*httpDriver)

	tools := listedTools(t)
	commands, stubs := cli.CommandNames()
	routes := httpRoutes(t, d)

	for _, r := range parity {
		if r.pending != "" {
			// A pending operation is a declared stub, never a listed tool.
			if r.tool != "" && slices.Contains(tools, r.tool) {
				t.Errorf("%s is pending (%s) but %s is already listed", r.method, r.pending, r.tool)
			}

			if !slices.Contains(stubs, r.command) {
				t.Errorf(
					"%s is pending (%s): the command %s must be a stub that names its task",
					r.method,
					r.pending,
					r.command,
				)
			}

			continue
		}

		if r.httpOnly {
			if !slices.Contains(routes, r.route) {
				t.Errorf("%s: the HTTP route %s is not served", r.method, r.route)
			}

			continue
		}

		if r.tool != "" && !slices.Contains(tools, r.tool) {
			t.Errorf("%s: the MCP tool %s is not in tools/list", r.method, r.tool)
		}

		if !slices.Contains(commands, r.command) || slices.Contains(stubs, r.command) {
			t.Errorf("%s: the CLI command %s is missing or still a stub", r.method, r.command)
		}

		if !slices.Contains(routes, r.route) {
			t.Errorf("%s: the HTTP route %s is not served", r.method, r.route)
		}
	}

	for _, name := range tools {
		if !slices.ContainsFunc(parity, func(r row) bool { return r.tool == name }) {
			t.Errorf("the tool %s is in no row of the parity table", name)
		}
	}
}

func listedTools(t *testing.T) []string {
	t.Helper()

	d := newMCP(t).(*mcpDriver)

	list, err := d.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	names := make([]string, 0, len(list.Tools))

	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}

	return names
}

// httpRoutes are the "METHOD /path" pairs of the OpenAPI document of the server,
// without the base path and with every parameter as {}.
func httpRoutes(t *testing.T, d *httpDriver) []string {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, d.url+"/openapi.json", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Authorization", "Bearer "+d.token)

	res, err := d.send(req)
	if err != nil {
		t.Fatal(err)
	}

	defer res.Body.Close()

	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}

	if res.StatusCode != http.StatusOK {
		t.Fatalf("openapi: %d %.200s", res.StatusCode, raw)
	}

	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}

	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("openapi: %v", err)
	}

	var routes []string

	for path, ops := range doc.Paths {
		path = braces.ReplaceAllString(strings.TrimPrefix(path, "/api/v1"), "{}")

		for method := range ops {
			routes = append(routes, strings.ToUpper(method)+" "+path)
		}
	}

	return routes
}

// TestDriversCoverTheOperationsOfTheScenarios fails when a scenario names an
// operation that a driver cannot encode.
// TestDriversCoverService fails when an operation of the parity table has no
// encoding in a driver that its row says reaches it: the Service table always, the
// MCP tool table when the row has a tool, the CLI table when it has a command.
// Operations without a Service method (the event stream) and the exceptions E-1
// (no tool) are the only ones left out.
func TestDriversCoverService(t *testing.T) {
	t.Parallel()

	for _, r := range parity {
		// An operation only the HTTP route reaches (RF-131) has nothing to encode.
		if r.noMethod || r.httpOnly {
			continue
		}

		s := step{Call: r.method, Args: []byte(`{}`)}

		if !coversService(t, s) {
			t.Errorf("%s has no mapping in callService", r.method)
		}

		if _, _, err := toolCall(s); (err == nil) != (r.tool != "") {
			t.Errorf("%s: the tool %q and the MCP mapping disagree: %v", r.method, r.tool, err)
		}

		if _, _, _, err := command2argv(s); err != nil {
			t.Errorf("%s: no CLI mapping: %v", r.method, err)
		}
	}
}

// coversService reports whether callService knows the operation: an operation it
// does not know returns the "no mapping" error, one it does know calls the nil
// Service and panics.
func coversService(t *testing.T, s step) (known bool) {
	t.Helper()

	defer func() {
		if recover() != nil {
			known = true
		}
	}()

	_, err := callService(context.Background(), nil, s)

	return err == nil || !strings.Contains(err.Error(), "no mapping")
}

func TestDriversCoverTheOperationsOfTheScenarios(t *testing.T) {
	t.Parallel()

	steps, _ := loadScenario(t, "prototype")

	for _, s := range steps {
		if _, _, err := toolCall(s); err != nil {
			t.Errorf("mcp: %v", err)
		}

		if _, _, _, err := command2argv(s); err != nil {
			t.Errorf("cli: %v", err)
		}
	}
}

// TestBudgetsOfTheSurfacesArePrinted measures NFR-020 on the tools/list the
// client receives and prints it; the 200-item view of NFR-021 is measured in
// web/app/mcp (TestConciseViewOfAnItemHeavyProjectFitsTwoPages) and the reads of
// the scenario are printed here, so that a run shows the sizes.
func TestBudgetsOfTheSurfacesArePrinted(t *testing.T) {
	d := newMCP(t).(*mcpDriver)

	list, err := d.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	raw := encode(t, list)

	t.Logf(
		"NFR-020: tools/list is %d bytes, about %d tokens (limit %d bytes)",
		len(raw),
		len(raw)*10/32,
		mcp.MaxToolListBytes,
	)

	if len(raw) > mcp.MaxToolListBytes {
		t.Errorf("tools/list is %d bytes, over the %d of NFR-020 (SDD-003 section 4.1)", len(raw), mcp.MaxToolListBytes)
	}

	steps, fixtures := loadScenario(t, "prototype")

	for i, s := range steps {
		s = withFixtures(t, d, s, fixtures)

		_, text, fail := d.do(t, s)

		if fail != nil || s.Call != "ProjectGet" {
			continue
		}

		t.Logf("NFR-021: step %d project_get concise is %d characters, about %d tokens (limit 4000 a page)",
			i, len(text), len(text)/3)

		if len(text)/3 > 4000 {
			t.Errorf("project_get concise is about %d tokens", len(text)/3)
		}
	}
}
