// Package httpapi is the HTTP adapter of service.Service (ADR-0017): one typed
// handler per Prototype operation of SDD-000 section 1, the error envelope, the
// local-mode trust checks of SDD-007 section 3 and the OpenAPI document. A
// handler parses its input, calls one Service method and formats the result;
// it holds no rule about timelines (ADR-0008).
package httpapi

import (
	"net/http"

	"github.com/AlexGalhardo/stuarty/core/recording"
	"github.com/AlexGalhardo/stuarty/service"
)

// BasePath is where the API lives (SDD-003 section 6.1).
const BasePath = "/api/v1"

// Endpoint is one row of the route and scope table (SDD-003 section 6.3, SDD-007
// section 5.2). The table is data: a route that has no row is not registered,
// and a test fails for a router route or a Service method without one.
type Endpoint struct {
	ID     string // the operation id and the route name
	Method string
	Path   string // under BasePath, except Root
	Root   bool   // Path is relative to the origin, not to BasePath
	Scope  string // "" for the routes that carry no scope (handshake, launch)
	// AlsoScope is a second scope that gets past the route; the Service decides
	// whether it is enough (JobCancel with media, SDD-007 section 5.2).
	AlsoScope string
	Service   string // the Service method that answers it, "" when it is not a service operation
	Status    int
	Summary   string
	// Uncounted marks a route the rate limiters never count: the event stream and
	// the byte-serving routes that the editor calls many times a second (SDD-007
	// section 4.4).
	Uncounted bool
	// MaxInFlight caps the calls of one caller that run at once on a route that is
	// Uncounted but does work on a cache miss (ViewFrame renders a frame).
	MaxInFlight int
	// MaxBody replaces the body limit of the router for this route, in bytes: a route that takes a file or a
	// chunk of one raises it (the recording upload, SDD-025 section 18.3). Zero keeps the router's limit.
	MaxBody int64
}

// FullPath is the path a client requests.
func (e Endpoint) FullPath() string {
	if e.Root {
		return e.Path
	}

	return BasePath + e.Path
}

// Endpoints is every route of the first service (SDD-000 section 1),
// plus the trash and restore routes whose Service methods already exist.
var Endpoints = []Endpoint{
	{
		ID:      "projects.list",
		Method:  http.MethodGet,
		Path:    "/projects",
		Scope:   service.ScopeRead,
		Service: "ProjectList",
		Status:  200,
		Summary: "List projects",
	},
	{
		ID:      "projects.create",
		Method:  http.MethodPost,
		Path:    "/projects",
		Scope:   service.ScopeEdit,
		Service: "ProjectCreate",
		Status:  201,
		Summary: "Create a project",
	},
	{
		ID: "projects.update", Method: http.MethodPatch, Path: "/projects/{id}",
		Scope: service.ScopeEdit, Service: "ProjectUpdate", Status: 200,
		Summary: "Change the name, the description or the goal of a project",
	},
	{
		ID:      "projects.get",
		Method:  http.MethodGet,
		Path:    "/projects/{id}",
		Scope:   service.ScopeRead,
		Service: "ProjectGet",
		Status:  200,
		Summary: "Read a project",
	},
	{
		ID:      "standalone.videos.list",
		Method:  http.MethodGet,
		Path:    "/standalone/videos",
		Scope:   service.ScopeRead,
		Service: "StandaloneVideoList",
		Status:  200,
		Summary: "List standalone video editor sessions",
	},
	{
		ID:      "standalone.videos.create",
		Method:  http.MethodPost,
		Path:    "/standalone/videos",
		Scope:   service.ScopeEdit,
		Service: "StandaloneVideoCreate",
		Status:  201,
		Summary: "Create a standalone video editor session from a preset, path or library asset",
	},
	{
		ID:      "standalone.videos.upload",
		Method:  http.MethodPost,
		Path:    "/standalone/videos/upload",
		Scope:   service.ScopeEdit,
		Service: "StandaloneVideoUpload",
		Status:  201,
		Summary: "Upload a video file and open a standalone video editor session",
	},
	{
		ID:      "standalone.videos.promote",
		Method:  http.MethodPost,
		Path:    "/standalone/videos/{id}/promote",
		Scope:   service.ScopeEdit,
		Service: "StandalonePromote",
		Status:  200,
		Summary: "Promote a standalone video session into a full production project",
	},
	{
		ID:      "projects.bundle.export",
		Method:  http.MethodPost,
		Path:    "/projects/{id}/bundle",
		Scope:   service.ScopeRender,
		Service: "ProjectBundleExport",
		Status:  202,
		Summary: "Export a project as a .vvbundle",
	},
	{
		ID:        "projects.bundle.import",
		Method:    http.MethodPost,
		Path:      "/projects/import",
		Scope:     service.ScopeEdit,
		AlsoScope: service.ScopeMedia,
		Service:   "ProjectBundleImport",
		Status:    201,
		Summary:   "Import a .vvbundle as a project",
	},
	{
		ID: "projects.otio.export", Method: http.MethodGet, Path: "/projects/{id}/otio", Scope: service.ScopeRead,
		Service: "ProjectOtioExport", Status: 200, Summary: "Export a project as OpenTimelineIO",
	},
	{
		ID: "projects.otio.import", Method: http.MethodPost, Path: "/projects/{id}/otio", Scope: service.ScopeEdit,
		Service: "ProjectOtioImport", Status: 200, Summary: "Import an OpenTimelineIO file into a project",
	},
	{
		ID: "projects.describe", Method: http.MethodGet, Path: "/projects/{id}/describe", Scope: service.ScopeRead,
		Service: "ProjectDescribe", Status: 200, Summary: "Describe a project as text: brief, items and state",
	},
	{
		ID: "projects.duplicate", Method: http.MethodPost, Path: "/projects/{id}/duplicate", Scope: service.ScopeEdit,
		Service: "ProjectDuplicate", Status: 201, Summary: "Duplicate a project",
	},
	{
		ID: "projects.items.add", Method: http.MethodPost, Path: "/projects/{id}/items", Scope: service.ScopeEdit,
		Service: "ProjectItemAdd", Status: 201, Summary: "Add an item (text, timeline or output) to a project",
	},
	{
		ID: "projects.items.move", Method: http.MethodPost, Path: "/projects/{id}/items/{item_id}/move",
		Scope: service.ScopeEdit, Service: "ProjectItemMove", Status: 200, Summary: "Move an item of a project",
	},
	{
		ID: "projects.items.rename", Method: http.MethodPost, Path: "/projects/{id}/items/{item_id}/rename",
		Scope: service.ScopeEdit, Service: "ProjectItemRename", Status: 200, Summary: "Rename an item of a project",
	},
	{
		ID: "projects.items.trash", Method: http.MethodPost, Path: "/projects/{id}/items/{item_id}/trash",
		Scope: service.ScopeEdit, Service: "ProjectItemTrash", Status: 200, Summary: "Move an item to the trash",
	},
	{
		ID: "projects.items.restore", Method: http.MethodPost, Path: "/projects/{id}/items/{item_id}/restore",
		Scope: service.ScopeEdit, Service: "ProjectItemRestore", Status: 200, Summary: "Restore an item from the trash",
	},
	{
		ID: "projects.steps.skip", Method: http.MethodPost, Path: "/projects/{id}/steps/{step}/skip",
		Scope: service.ScopeEdit, Service: "ProjectStepSkip", Status: 200,
		Summary: "Skip an optional step of the workflow of a project, or restore it",
	},
	{
		ID: "projects.brief.get", Method: http.MethodGet, Path: "/projects/{id}/brief", Scope: service.ScopeRead,
		Service: "BriefGet", Status: 200, Summary: "Read the brief of a project",
	},
	{
		ID: "projects.brief.set", Method: http.MethodPut, Path: "/projects/{id}/brief", Scope: service.ScopeEdit,
		Service: "BriefSet", Status: 200, Summary: "Write the brief of a project",
	},
	{
		ID: "briefing.questions", Method: http.MethodGet, Path: "/briefing/questions", Scope: service.ScopeRead,
		Service: "BriefingQuestions", Status: 200, Summary: "The questions of the guided briefing",
	},
	{
		ID: "projects.briefing.answer", Method: http.MethodPut, Path: "/projects/{id}/briefing",
		Scope: service.ScopeEdit, Service: "BriefingAnswer", Status: 200,
		Summary: "Answer the briefing: the answers become the brief of the project",
	},
	{
		ID: "projects.trash", Method: http.MethodPost, Path: "/projects/{id}/trash", Scope: service.ScopeEdit,
		Service: "ProjectTrash", Status: 200, Summary: "Move a project to the trash",
	},
	{
		ID: "projects.restore", Method: http.MethodPost, Path: "/projects/{id}/restore", Scope: service.ScopeEdit,
		Service: "ProjectRestore", Status: 200, Summary: "Restore a project from the trash",
	},
	{
		ID: "projects.edit", Method: http.MethodPost, Path: "/projects/{id}/edit", Scope: service.ScopeEdit,
		Service: "Edit", Status: 200, Summary: "Apply a batch of operations (lint_scope fast)",
	},
	{
		ID:      "commands.list",
		Method:  http.MethodGet,
		Path:    "/commands",
		Scope:   service.ScopeRead,
		Service: "CommandHelp",
		Status:  200,
		Summary: "List the commands",
	},
	{
		ID: "commands.get", Method: http.MethodGet, Path: "/commands/{name}", Scope: service.ScopeRead,
		Service: "CommandHelp", Status: 200, Summary: "Explain one command",
	},
	{
		ID: "projects.history", Method: http.MethodGet, Path: "/projects/{id}/history", Scope: service.ScopeRead,
		Service: "HistoryList", Status: 200, Summary: "List the history of a project",
	},
	{
		ID: "projects.undo", Method: http.MethodPost, Path: "/projects/{id}/undo", Scope: service.ScopeEdit,
		Service: "Undo", Status: 200, Summary: "Undo the caller's latest step",
	},
	{
		ID: "projects.redo", Method: http.MethodPost, Path: "/projects/{id}/redo", Scope: service.ScopeEdit,
		Service: "Redo", Status: 200, Summary: "Redo the caller's latest undone step",
	},
	{
		ID: "projects.revert", Method: http.MethodPost, Path: "/projects/{id}/revert", Scope: service.ScopeEdit,
		Service: "HistoryRevert", Status: 200, Summary: "Go back to an earlier revision as a new step",
	},
	{
		ID: "projects.diff", Method: http.MethodGet, Path: "/projects/{id}/diff", Scope: service.ScopeRead,
		Service: "HistoryDiff", Status: 200, Summary: "List what changed between two revisions",
	},
	{
		ID: "projects.checkpoints.list", Method: http.MethodGet, Path: "/projects/{id}/checkpoints",
		Scope: service.ScopeRead, Service: "CheckpointList", Status: 200, Summary: "List the checkpoints of a project",
	},
	{
		ID: "projects.checkpoints.create", Method: http.MethodPost, Path: "/projects/{id}/checkpoints",
		Scope: service.ScopeEdit, Service: "CheckpointCreate", Status: 201, Summary: "Name a revision",
	},
	{
		ID: "projects.checkpoints.rename", Method: http.MethodPatch, Path: "/projects/{id}/checkpoints/{name}",
		Scope: service.ScopeEdit, Service: "CheckpointRename", Status: 200, Summary: "Rename a checkpoint",
	},
	{
		ID:      "projects.checkpoints.remove",
		Method:  http.MethodDelete,
		Path:    "/projects/{id}/checkpoints/{name}",
		Scope:   service.ScopeEdit,
		Service: "CheckpointRemove",
		Status:  200,
		Summary: "Remove a checkpoint, never a revision",
	},
	{
		ID: "projects.lint", Method: http.MethodGet, Path: "/projects/{id}/lint", Scope: service.ScopeRead,
		Service: "Lint", Status: 200, Summary: "Lint a project with every rule",
	},

	{
		ID: "media.import", Method: http.MethodPost, Path: "/projects/{id}/media", Scope: service.ScopeMedia,
		Service: "MediaImport", Status: 202, Summary: "Import media files",
	},
	{
		ID: "media.list", Method: http.MethodGet, Path: "/projects/{id}/media", Scope: service.ScopeRead,
		Service: "MediaList", Status: 200, Summary: "List the assets of a project",
	},
	{
		ID: "media.inspect", Method: http.MethodGet, Path: "/projects/{id}/media/{asset_id}", Scope: service.ScopeRead,
		Service: "MediaInspect", Status: 200, Summary: "Inspect an asset",
	},
	{
		ID: "media.trash", Method: http.MethodPost, Path: "/projects/{id}/media/{asset_id}/trash",
		Scope: service.ScopeMedia, Service: "MediaTrash", Status: 200, Summary: "Move an asset to the trash",
	},
	{
		ID: "media.restore", Method: http.MethodPost, Path: "/projects/{id}/media/{asset_id}/restore",
		Scope: service.ScopeMedia, Service: "MediaRestore", Status: 200, Summary: "Restore an asset from the trash",
	},
	{
		ID: "jobs.start", Method: http.MethodPost, Path: "/projects/{id}/jobs", Scope: service.ScopeRender,
		AlsoScope: service.ScopeMedia, Service: "JobStart", Status: 202, Summary: "Start a job",
	},
	{
		ID: "jobs.list", Method: http.MethodGet, Path: "/projects/{id}/jobs", Scope: service.ScopeRead,
		Service: "JobList", Status: 200, Summary: "List the jobs of a project",
	},
	{
		ID: "jobs.get", Method: http.MethodGet, Path: "/jobs/{job_id}", Scope: service.ScopeRead,
		Service: "JobGet", Status: 200, Summary: "Read a job",
	},
	{
		ID: "jobs.cancel", Method: http.MethodPost, Path: "/jobs/{job_id}/cancel", Scope: service.ScopeRender,
		AlsoScope: service.ScopeMedia, Service: "JobCancel", Status: 200, Summary: "Cancel a job",
	},
	{
		ID: "export.presets", Method: http.MethodGet, Path: "/export-presets", Scope: service.ScopeRead,
		Service: "ExportPresetList", Status: 200, Summary: "List the export presets of the platforms",
	},
	{
		ID: "export.check", Method: http.MethodGet, Path: "/projects/{id}/export-check", Scope: service.ScopeRead,
		Service: "ExportCheck", Status: 200, Summary: "Check a project against an export preset",
	},
	{
		ID: "audio.measure", Method: http.MethodGet, Path: "/projects/{id}/audio-measure", Scope: service.ScopeRead,
		Service: "AudioMeasure", Status: 200, Summary: "Measure the sound with and without the audio processors",
	},
	{
		ID:      "export.batch",
		Method:  http.MethodPost,
		Path:    "/projects/{id}/export-batches",
		Scope:   service.ScopeRender,
		Service: "ExportBatch",
		Status:  202,
		Summary: "Export a project several times, one after the other",
	},
	{
		ID: "templates.list", Method: http.MethodGet, Path: "/templates", Scope: service.ScopeRead,
		Service: "TemplateList", Status: 200, Summary: "List the templates",
	},
	{
		ID: "templates.save", Method: http.MethodPost, Path: "/templates", Scope: service.ScopeEdit,
		Service: "TemplateSave", Status: 201, Summary: "Save a project as a template",
	},
	{
		ID:      "templates.instantiate",
		Method:  http.MethodPost,
		Path:    "/templates/{template_id}/instantiate",
		Scope:   service.ScopeEdit,
		Service: "TemplateInstantiate",
		Status:  201,
		Summary: "Make a project from a template",
	},
	{
		ID: "templates.import", Method: http.MethodPost, Path: "/templates/import", Scope: service.ScopeEdit,
		Service: "TemplateImport", Status: 201, Summary: "Import a template file",
	},
	{
		ID: "templates.export", Method: http.MethodPost, Path: "/templates/{template_id}/export",
		Scope: service.ScopeRead, Service: "TemplateExport", Status: 200, Summary: "Write the file of a template",
	},
	{
		ID: "templates.file", Method: http.MethodGet, Path: "/templates/{template_id}/file", Scope: service.ScopeRead,
		Service: "OpenFile", Status: 200, Summary: "Download the file of a template",
	},
	{
		ID: "trash.empty", Method: http.MethodPost, Path: "/trash/empty", Scope: service.ScopeAdmin,
		Service: "TrashEmpty", Status: 200,
		Summary: "Empty the trash for good (a browser session or an admin key only; the local token gets 403)",
	},
	{
		ID: "system.tools.install", Method: http.MethodPost, Path: "/system/tools/install", Scope: service.ScopeAdmin,
		Service: "ToolsInstall", Status: 202,
		Summary: "Install the transcription helper (a browser session or an admin key only; the local token gets 403)",
	},
	{
		ID: "system.tools", Method: http.MethodGet, Path: "/system/tools", Scope: service.ScopeRead,
		Service: "ToolsStatus", Status: 200, Summary: "List the installed helpers and the install progress",
	},
	{
		ID: "projects.frame", Method: http.MethodGet, Path: "/projects/{id}/frame", Scope: service.ScopeRead,
		Service: "ViewFrame", Uncounted: true, MaxInFlight: 2, Status: 200, Summary: "Render one frame",
	},
	{
		ID: "projects.sheet", Method: http.MethodGet, Path: "/projects/{id}/sheet", Scope: service.ScopeRead,
		Service: "ViewSheet", Status: 200, Summary: "Render a contact sheet",
	},
	{
		ID:      "projects.motion.brief",
		Method:  http.MethodGet,
		Path:    "/projects/{id}/motion/brief",
		Scope:   service.ScopeRead,
		Service: "MotionBrief",
		Status:  200,
		Summary: "What a render by an external motion engine must fit: size, rate, length, safe area, brand kit, captions and reference frames",
	},
	{
		ID:      "projects.motion.check",
		Method:  http.MethodGet,
		Path:    "/projects/{id}/motion/check",
		Scope:   service.ScopeRead,
		Service: "MotionCheck",
		Status:  200,
		Summary: "Check a rendered asset against the brief: each mismatch of size, rate, length or alpha with the value expected",
	},
	{
		ID:      "projects.motion.replace",
		Method:  http.MethodPost,
		Path:    "/projects/{id}/motion/replace",
		Scope:   service.ScopeEdit,
		Service: "MotionReplace",
		Status:  200,
		Summary: "Replace, in one undoable batch, every clip that reads an earlier render of an animation with a new render of it",
	},
	{
		ID:      "projects.snap_points",
		Method:  http.MethodGet,
		Path:    "/projects/{id}/snap-points",
		Scope:   service.ScopeRead,
		Service: "SnapPoints",
		Status:  200,
		Summary: "Read the snap points and trim limits",
	},
	{
		ID:      "projects.transcript",
		Method:  http.MethodGet,
		Path:    "/projects/{id}/transcript",
		Scope:   service.ScopeRead,
		Service: "TranscriptView",
		Status:  200,
		Summary: "Read the words of an asset with the timeline range of each",
	},
	{
		ID:      "projects.transcript_fillers",
		Method:  http.MethodGet,
		Path:    "/projects/{id}/transcript/fillers",
		Scope:   service.ScopeRead,
		Service: "TranscriptDetectFillers",
		Status:  200,
		Summary: "Find the filler words and repetitions of an asset, and change nothing",
	},
	{
		ID:      "projects.cuts",
		Method:  http.MethodGet,
		Path:    "/projects/{id}/cuts",
		Scope:   service.ScopeEdit,
		Service: "CutsPropose",
		Status:  200,
		Summary: "Propose vertical cuts of an asset from its transcript and face track, and change nothing",
	},
	{
		ID: "system.get", Method: http.MethodGet, Path: "/system", Scope: service.ScopeRead,
		Service: "Doctor", Status: 200, Summary: "Read the diagnostic report",
	},
	{
		ID:      "assets.list",
		Method:  http.MethodGet,
		Path:    "/assets",
		Scope:   service.ScopeRead,
		Service: "AssetList",
		Status:  200,
		Summary: "List the files of the library by content hash, with origin, tags and reuse",
	},
	{
		ID:      "assets.get",
		Method:  http.MethodGet,
		Path:    "/assets/{hash}",
		Scope:   service.ScopeRead,
		Service: "AssetGet",
		Status:  200,
		Summary: "Read one file of the library with its origin and the projects that use it",
	},
	{
		ID: "assets.uses", Method: http.MethodGet, Path: "/assets/{hash}/uses", Scope: service.ScopeRead,
		Service: "AssetUses", Status: 200, Summary: "List the projects that use a file of the library",
	},
	{
		ID:      "assets.set",
		Method:  http.MethodPut,
		Path:    "/assets/{hash}",
		Scope:   service.ScopeMedia,
		Service: "AssetSetInfo",
		Status:  200,
		Summary: "Set the description, the rights note and the reuse mark of a file",
	},
	{
		ID: "assets.tag", Method: http.MethodPost, Path: "/assets/{hash}/tags", Scope: service.ScopeMedia,
		Service: "AssetTag", Status: 200, Summary: "Add and remove the tags of a file",
	},
	{
		ID: "assets.rename", Method: http.MethodPost, Path: "/assets/{hash}/rename", Scope: service.ScopeMedia,
		Service: "AssetRename", Status: 200, Summary: "Rename a file of the library; the stored file keeps its hash",
	},
	{
		ID: "assets.import", Method: http.MethodPost, Path: "/assets/import", Scope: service.ScopeMedia,
		Service: "AssetImport", Status: 200,
		Summary: "Bring files into the library by path, with no project, or keep files a project holds",
	},
	{
		ID: "assets.upload", Method: http.MethodPost, Path: "/assets/upload", Scope: service.ScopeMedia,
		Service: "AssetUpload", Status: 200,
		Summary: "Upload a file into the library with no project, or into a project",
	},
	{
		ID: "assets.unlink", Method: http.MethodPost, Path: "/assets/{hash}/unlink", Scope: service.ScopeMedia,
		Service: "AssetUnlink", Status: 200,
		Summary: "Take a file out of one project, or out of the library when no project is named",
	},
	{
		ID: "assets.thumbnail", Method: http.MethodGet, Path: "/assets/{hash}/thumbnail", Service: "OpenFile",
		Scope: service.ScopeRead, Uncounted: true, Status: 200,
		Summary: "Download the thumbnail of a file of the library, by its hash",
	},
	{
		ID: "assets.proxy", Method: http.MethodGet, Path: "/assets/{hash}/proxy", Service: "OpenFile",
		Scope: service.ScopeRead, Uncounted: true, Status: 200,
		Summary: "Download the proxy of a file of the library, by its hash",
	},
	{
		ID: "assets.peaks", Method: http.MethodGet, Path: "/assets/{hash}/peaks", Service: "OpenFile",
		Scope: service.ScopeRead, Uncounted: true, Status: 200,
		Summary: "Download the audio peaks of a file of the library, by its hash",
	},
	{
		ID:      "assets.reveal",
		Method:  http.MethodPost,
		Path:    "/assets/{hash}/reveal",
		Scope:   service.ScopeRead,
		Service: "AssetReveal",
		Status:  200,
		Summary: "The checked path of the stored file, for a person in local mode; there is no such route in network mode",
	},
	{
		ID: "fonts.list", Method: http.MethodGet, Path: "/fonts", Scope: service.ScopeRead,
		Service: "FontList", Status: 200, Summary: "List the bundled font families and weights",
	},
	{
		ID: "fonts.import", Method: http.MethodPost, Path: "/fonts", Scope: service.ScopeMedia,
		Service: "FontImport", Status: 201, Summary: "Import a font file into the font store",
	},
	{
		ID: "brand.get", Method: http.MethodGet, Path: "/brand-kit", Scope: service.ScopeRead,
		Service: "BrandKitGet", Status: 200, Summary: "Read the brand kit",
	},
	{
		ID: "brand.set", Method: http.MethodPut, Path: "/brand-kit", Scope: service.ScopeEdit,
		Service: "BrandKitSet", Status: 200, Summary: "Replace the brand kit",
	},
	{
		ID: "connections.list", Method: http.MethodGet, Path: "/connections", Scope: service.ScopeRead,
		Service: "ConnectionList", Status: 200, Summary: "List the destinations the user connected (never a secret)",
	},
	{
		ID: "connections.get", Method: http.MethodGet, Path: "/connections/{id}", Scope: service.ScopeRead,
		Service: "ConnectionGet", Status: 200, Summary: "Read one connection (never a secret)",
	},
	{
		ID: "connections.create", Method: http.MethodPost, Path: "/connections", Scope: service.ScopeAdmin,
		Service: "ConnectionCreate", Status: 201, Summary: "Connect a destination; the secret goes into the vault",
	},
	{
		ID: "connections.remove", Method: http.MethodDelete, Path: "/connections/{id}", Scope: service.ScopeAdmin,
		Service: "ConnectionRemove", Status: 200, Summary: "Remove a connection and its credential",
	},
	{
		ID: "connections.test", Method: http.MethodPost, Path: "/connections/{id}/test", Scope: service.ScopeAdmin,
		Service: "ConnectionTest", Status: 200, Summary: "Make one request through a connection",
	},
	{
		ID:      "webhooks.events",
		Method:  http.MethodGet,
		Path:    "/webhook-events",
		Scope:   service.ScopeRead,
		Service: "WebhookEventList",
		Status:  200,
		Summary: "List the events a webhook may choose, each with what it carries",
	},
	{
		ID: "webhooks.list", Method: http.MethodGet, Path: "/webhooks", Scope: service.ScopeAdmin,
		Service: "WebhookList", Status: 200, Summary: "List the outbound webhooks (never a secret)",
	},
	{
		ID: "webhooks.get", Method: http.MethodGet, Path: "/webhooks/{id}", Scope: service.ScopeAdmin,
		Service: "WebhookGet", Status: 200, Summary: "Read one webhook (never a secret)",
	},
	{
		ID: "webhooks.create", Method: http.MethodPost, Path: "/webhooks", Scope: service.ScopeAdmin,
		Service: "WebhookCreate", Status: 201,
		Summary: "Register a webhook; the signing secret is in this answer once and in no other",
	},
	{
		ID:      "webhooks.update",
		Method:  http.MethodPatch,
		Path:    "/webhooks/{id}",
		Scope:   service.ScopeAdmin,
		Service: "WebhookUpdate",
		Status:  200,
		Summary: "Change the name, the address, the events or the state of a webhook",
	},
	{
		ID: "webhooks.remove", Method: http.MethodDelete, Path: "/webhooks/{id}", Scope: service.ScopeAdmin,
		Service: "WebhookRemove", Status: 200, Summary: "Remove a webhook, its deliveries and its secret",
	},
	{
		ID: "webhooks.rotate", Method: http.MethodPost, Path: "/webhooks/{id}/rotate-secret", Scope: service.ScopeAdmin,
		Service: "WebhookRotateSecret", Status: 200, Summary: "Make a new signing secret; it is in this answer once",
	},
	{
		ID: "webhooks.test", Method: http.MethodPost, Path: "/webhooks/{id}/test", Scope: service.ScopeAdmin,
		Service: "WebhookTest", Status: 200, Summary: "Send a webhook.test event now, one attempt",
	},
	{
		ID: "webhooks.deliveries", Method: http.MethodGet, Path: "/webhooks/{id}/deliveries", Scope: service.ScopeAdmin,
		Service: "WebhookDeliveryList", Status: 200, Summary: "List the deliveries of a webhook with their attempts",
	},
	{
		ID: "webhooks.redeliver", Method: http.MethodPost, Path: "/webhooks/{id}/deliveries/{delivery_id}/redeliver",
		Scope: service.ScopeAdmin, Service: "WebhookRedeliver", Status: 200,
		Summary: "Send the stored body of a delivery again, with a fresh signature",
	},
	{
		ID: "recording.sources", Method: http.MethodGet, Path: "/recording/sources", Scope: service.ScopeRead,
		Service: "RecordingSources", Status: 200, Summary: "List the displays and windows that can be captured",
	},
	{
		ID:      "recordings.start",
		Method:  http.MethodPost,
		Path:    "/recordings",
		Scope:   service.ScopeMedia,
		Service: "RecordingStart",
		Status:  200,
		Summary: "Start recording a display or a window, or a recording that was prepared (a person in the browser only; the local token and keys get 403)",
	},
	{
		ID:      "recordings.prepare",
		Method:  http.MethodPost,
		Path:    "/recordings/prepare",
		Scope:   service.ScopeMedia,
		Service: "RecordingPrepare",
		Status:  200,
		Summary: "Prepare a recording: store its source, tracks, script and notes so that a person only presses record (starts nothing)",
	},
	{
		ID: "recordings.marks", Method: http.MethodPost, Path: "/recordings/{id}/marks", Scope: service.ScopeEdit,
		Service: "RecordingMark", Status: 200,
		Summary: "Mark a point or a stretch of a take as good, bad or a mistake",
	},
	{
		ID:      "recordings.proposals",
		Method:  http.MethodPost,
		Path:    "/recordings/{id}/proposals",
		Scope:   service.ScopeEdit,
		Service: "RecordingProposeCuts",
		Status:  200,
		Summary: "Propose cuts of a ready take, each with a reason; changes no timeline until a person decides",
	},
	{
		ID:      "recordings.proposals.decide",
		Method:  http.MethodPost,
		Path:    "/recordings/{id}/proposals/{proposal_id}/decide",
		Scope:   service.ScopeEdit,
		Service: "RecordingProposalDecide",
		Status:  200,
		Summary: "Accept or reject every range of a proposal (a person in the browser only); the accepted ones are one undoable batch",
	},
	{
		ID: "recordings.upload.begin", Method: http.MethodPost, Path: "/recordings/upload", Scope: service.ScopeMedia,
		Service: "RecordingUploadBegin", Status: 200,
		Summary: "Begin a recording that the browser captures and uploads (a person in the browser only)",
	},
	{
		ID:      "recordings.upload.chunk",
		Method:  http.MethodPut,
		Path:    "/recordings/{id}/upload/{track}/{index}",
		Scope:   service.ScopeMedia,
		Service: "RecordingUploadChunk",
		Status:  200,
		MaxBody: recording.MaxChunkBytes,
		Summary: "Upload one chunk of a track of a browser recording, in order, with its SHA-256 (a person in the browser only)",
	},
	{
		ID:      "recordings.upload.finish",
		Method:  http.MethodPost,
		Path:    "/recordings/{id}/finish",
		Scope:   service.ScopeMedia,
		Service: "RecordingUploadFinish",
		Status:  200,
		Summary: "Finish a browser recording: the server assembles the chunks into a file (a person in the browser only)",
	},
	{
		ID: "recordings.get", Method: http.MethodGet, Path: "/recordings/{id}", Scope: service.ScopeRead,
		Service: "RecordingGet", Status: 200, Summary: "Read one recording",
	},
	{
		ID:      "recordings.stop",
		Method:  http.MethodPost,
		Path:    "/recordings/{id}/stop",
		Scope:   service.ScopeMedia,
		Service: "RecordingStop",
		Status:  200,
		Summary: "Stop a recording and keep what was written (anyone with media)",
	},
	{
		ID:      "recordings.pause",
		Method:  http.MethodPost,
		Path:    "/recordings/{id}/pause",
		Scope:   service.ScopeMedia,
		Service: "RecordingPause",
		Status:  200,
		Summary: "Pause a recording: every source stops writing and the paused time is cut from every file (anyone with media)",
	},
	{
		ID: "recordings.resume", Method: http.MethodPost, Path: "/recordings/{id}/resume", Scope: service.ScopeMedia,
		Service: "RecordingResume", Status: 200,
		Summary: "Resume a paused recording (a person in the browser only: it restarts the capture of the screen)",
	},
	{
		ID: "recordings.events", Method: http.MethodGet, Path: "/recordings/{id}/events", Scope: service.ScopeRead,
		Service: "RecordingEvents", Status: 200,
		Summary: "Read the pointer and click events of a finished recording, in pixels of the captured source",
	},
	{
		ID: "recordings.cancel", Method: http.MethodPost, Path: "/recordings/{id}/cancel", Scope: service.ScopeMedia,
		Service: "RecordingCancel", Status: 200,
		Summary: "Discard a recording in progress; delete a finished one (a person in the browser only)",
	},
	{
		ID: "recordings.confirm", Method: http.MethodPost, Path: "/recordings/{id}/confirm", Scope: service.ScopeMedia,
		Service: "RecordingConfirm", Status: 200,
		Summary: "Add a finished recording to the project (a person in the browser only; agents can then read it)",
	},
	{
		ID:      "recordings.dismiss",
		Method:  http.MethodPost,
		Path:    "/recordings/{id}/dismiss",
		Scope:   service.ScopeMedia,
		Service: "RecordingDismiss",
		Status:  200,
		Summary: "Not now: keep a recording out of the project and out of sight of agents (a person in the browser only)",
	},
	{
		ID:      "recordings.place",
		Method:  http.MethodPost,
		Path:    "/recordings/{id}/place",
		Scope:   service.ScopeEdit,
		Service: "RecordingPlace",
		Status:  200,
		Summary: "Place a recording the person added on the timeline, as one batch",
	},
	{
		ID: "recordings.list", Method: http.MethodGet, Path: "/recordings", Scope: service.ScopeRead,
		Service: "RecordingList", Status: 200, Summary: "List recent recordings",
	},
	{
		ID: "projects.recordings", Method: http.MethodGet, Path: "/projects/{id}/recordings", Scope: service.ScopeRead,
		Service: "RecordingList", Status: 200, Summary: "List the recordings of a project",
	},
	{
		ID: "approvals.list", Method: http.MethodGet, Path: "/approvals", Scope: service.ScopeRead,
		Service: "ApprovalList", Status: 200, Summary: "List the approval queue (pending requests by default)",
	},
	{
		ID: "approvals.events", Method: http.MethodGet, Path: "/approvals/events", Scope: service.ScopeRead,
		Uncounted: true, Status: 200, Summary: "Stream the events of the approval queue",
	},
	{
		ID: "approvals.get", Method: http.MethodGet, Path: "/approvals/{id}", Scope: service.ScopeRead,
		Service: "ApprovalGet", Status: 200, Summary: "Read one approval request",
	},
	{
		ID: "approvals.decide", Method: http.MethodPost, Path: "/approvals/{id}/decide", Scope: service.ScopeRead,
		Service: "ApprovalDecide", Status: 200,
		Summary: "Approve or reject a request (a person in the browser only; the local token and keys get 403)",
	},
	{
		ID: "approval-rules.list", Method: http.MethodGet, Path: "/approval-rules", Scope: service.ScopeRead,
		Service: "ApprovalRuleList", Status: 200, Summary: "List the rules that approve without asking",
	},
	{
		ID: "approval-rules.set", Method: http.MethodPost, Path: "/approval-rules", Scope: service.ScopeAdmin,
		Service: "ApprovalRuleSet", Status: 200,
		Summary: "Create or replace a rule (a person in the browser only; the local token and keys get 403)",
	},
	{
		ID: "approval-rules.remove", Method: http.MethodDelete, Path: "/approval-rules/{id}", Scope: service.ScopeAdmin,
		Service: "ApprovalRuleRemove", Status: 200,
		Summary: "Remove a rule (a person in the browser only; the local token and keys get 403)",
	},
	{
		ID: "cost.get", Method: http.MethodGet, Path: "/cost", Scope: service.ScopeRead,
		Service: "CostSummary", Status: 200, Summary: "Read the cost ceilings and what was spent",
	},
	{
		ID: "cost.ceilings.set", Method: http.MethodPut, Path: "/cost/ceilings", Scope: service.ScopeAdmin,
		Service: "CostCeilingSet", Status: 200,
		Summary: "Set or remove a cost ceiling (a person in the browser only; the local token and keys get 403)",
	},
	{
		ID: "social.networks", Method: http.MethodGet, Path: "/social/networks", Scope: service.ScopeRead,
		Service: "SocialNetworkList", Status: 200, Summary: "List the social networks of this build and their limits",
	},
	{
		ID:      "social.connect",
		Method:  http.MethodPost,
		Path:    "/social/connect",
		Scope:   service.ScopeAdmin,
		Service: "SocialConnectBegin",
		Status:  200,
		Summary: "Start the sign-in to a network with your own developer app; answers the address of the consent screen",
	},
	{
		ID: "social.complete", Method: http.MethodPost, Path: "/social/complete", Scope: service.ScopeAdmin,
		Service: "SocialConnectComplete", Status: 200,
		Summary: "Finish the sign-in with what the network sent to the redirect address (a person in the browser only)",
	},
	{
		ID: "social.accounts", Method: http.MethodGet, Path: "/social/accounts", Scope: service.ScopeRead,
		Service: "SocialAccountList", Status: 200, Summary: "List the connected social accounts and their state",
	},
	{
		ID: "social.select", Method: http.MethodPost, Path: "/social/select", Scope: service.ScopeAdmin,
		Service: "SocialAccountSelect", Status: 200,
		Summary: "Choose the Page or Instagram account a sign-in reached (a person in the browser only)",
	},
	{
		ID: "social.price", Method: http.MethodPost, Path: "/social/price", Scope: service.ScopeAdmin,
		Service: "SocialPriceSet", Status: 200,
		Summary: "Correct the price of a post on a network that charges for one (a person in the browser only)",
	},
	{
		ID:      "publish.validate",
		Method:  http.MethodPost,
		Path:    "/publish/validate",
		Scope:   service.ScopeRead,
		Service: "PublishValidate",
		Status:  200,
		Summary: "Check a post against the limits of its network; sends nothing",
	},
	{
		ID: "publish.now", Method: http.MethodPost, Path: "/publish", Scope: service.ScopeRender,
		Service: "PublishNow", Status: 202,
		Summary: "Prepare the publication of an exported video; it waits for a person to approve it",
	},
	{
		ID: "publish.status", Method: http.MethodGet, Path: "/publish/{job_id}", Scope: service.ScopeRead,
		Service: "PublishStatus", Status: 200, Summary: "Read the state of a publication",
	},
	{
		ID:      "publications.create",
		Method:  http.MethodPost,
		Path:    "/publications",
		Scope:   service.ScopeEdit,
		Service: "PublicationCreate",
		Status:  200,
		Summary: "Plan a publication: a video for one or more accounts, each with its time; every target starts as a draft",
	},
	{
		ID: "publications.list", Method: http.MethodGet, Path: "/publications", Scope: service.ScopeRead,
		Service: "PublicationList", Status: 200,
		Summary: "List the publications of the calendar, by project, state, network or time range",
	},
	{
		ID: "publications.events", Method: http.MethodGet, Path: "/publications/events", Scope: service.ScopeRead,
		Uncounted: true, Status: 200, Summary: "Stream the changes of the publications of the calendar",
	},
	{
		ID: "publications.get", Method: http.MethodGet, Path: "/publications/{id}", Scope: service.ScopeRead,
		Service: "PublicationGet", Status: 200, Summary: "Read one publication with its targets",
	},
	{
		ID: "publications.update", Method: http.MethodPut, Path: "/publications/{id}", Scope: service.ScopeEdit,
		Service: "PublicationUpdate", Status: 200,
		Summary: "Change a publication or its targets; a post that waited for approval goes back to waiting for it",
	},
	{
		ID: "publications.schedule", Method: http.MethodPost, Path: "/publications/{id}/schedule",
		Scope: service.ScopeRender, Service: "PublicationSchedule", Status: 200,
		Summary: "Give a target its time and ask for approval; it is sent only after a person approves it",
	},
	{
		ID: "publications.send-now", Method: http.MethodPost, Path: "/publications/{id}/send-now",
		Scope: service.ScopeRender, Service: "PublicationSendNow", Status: 200,
		Summary: "Ask for approval to send a target as soon as it is approved",
	},
	{
		ID: "publications.retry", Method: http.MethodPost, Path: "/publications/{id}/retry",
		Scope: service.ScopeRender, Service: "PublicationRetry", Status: 200,
		Summary: "Ask for approval to send a failed target again",
	},
	{
		ID: "publications.cancel", Method: http.MethodPost, Path: "/publications/{id}/cancel",
		Scope: service.ScopeEdit, Service: "PublicationCancel", Status: 200,
		Summary: "Cancel a target, or every target that has not gone out",
	},
	{
		ID: "publications.duplicate", Method: http.MethodPost, Path: "/publications/{id}/duplicate",
		Scope: service.ScopeEdit, Service: "PublicationDuplicate", Status: 200,
		Summary: "Copy a publication to another day or hour as a new draft; nothing is asked for approval",
	},
	{
		ID:      "calendar.plan",
		Method:  http.MethodGet,
		Path:    "/calendar/plan",
		Scope:   service.ScopeRead,
		Service: "CalendarPlan",
		Status:  200,
		Summary: "Read a range of the calendar: its days with notes, themes and quiet marks, its slots and, when asked, its publications",
	},
	{
		ID: "calendar.export", Method: http.MethodGet, Path: "/calendar/export", Scope: service.ScopeRead,
		Service: "CalendarExport", Status: 200,
		Summary: "Download the targets of a range as an .ics file, read only, with times in UTC",
	},
	{
		ID: "calendar.days.set", Method: http.MethodPut, Path: "/calendar/days/{date}", Scope: service.ScopeEdit,
		Service: "CalendarDaySet", Status: 200,
		Summary: "Write the note and the theme of a day; an empty note and theme clear it",
	},
	{
		ID:      "calendar.quiet.set",
		Method:  http.MethodPut,
		Path:    "/calendar/quiet/{date}",
		Scope:   service.ScopeEdit,
		Service: "CalendarQuietSet",
		Status:  200,
		Summary: "Mark a day as quiet (no posts) or clear the mark (a person in the browser only; the local token and keys get 403)",
	},
	{
		ID: "calendar.slots.save", Method: http.MethodPut, Path: "/calendar/slots", Scope: service.ScopeEdit,
		Service: "CalendarSlotSave", Status: 200,
		Summary: "Create or replace a recurring slot: a weekday and a local time on a network; it sends nothing",
	},
	{
		ID: "calendar.slots.remove", Method: http.MethodDelete, Path: "/calendar/slots/{id}", Scope: service.ScopeEdit,
		Service: "CalendarSlotDelete", Status: 200, Summary: "Remove a recurring slot",
	},
	{
		ID:      "providers.list",
		Method:  http.MethodGet,
		Path:    "/providers",
		Scope:   service.ScopeRead,
		Service: "ProviderList",
		Status:  200,
		Summary: "List the AI providers, the connections of each and the price table",
	},
	{
		ID: "providers.models", Method: http.MethodGet, Path: "/connections/{id}/models", Scope: service.ScopeRead,
		Service: "ProviderModels", Status: 200, Summary: "Read the current models of a provider through its connection",
	},
	{
		ID: "providers.prices.set", Method: http.MethodPut, Path: "/providers/prices", Scope: service.ScopeAdmin,
		Service: "ProviderPriceSet", Status: 200,
		Summary: "Set or remove the price of a model (a person in the browser only; the local token and keys get 403)",
	},
	{
		ID:      "providers.signin.begin",
		Method:  http.MethodPost,
		Path:    "/providers/signin",
		Scope:   service.ScopeAdmin,
		Service: "ProviderSignInBegin",
		Status:  200,
		Summary: "Start the sign-in to an AI provider; answers the address of the consent screen (a person in the browser only)",
	},
	{
		ID:      "providers.signin.complete",
		Method:  http.MethodPost,
		Path:    "/providers/signin/complete",
		Scope:   service.ScopeAdmin,
		Service: "ProviderSignInComplete",
		Status:  200,
		Summary: "Finish the sign-in with what the provider sent to the redirect address (a person in the browser only)",
	},
	{
		ID: "providers.sign-ins", Method: http.MethodGet, Path: "/providers/sign-ins", Scope: service.ScopeRead,
		Service: "ProviderSignInList", Status: 200, Summary: "List the connections made by a sign-in and their state",
	},
	{
		ID:      "text.generate",
		Method:  http.MethodPost,
		Path:    "/text/generate",
		Scope:   service.ScopeEdit,
		Service: "TextGenerate",
		Status:  202,
		Summary: "Start a text generation with the provider of a connection; the job waits for approval and shows its estimate",
	},
	{
		ID: "texts.list", Method: http.MethodGet, Path: "/texts", Scope: service.ScopeRead, Service: "TextList",
		Status: 200, Summary: "List the texts of a project, or of every project the caller may see",
	},
	{
		ID: "texts.get", Method: http.MethodGet, Path: "/projects/{id}/texts/{item_id}", Scope: service.ScopeRead,
		Service: "TextGet", Status: 200, Summary: "Read a text, or one of its revisions",
	},
	{
		ID: "texts.create", Method: http.MethodPost, Path: "/projects/{id}/texts", Scope: service.ScopeEdit,
		Service: "TextWrite", Status: 201, Summary: "Make a script, a copy text or a caption in a project",
	},
	{
		ID: "texts.write", Method: http.MethodPut, Path: "/projects/{id}/texts/{item_id}", Scope: service.ScopeEdit,
		Service: "TextWrite", Status: 200, Summary: "Save a new revision of a text",
	},
	{
		ID: "texts.revisions", Method: http.MethodGet, Path: "/projects/{id}/texts/{item_id}/revisions",
		Scope: service.ScopeRead, Service: "TextRevisions", Status: 200,
		Summary: "List the revisions of a text, and compare two",
	},
	{
		ID: "texts.revert", Method: http.MethodPost, Path: "/projects/{id}/texts/{item_id}/revert",
		Scope: service.ScopeEdit, Service: "TextRevert", Status: 200,
		Summary: "Bring an older revision back as a new one",
	},
	{
		ID: "texts.draft", Method: http.MethodPost, Path: "/projects/{id}/texts/{item_id}/draft",
		Scope: service.ScopeEdit, Service: "TextDraft", Status: 202,
		Summary: "Ask a model for a draft of a text; the job waits for approval and shows its estimate",
	},
	{
		ID: "captions.validate", Method: http.MethodPost, Path: "/captions/validate", Scope: service.ScopeRead,
		Service: "CaptionValidate", Status: 200,
		Summary: "Measure a caption against the limits of each network",
	},
	{
		ID: "scripts.estimate", Method: http.MethodPost, Path: "/scripts/estimate", Scope: service.ScopeRead,
		Service: "ScriptEstimate", Status: 200, Summary: "Estimate how long a script takes when read aloud",
	},
	{
		ID: "texts.post", Method: http.MethodGet, Path: "/projects/{id}/texts/{item_id}/post", Scope: service.ScopeRead,
		Service: "PostCheck", Status: 200, Summary: "Check a blog post and render its sanitised HTML",
	},
	{
		ID: "posts.list", Method: http.MethodGet, Path: "/posts", Scope: service.ScopePostsRead,
		Service: "PublishedPostList", Status: 200, Summary: "List the posts published to the read API",
	},
	{
		ID: "posts.get", Method: http.MethodGet, Path: "/posts/{slug}", Scope: service.ScopePostsRead,
		Service: "PublishedPostGet", Status: 200, Summary: "Read a post published to the read API",
	},
	{
		ID: "posts.media", Method: http.MethodGet, Path: "/posts/{slug}/media/{name}", Scope: service.ScopePostsRead,
		Service: "PublishedPostMedia", Status: 200, Uncounted: true, Summary: "Download an image of a published post",
	},
	{
		ID:      "image.generate",
		Method:  http.MethodPost,
		Path:    "/image/generate",
		Scope:   service.ScopeEdit,
		Service: "ImageGenerate",
		Status:  202,
		Summary: "Start an image generation with the provider of a connection; the job waits for approval, shows its estimate and stores the images as assets with their origin",
	},
	{
		ID:      "voice.generate",
		Method:  http.MethodPost,
		Path:    "/voice/generate",
		Scope:   service.ScopeEdit,
		Service: "VoiceGenerate",
		Status:  202,
		Summary: "Start a speech generation with the provider of a connection; the job waits for approval, shows its estimate and stores the audio as an asset with its origin",
	},
	{
		ID:      "images.model_edit",
		Method:  http.MethodPost,
		Path:    "/images/{id}/model-edit",
		Scope:   service.ScopeEdit,
		Service: "ImageModelEdit",
		Status:  202,
		Summary: "Remove the background of a layer, or generate an image into the document, with the provider of a connection; the job says that the picture is sent, waits for approval, shows its estimate and puts the result in the document as one undoable step",
	},
	{
		ID:      "video.generate",
		Method:  http.MethodPost,
		Path:    "/video/generate",
		Scope:   service.ScopeEdit,
		Service: "VideoGenerate",
		Status:  202,
		Summary: "Start a video generation with the provider of a connection; the job waits for a person unless a rule the user wrote covers it, shows its estimate and stores the clip as an asset with its origin",
	},
	{
		ID: "voice.list", Method: http.MethodGet, Path: "/connections/{id}/voices", Scope: service.ScopeRead,
		Service: "VoiceList", Status: 200, Summary: "List the voices of the provider of a connection",
	},
	{
		ID: "library.memory.list", Method: http.MethodGet, Path: "/library/memory", Scope: service.ScopeRead,
		Service: "MemoryList", Status: 200, Summary: "List the memory notes",
	},
	{
		ID: "library.memory.get", Method: http.MethodGet, Path: "/library/memory/{name}", Scope: service.ScopeRead,
		Service: "MemoryGet", Status: 200, Summary: "Read a memory note",
	},
	{
		ID: "library.memory.write", Method: http.MethodPost, Path: "/library/memory", Scope: service.ScopeEdit,
		Service: "MemoryWrite", Status: 200, Summary: "Create or replace a memory note",
	},
	{
		ID:      "library.memory.remove",
		Method:  http.MethodDelete,
		Path:    "/library/memory/{name}",
		Scope:   service.ScopeEdit,
		Service: "MemoryRemove",
		Status:  200,
		Summary: "Remove a memory note",
	},
	{
		ID: "library.skills.list", Method: http.MethodGet, Path: "/library/skills", Scope: service.ScopeRead,
		Service: "SkillList", Status: 200, Summary: "List the skills",
	},
	{
		ID: "library.skills.get", Method: http.MethodGet, Path: "/library/skills/{name}", Scope: service.ScopeRead,
		Service: "SkillGet", Status: 200, Summary: "Read a skill",
	},
	{
		ID: "library.skills.write", Method: http.MethodPut, Path: "/library/skills/{name}", Scope: service.ScopeEdit,
		Service: "SkillWrite", Status: 200, Summary: "Create or replace a skill",
	},
	{
		ID:      "library.skills.import",
		Method:  http.MethodPost,
		Path:    "/library/skills/import",
		Scope:   service.ScopeMedia,
		Service: "SkillImport",
		Status:  201,
		Summary: "Import a skill from a folder or an archive; it starts unreviewed",
	},
	{
		ID: "library.skills.export", Method: http.MethodPost, Path: "/library/skills/export", Scope: service.ScopeMedia,
		Service: "SkillExport", Status: 200, Summary: "Export skills as folders in the Agent Skills layout",
	},
	{
		ID:      "library.skills.review",
		Method:  http.MethodPost,
		Path:    "/library/skills/{name}/review",
		Scope:   service.ScopeEdit,
		Service: "SkillMarkReviewed",
		Status:  200,
		Summary: "Mark a skill as read (a browser session only)",
	},
	{
		ID:      "library.skills.lint",
		Method:  http.MethodGet,
		Path:    "/library/skills/{name}/lint",
		Scope:   service.ScopeRead,
		Service: "SkillLint",
		Status:  200,
		Summary: "Run the lint on a skill",
	},
	{
		ID: "library.prompts.list", Method: http.MethodGet, Path: "/library/prompts", Scope: service.ScopeRead,
		Service: "PromptList", Status: 200, Summary: "List the prompts",
	},
	{
		ID: "library.prompts.get", Method: http.MethodGet, Path: "/library/prompts/{name}", Scope: service.ScopeRead,
		Service: "PromptGet", Status: 200, Summary: "Read a prompt",
	},
	{
		ID: "library.prompts.write", Method: http.MethodPut, Path: "/library/prompts/{name}", Scope: service.ScopeEdit,
		Service: "PromptWrite", Status: 200, Summary: "Create or replace a prompt",
	},
	{
		ID:      "library.prompts.render",
		Method:  http.MethodPost,
		Path:    "/library/prompts/{name}/render",
		Scope:   service.ScopeRead,
		Service: "PromptRender",
		Status:  200,
		Summary: "Replace the variables of a prompt",
	},
	{
		ID: "library.search", Method: http.MethodGet, Path: "/library/search", Scope: service.ScopeRead,
		Service: "LibrarySearch", Status: 200, Summary: "Search memory, skills and prompts",
	},
	{
		ID: "library.reindex", Method: http.MethodPost, Path: "/library/reindex", Scope: service.ScopeEdit,
		Service: "LibraryReindex", Status: 200, Summary: "Rebuild the index of the library from its files",
	},
	{
		ID: "audit.list", Method: http.MethodGet, Path: "/audit", Scope: service.ScopeAdmin,
		Service: "AuditList", Status: 200, Summary: "List the audit table",
	},
	{
		ID: "history.list", Method: http.MethodGet, Path: "/history", Scope: service.ScopeRead,
		Service: "ActivityList", Status: 200, Summary: "List global or project activity history",
	},
	{
		ID: "projects.activity.list", Method: http.MethodGet, Path: "/projects/{id}/activity", Scope: service.ScopeRead,
		Service: "ActivityList", Status: 200, Summary: "List activity history of a project",
	},
	{
		ID: "projects.plan", Method: http.MethodGet, Path: "/projects/{id}/plan", Scope: service.ScopeRead,
		Service: "PlanWindow", Uncounted: true, Status: 200, Summary: "Read the render plan of a window",
	},
	{
		ID: "events.stream", Method: http.MethodGet, Path: "/projects/{id}/events", Scope: service.ScopeRead,
		Uncounted: true, Status: 200, Summary: "Stream the events of a project",
	},

	{
		ID: "jobs.file", Method: http.MethodGet, Path: "/jobs/{job_id}/file", Scope: service.ScopeRead,
		Service: "ExportFile", Status: 200, Summary: "Download the file of a finished export",
	},
	{
		ID:        "media.proxy",
		Method:    http.MethodGet,
		Path:      "/projects/{id}/media/{asset_id}/proxy",
		Service:   "OpenFile",
		Scope:     service.ScopeRead,
		Uncounted: true, Status: 200,
		Summary: "Download the proxy of an asset",
	},
	{
		ID: "media.thumbnail", Method: http.MethodGet, Path: "/projects/{id}/media/{asset_id}/thumbnail",
		Service: "OpenFile",
		Scope:   service.ScopeRead, Uncounted: true, Status: 200, Summary: "Download a thumbnail of an asset",
	},
	{
		ID:        "media.strip",
		Method:    http.MethodGet,
		Path:      "/projects/{id}/media/{asset_id}/strip",
		Service:   "OpenFile",
		Scope:     service.ScopeRead,
		Uncounted: true, Status: 200,
		Summary: "Download the tile strip of an asset",
	},
	{
		ID:        "media.peaks",
		Method:    http.MethodGet,
		Path:      "/projects/{id}/media/{asset_id}/peaks",
		Service:   "OpenFile",
		Scope:     service.ScopeRead,
		Uncounted: true, Status: 200,
		Summary: "Download the audio peaks of an asset",
	},
	{
		ID:        "media.lut",
		Method:    http.MethodGet,
		Path:      "/projects/{id}/media/{asset_id}/lut",
		Service:   "OpenFile",
		Scope:     service.ScopeRead,
		Uncounted: true, Status: 200,
		Summary: "Download the parsed lookup table of a lut asset",
	},
	{
		ID:        "media.chunks",
		Method:    http.MethodGet,
		Path:      "/projects/{id}/media/{asset_id}/chunks",
		Service:   "OpenFile",
		Scope:     service.ScopeRead,
		Uncounted: true, Status: 200,
		Summary: "Download the chunk index of the video proxy of an asset",
	},
	{
		ID: "bitmaps.get", Method: http.MethodGet, Path: "/projects/{id}/bitmaps/{key}", Scope: service.ScopeRead,
		Uncounted: true, Status: 200, Summary: "Download a rasterized text or shape",
	},
	{
		ID: "audio_previews.get", Method: http.MethodGet, Path: "/projects/{id}/audio-previews/{key}",
		Scope: service.ScopeRead, Uncounted: true, Status: 200,
		Summary: "Download the processed sound of an item, or start rendering it",
	},

	{
		ID: "handshake.get", Method: http.MethodGet, Path: "/handshake", Status: 200,
		Summary: "Prove that the server knows the local token",
	},
	{
		ID: "system.launch", Method: http.MethodPost, Path: "/system/launch", Scope: service.ScopeAdmin, Status: 200,
		Summary: "Issue a one-time browser launch code",
	},
	{
		ID: "system.capture", Method: http.MethodGet, Path: "/system/capture", Scope: service.ScopeAdmin,
		Status:  200,
		Summary: "Whether a capture helper is running, for the recording indicator of the desktop shell",
	},
	{
		ID: "system.scheduler", Method: http.MethodPost, Path: "/system/scheduler", Scope: service.ScopeAdmin,
		Status:  200,
		Summary: "Read, pause or resume the publication scheduler (pause and resume only for the desktop shell)",
	},

	{
		ID:      "openapi.get",
		Method:  http.MethodGet,
		Path:    "/openapi.json",
		Root:    true,
		Scope:   service.ScopeRead,
		Status:  200,
		Summary: "The OpenAPI document",
	},
	{
		ID: "docs.get", Method: http.MethodGet, Path: "/api/docs", Root: true, Scope: service.ScopeRead, Status: 200,
		Summary: "The API reference page",
	},
	{
		ID: "docs.scalar", Method: http.MethodGet, Path: "/api/docs/scalar.js", Root: true, Scope: service.ScopeRead,
		Status: 200, Summary: "The API reference page script",
	},
	{
		ID: "docs.page", Method: http.MethodGet, Path: "/api/docs/page.js", Root: true, Scope: service.ScopeRead,
		Status: 200, Summary: "The API reference page shim",
	},
	{
		ID: "mcp.post", Method: http.MethodPost, Path: "/mcp", Root: true, Scope: service.ScopeRead, Status: 200,
		Summary: "The MCP server (Streamable HTTP, stateless)",
	},
	{
		ID: "auth.launch", Method: http.MethodGet, Path: "/auth/launch", Root: true, Status: 303,
		Summary: "Exchange a launch code for a browser session",
	},
	{
		ID: "keys.create", Method: http.MethodPost, Path: "/keys", Scope: service.ScopeRead, Service: "KeyCreate",
		Status: 201, Summary: "Create an API key (only a person in a browser session)",
	},
	{
		ID: "keys.list", Method: http.MethodGet, Path: "/keys", Scope: service.ScopeRead, Service: "KeyList",
		Status: 200, Summary: "List your API keys (only a person in a browser session)",
	},
	{
		ID: "keys.revoke", Method: http.MethodDelete, Path: "/keys/{key_id}", Scope: service.ScopeRead,
		Service: "KeyRevoke", Status: 200, Summary: "Revoke an API key (only a person in a browser session)",
	},
	{
		ID: "users.list", Method: http.MethodGet, Path: "/users", Scope: service.ScopeAdmin, Status: 200,
		Summary: "List the users (an administrator session only; network mode)",
	},
	{
		ID: "users.create", Method: http.MethodPost, Path: "/users", Scope: service.ScopeAdmin, Status: 201,
		Summary: "Create a user (an administrator session only; network mode)",
	},
	{
		ID: "users.update", Method: http.MethodPatch, Path: "/users/{user_id}", Scope: service.ScopeAdmin, Status: 200,
		Summary: "Change the role of a user or disable or enable them (an administrator session only; network mode)",
	},
	{
		ID: "auth.login", Method: http.MethodPost, Path: "/auth/login", Root: true, Status: 200,
		Summary: "Log in with an email and a password (network mode)",
	},
	{
		ID: "auth.logout", Method: http.MethodPost, Path: "/auth/logout", Root: true, Status: 200,
		Summary: "End the browser session (network mode)",
	},
	// The local account (ADR-0052, SDD-007 section 3.9): local mode only.
	{
		ID: "account.state", Method: http.MethodGet, Path: "/auth/account", Root: true, Status: 200,
		Summary: "Whether an account exists and whether the studio is locked (local mode)",
	},
	{
		ID: "account.create", Method: http.MethodPost, Path: "/auth/account/create", Root: true, Status: 200,
		Summary: "Create the account and get the recovery key, once (local mode)",
	},
	{
		ID: "account.login", Method: http.MethodPost, Path: "/auth/account/login", Root: true, Status: 200,
		Summary: "Unlock the studio with the username or the e-mail and the password (local mode)",
	},
	{
		ID: "account.logout", Method: http.MethodPost, Path: "/auth/account/logout", Root: true, Status: 200,
		Summary: "Lock the studio and end every session (a person only; local mode)",
	},
	{
		ID: "account.recover", Method: http.MethodPost, Path: "/auth/account/recover", Root: true, Status: 200,
		Summary: "Set a new password with a backup code and unlock the studio (local mode)",
	},
	{
		ID: "account.password", Method: http.MethodPost, Path: "/auth/account/password", Root: true, Status: 200,
		Summary: "Change the password (a person only; local mode)",
	},
	{
		ID:      "account.backup_codes",
		Method:  http.MethodPost,
		Path:    "/auth/account/backup-codes",
		Root:    true,
		Status:  200,
		Summary: "Make 5 new backup codes with the password; the old ones stop working (a person only; local mode)",
	},
	{
		ID: "account.username", Method: http.MethodPost, Path: "/auth/account/username", Root: true, Status: 200,
		Summary: "Change the username with the password (a person only; local mode)",
	},
	{
		ID: "account.settings", Method: http.MethodPut, Path: "/auth/account/settings", Root: true, Status: 200,
		Summary: "Set the idle lock (a person only; local mode)",
	},
	{
		ID:      "account.settings.get",
		Method:  http.MethodGet,
		Path:    "/auth/account/settings",
		Root:    true,
		Status:  200,
		Summary: "Read the idle lock, the e-mail, two-factor state and the backup codes left (a person only; local mode)",
	},
	{
		ID:      "account.totp.setup",
		Method:  http.MethodPost,
		Path:    "/auth/account/totp/setup",
		Root:    true,
		Status:  200,
		Summary: "Generate a pending TOTP secret and otpauth URI (a person only; local mode)",
	},
	{
		ID:      "account.totp.enable",
		Method:  http.MethodPost,
		Path:    "/auth/account/totp/enable",
		Root:    true,
		Status:  200,
		Summary: "Verify a 6-digit TOTP code and enable two-factor authentication (a person only; local mode)",
	},
	{
		ID:      "account.totp.disable",
		Method:  http.MethodPost,
		Path:    "/auth/account/totp/disable",
		Root:    true,
		Status:  200,
		Summary: "Disable two-factor authentication with the current password (a person only; local mode)",
	},
	{
		ID:      "account.backup.export",
		Method:  http.MethodPost,
		Path:    "/auth/account/backup/export",
		Root:    true,
		Status:  200,
		Summary: "Export a full verified workspace backup (.zip) including database, settings and media (a person only; local mode)",
	},
	{
		ID:      "account.backup.restore",
		Method:  http.MethodPost,
		Path:    "/auth/account/backup/restore",
		Root:    true,
		Status:  200,
		Summary: "Verify and stage a workspace backup (.zip) to be applied on next restart (a person only; local mode)",
	},
	// The image documents of SDD-021.
	{
		ID: "images.create", Method: http.MethodPost, Path: "/images", Scope: service.ScopeEdit,
		Service: "ImageCreate", Status: 200, Summary: "Create an image document, blank or from a template",
	},
	{
		ID: "images.list", Method: http.MethodGet, Path: "/images", Scope: service.ScopeRead,
		Service: "ImageList", Status: 200, Summary: "List the image documents and templates",
	},
	{
		ID: "images.get", Method: http.MethodGet, Path: "/images/{id}", Scope: service.ScopeRead,
		Service: "ImageDescribe", Status: 200, Summary: "Describe an image document: layers, findings and text view",
	},
	{
		ID: "images.edit", Method: http.MethodPost, Path: "/images/{id}/edit", Scope: service.ScopeEdit,
		Service: "ImageEdit", Status: 200, Summary: "Apply a batch of image operations",
	},
	{
		ID: "images.undo", Method: http.MethodPost, Path: "/images/{id}/undo", Scope: service.ScopeEdit,
		Service: "ImageUndo", Status: 200, Summary: "Undo the latest step of the caller on an image",
	},
	{
		ID: "images.redo", Method: http.MethodPost, Path: "/images/{id}/redo", Scope: service.ScopeEdit,
		Service: "ImageRedo", Status: 200, Summary: "Redo the latest undone step of the caller on an image",
	},
	{
		ID: "images.revert", Method: http.MethodPost, Path: "/images/{id}/revert", Scope: service.ScopeEdit,
		Service: "ImageRevert", Status: 200, Summary: "Go back to an earlier revision of an image as a new step",
	},
	{
		ID: "images.diff", Method: http.MethodGet, Path: "/images/{id}/diff", Scope: service.ScopeRead,
		Service: "ImageDiff", Status: 200, Summary: "List what changed between two revisions of an image",
	},
	{
		ID: "images.checkpoints.list", Method: http.MethodGet, Path: "/images/{id}/checkpoints",
		Scope: service.ScopeRead, Service: "ImageCheckpointList", Status: 200,
		Summary: "List the checkpoints of an image",
	},
	{
		ID: "images.checkpoints.create", Method: http.MethodPost, Path: "/images/{id}/checkpoints",
		Scope: service.ScopeEdit, Service: "ImageCheckpointCreate", Status: 201, Summary: "Name a revision of an image",
	},
	{
		ID: "images.checkpoints.rename", Method: http.MethodPatch, Path: "/images/{id}/checkpoints/{name}",
		Scope: service.ScopeEdit, Service: "ImageCheckpointRename", Status: 200,
		Summary: "Rename a checkpoint of an image",
	},
	{
		ID: "images.checkpoints.remove", Method: http.MethodDelete, Path: "/images/{id}/checkpoints/{name}",
		Scope: service.ScopeEdit, Service: "ImageCheckpointRemove", Status: 200,
		Summary: "Remove a checkpoint of an image, never a revision",
	},
	{
		ID: "images.export", Method: http.MethodPost, Path: "/images/{id}/export", Scope: service.ScopeEdit,
		Service: "ImageExport", Status: 200, Summary: "Export an image document to a PNG, JPEG or WebP file",
	},
	{
		ID: "images.import", Method: http.MethodPost, Path: "/images/import", Scope: service.ScopeEdit,
		Service: "ImageImport", Status: 200,
		Summary: "Import an image file into a new image document, or as a layer of one",
	},
	{
		ID: "images.import_file", Method: http.MethodPost, Path: "/images/import/file", Scope: service.ScopeEdit,
		Service: "ImageImportFile", Status: 200,
		Summary: "Import an image file sent as the body of the request into a new image document, or as a layer of one",
	},
	{
		ID: "images.from_asset", Method: http.MethodPost, Path: "/images/from-asset", Scope: service.ScopeEdit,
		Service: "ImageOpenFromAsset", Status: 201,
		Summary: "Open a standalone image document directly from a workspace asset hash",
	},
	// The reads of the image editor screen (SDD-012 section 24.3).
	{
		ID: "images.frame", Method: http.MethodGet, Path: "/images/{id}/frame", Scope: service.ScopeRead,
		Service: "ImageFrame", Uncounted: true, MaxInFlight: 2, Status: 200,
		Summary: "Render the picture of an image document",
	},
	{
		ID: "images.history", Method: http.MethodGet, Path: "/images/{id}/history", Scope: service.ScopeRead,
		Service: "ImageHistory", Status: 200, Summary: "List the latest batches of an image document",
	},
	{
		ID: "images.file", Method: http.MethodGet, Path: "/images/{id}/exports/{name}", Scope: service.ScopeRead,
		Service: "ImageFile", Status: 200, Summary: "Download a file that an image export wrote",
	},
	{
		ID: "images.events", Method: http.MethodGet, Path: "/images/{id}/events", Scope: service.ScopeRead,
		Uncounted: true, Status: 200, Summary: "Stream the events of an image document",
	},
	// The audio documents and the Sound Editor of SDD-026.
	{
		ID: "audio_docs.create", Method: http.MethodPost, Path: "/audio-docs", Scope: service.ScopeEdit,
		Service: "SoundCreate", Status: 200, Summary: "Create an audio document, blank or from a sound or video file",
	},
	{
		ID: "audio_docs.list", Method: http.MethodGet, Path: "/audio-docs", Scope: service.ScopeRead,
		Service: "SoundList", Status: 200, Summary: "List the audio documents",
	},
	{
		ID:      "audio_docs.get",
		Method:  http.MethodGet,
		Path:    "/audio-docs/{id}",
		Scope:   service.ScopeRead,
		Service: "SoundDescribe",
		Status:  200,
		Summary: "Describe an audio document: tracks, clips, findings and text view",
	},
	{
		ID: "audio_docs.edit", Method: http.MethodPost, Path: "/audio-docs/{id}/edit", Scope: service.ScopeEdit,
		Service: "SoundEdit", Status: 200, Summary: "Apply a batch of audio operations",
	},
	{
		ID: "audio_docs.undo", Method: http.MethodPost, Path: "/audio-docs/{id}/undo", Scope: service.ScopeEdit,
		Service: "SoundUndo", Status: 200, Summary: "Undo the latest step of the caller on an audio document",
	},
	{
		ID: "audio_docs.redo", Method: http.MethodPost, Path: "/audio-docs/{id}/redo", Scope: service.ScopeEdit,
		Service: "SoundRedo", Status: 200, Summary: "Redo the latest undone step of the caller on an audio document",
	},
	{
		ID:      "audio_docs.revert",
		Method:  http.MethodPost,
		Path:    "/audio-docs/{id}/revert",
		Scope:   service.ScopeEdit,
		Service: "SoundRevert",
		Status:  200,
		Summary: "Go back to an earlier revision of an audio document as a new step",
	},
	{
		ID: "audio_docs.diff", Method: http.MethodGet, Path: "/audio-docs/{id}/diff", Scope: service.ScopeRead,
		Service: "SoundDiff", Status: 200, Summary: "List what changed between two revisions of an audio document",
	},
	{
		ID: "audio_docs.checkpoints.list", Method: http.MethodGet, Path: "/audio-docs/{id}/checkpoints",
		Scope: service.ScopeRead, Service: "SoundCheckpointList", Status: 200,
		Summary: "List the checkpoints of an audio document",
	},
	{
		ID: "audio_docs.checkpoints.create", Method: http.MethodPost, Path: "/audio-docs/{id}/checkpoints",
		Scope: service.ScopeEdit, Service: "SoundCheckpointCreate", Status: 201,
		Summary: "Name a revision of an audio document",
	},
	{
		ID: "audio_docs.checkpoints.rename", Method: http.MethodPatch, Path: "/audio-docs/{id}/checkpoints/{name}",
		Scope: service.ScopeEdit, Service: "SoundCheckpointRename", Status: 200,
		Summary: "Rename a checkpoint of an audio document",
	},
	{
		ID: "audio_docs.checkpoints.remove", Method: http.MethodDelete, Path: "/audio-docs/{id}/checkpoints/{name}",
		Scope: service.ScopeEdit, Service: "SoundCheckpointRemove", Status: 200,
		Summary: "Remove a checkpoint of an audio document, never a revision",
	},
	{
		ID: "audio_docs.export", Method: http.MethodPost, Path: "/audio-docs/{id}/export", Scope: service.ScopeEdit,
		Service: "SoundExport", Status: 200,
		Summary: "Export an audio document to a WAV, FLAC, MP3, AAC or Opus file at its loudness target",
	},
	{
		ID: "audio_docs.loudness", Method: http.MethodGet, Path: "/audio-docs/{id}/loudness", Scope: service.ScopeRead,
		Service: "SoundAnalyze", Status: 200,
		Summary: "Measure the mix of an audio document: loudness, true peak, series and equaliser response",
	},
	{
		ID:      "audio_docs.import_file",
		Method:  http.MethodPost,
		Path:    "/audio-docs/import/file",
		Scope:   service.ScopeEdit,
		Service: "SoundImportFile",
		Status:  200,
		Summary: "Import a sound file or a microphone take sent as the body of the request into a new audio document, or onto a track of one",
	},
	{
		ID: "audio_docs.waveform", Method: http.MethodGet, Path: "/audio-docs/{id}/waveform", Scope: service.ScopeRead,
		Service: "SoundWaveform", Uncounted: true, MaxInFlight: 4, Status: 200,
		Summary: "The peaks of the mix of an audio document, or of a clip, over a range",
	},
	{
		ID: "audio_docs.spectrogram", Method: http.MethodGet, Path: "/audio-docs/{id}/spectrogram",
		Scope: service.ScopeRead, Service: "SoundSpectrogram", Uncounted: true, MaxInFlight: 2, Status: 200,
		Summary: "The spectrogram of the mix of an audio document over a range",
	},
	{
		ID: "audio_docs.preview", Method: http.MethodGet, Path: "/audio-docs/{id}/preview", Scope: service.ScopeRead,
		Service: "SoundPreview", Uncounted: true, MaxInFlight: 2, Status: 200,
		Summary: "The rendered mix of an audio document as a 16-bit WAV, with range requests",
	},
	{
		ID: "audio_docs.history", Method: http.MethodGet, Path: "/audio-docs/{id}/history", Scope: service.ScopeRead,
		Service: "SoundHistory", Status: 200, Summary: "List the latest batches of an audio document",
	},
	{
		ID:      "audio_docs.exports.get",
		Method:  http.MethodGet,
		Path:    "/audio-docs/{id}/exports/{name}",
		Scope:   service.ScopeRead,
		Service: "SoundFile",
		Status:  200,
		Summary: "Download a file that a sound export wrote",
	},
	{
		ID: "agents.profiles.list", Method: http.MethodGet, Path: "/agents/profiles", Scope: service.ScopeRead,
		Service: "AgentProfileList", Status: 200, Summary: "List the agents the chat may host and the suggestions",
	},
	{
		ID:      "agents.profiles.set",
		Method:  http.MethodPut,
		Path:    "/agents/profiles/{name}",
		Scope:   service.ScopeAdmin,
		Service: "AgentProfileSet",
		Status:  200,
		Summary: "Write an agent profile, a command that will run on the machine (a person in the browser only; others get 403)",
	},
	{
		ID:      "agents.profiles.remove",
		Method:  http.MethodDelete,
		Path:    "/agents/profiles/{name}",
		Scope:   service.ScopeAdmin,
		Service: "AgentProfileRemove",
		Status:  200,
		Summary: "Remove an agent profile (a person in the browser only; others get 403)",
	},
	{
		ID:      "chat.sessions.start",
		Method:  http.MethodPost,
		Path:    "/projects/{id}/chat/sessions",
		Scope:   service.ScopeEdit,
		Service: "ChatSessionStart",
		Status:  201,
		Summary: "Start the agent of a profile on a project (a person in the browser only; others get 403)",
	},
	{
		ID:      "chat.sessions.list",
		Method:  http.MethodGet,
		Path:    "/projects/{id}/chat/sessions",
		Scope:   service.ScopeRead,
		Service: "ChatSessionList",
		Status:  200,
		Summary: "List the chat sessions of a project",
	},
	{
		ID: "chat.sessions.get", Method: http.MethodGet, Path: "/chat/sessions/{id}", Scope: service.ScopeRead,
		Service: "ChatSessionGet", Status: 200, Summary: "Read one chat session",
	},
	{
		ID:        "chat.sessions.events",
		Method:    http.MethodGet,
		Path:      "/chat/sessions/{id}/events",
		Scope:     service.ScopeRead,
		Uncounted: true,
		Status:    200,
		Summary:   "Stream what the agent of a session says and does",
	},
	{
		ID: "chat.sessions.transcript", Method: http.MethodGet, Path: "/chat/sessions/{id}/transcript",
		Scope: service.ScopeRead, Service: "ChatTranscriptGet", Status: 200,
		Summary: "Read the transcript of a session as events or as Markdown",
	},
	{
		ID:      "inbox.list",
		Method:  http.MethodGet,
		Path:    "/inbox",
		Scope:   service.ScopeRead,
		Service: "InboxList",
		Status:  200,
		Summary: "List what waits for a person: the permission requests of the chat and the approvals, with what will happen, where, the cost and whether it can be undone",
	},
	{
		ID: "inbox.events", Method: http.MethodGet, Path: "/inbox/events", Scope: service.ScopeRead, Uncounted: true,
		Status: 200, Summary: "Stream the list of what waits for a person, again each time it changes",
	},
	{
		ID: "chat.sessions.activity", Method: http.MethodGet, Path: "/chat/sessions/{id}/activity",
		Scope: service.ScopeRead, Service: "ChatActivityGet", Status: 200,
		Summary: "Read which skill a session loaded and which tool it is calling, with a plain description",
	},
	{
		ID:      "chat.sessions.send",
		Method:  http.MethodPost,
		Path:    "/chat/sessions/{id}/messages",
		Scope:   service.ScopeEdit,
		Service: "ChatSend",
		Status:  200,
		Summary: "Send a message to the agent (a person in the browser only; others get 403)",
	},
	{
		ID:      "chat.sessions.cancel",
		Method:  http.MethodPost,
		Path:    "/chat/sessions/{id}/cancel",
		Scope:   service.ScopeEdit,
		Service: "ChatCancel",
		Status:  200,
		Summary: "Cancel the turn in progress, or end the session (a person in the browser only; others get 403)",
	},
	{
		ID: "chat.sessions.answer", Method: http.MethodPost, Path: "/chat/sessions/{id}/permissions/{request_id}",
		Scope: service.ScopeEdit, Service: "ChatAnswerPermission", Status: 200,
		Summary: "Answer a permission request of the agent (a person in the browser only; others get 403)",
	},
	{
		ID: "chat.sessions.delete", Method: http.MethodDelete, Path: "/chat/sessions/{id}", Scope: service.ScopeEdit,
		Service: "ChatSessionDelete", Status: 200,
		Summary: "Delete a session and its transcript (a person in the browser only; others get 403)",
	},
}

// Endpoint returns the row of an operation id.
func endpointOf(id string) Endpoint {
	for i := range Endpoints {
		if Endpoints[i].ID == id {
			return Endpoints[i]
		}
	}

	panic("httpapi: no endpoint " + id)
}

// endpointByID is endpointOf for an id that may not be a route of this package.
func endpointByID(id string) (Endpoint, bool) {
	for i := range Endpoints {
		if Endpoints[i].ID == id {
			return Endpoints[i], true
		}
	}

	return Endpoint{}, false
}
