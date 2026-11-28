package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/remote"
	"github.com/AlexGalhardo/stuarty/service/testproject"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
	"github.com/AlexGalhardo/stuarty/web/app/cli"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
	"github.com/AlexGalhardo/stuarty/web/app/mcp"
	"github.com/AlexGalhardo/stuarty/web/bootstrap"
	"github.com/AlexGalhardo/stuarty/web/contract/testenv"

	vukem "github.com/AlexGalhardo/vukem"
	"github.com/AlexGalhardo/vukem/vukemtest"
)

const actor = "contract"

// fixedNow keeps every timestamp of every run the same, so that the documents
// can be compared byte for byte.
var fixedNow = time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)

// step is one call of a scenario: a Service operation and its request.
type step struct {
	Call string `json:"call"`
	// As names another actor: the step goes straight to the Service of the
	// workspace with that actor, whatever the driver, so a scenario can have a
	// second writer (the conflict scenario).
	As   string          `json:"as"`
	Args json.RawMessage `json:"args"`
	// Settles marks a call whose answer depends on how far a job got when it
	// returned, a render on a slow machine: the call must succeed, its answer is
	// not compared between drivers, and a later call of the scenario waits for the
	// end of the job and is compared.
	Settles     bool `json:"settles"`
	ExpectError *struct {
		Code string `json:"code"`
	} `json:"expect_error"`
}

// driver reaches the Service in one way. Do returns the result document (the
// JSON of the result struct) and, for a failure, the error document.
type driver interface {
	name() string
	do(t *testing.T, s step) (result json.RawMessage, text string, fail *service.ErrorDocument)
	// service is the Service of the workspace this driver wrote, read directly.
	service() service.Service
	env() *testenv.Env
}

func newEnv(t *testing.T, o testenv.Options) *testenv.Env {
	t.Helper()

	o.Clock = func() time.Time { return fixedNow }

	return testenv.New(t, o)
}

func callerCtx() context.Context { return testenv.Caller("local:" + actor) }

// invoke decodes the request of a step, calls the method and returns the result.
func invoke[Req, Res any](ctx context.Context, s step, fn func(context.Context, Req) (*Res, error)) (any, error) {
	var req Req
	if err := json.Unmarshal(s.Args, &req); err != nil {
		return nil, fmt.Errorf("step %s: %w", s.Call, err)
	}

	res, err := fn(ctx, req)
	if err != nil {
		return nil, err
	}

	return res, nil
}

// callService is the table of the Service operations of the Prototype that the
// scenarios use. TestDriversCoverService fails when the Service has one the
// table does not.
func callService(ctx context.Context, svc service.Service, s step) (any, error) {
	switch s.Call {
	case "ProjectList":
		return invoke(ctx, s, svc.ProjectList)
	case "ProjectCreate":
		return invoke(ctx, s, svc.ProjectCreate)
	case "StandaloneVideoList":
		return invoke(ctx, s, svc.StandaloneVideoList)
	case "StandaloneVideoCreate":
		return invoke(ctx, s, svc.StandaloneVideoCreate)
	case "StandalonePromote":
		return invoke(ctx, s, svc.StandalonePromote)
	case "ImageOpenFromAsset":
		return invoke(ctx, s, svc.ImageOpenFromAsset)
	case "ProjectGet":
		return invoke(ctx, s, svc.ProjectGet)
	case "Edit":
		return invoke(ctx, s, svc.Edit)
	case "HistoryList":
		return invoke(ctx, s, svc.HistoryList)
	case "Undo":
		return invoke(ctx, s, svc.Undo)
	case "Redo":
		return invoke(ctx, s, svc.Redo)
	case "Lint":
		return invoke(ctx, s, svc.Lint)
	case "MediaImport":
		return invoke(ctx, s, svc.MediaImport)
	case "MediaList":
		return invoke(ctx, s, svc.MediaList)
	case "AssetList":
		return invoke(ctx, s, svc.AssetList)
	case "AssetGet":
		return invoke(ctx, s, svc.AssetGet)
	case "AssetUses":
		return invoke(ctx, s, svc.AssetUses)
	case "AssetSetInfo":
		return invoke(ctx, s, svc.AssetSetInfo)
	case "AssetTag":
		return invoke(ctx, s, svc.AssetTag)
	case "AssetRename":
		return invoke(ctx, s, svc.AssetRename)
	case "AssetImport":
		return invoke(ctx, s, svc.AssetImport)
	case "AssetUnlink":
		return invoke(ctx, s, svc.AssetUnlink)
	case "AssetReveal":
		return invoke(ctx, s, svc.AssetReveal)
	case "MediaInspect":
		return invoke(ctx, s, svc.MediaInspect)
	case "JobStart":
		return invoke(ctx, s, svc.JobStart)
	case "JobGet":
		return invoke(ctx, s, svc.JobGet)
	case "JobList":
		return invoke(ctx, s, svc.JobList)
	case "TemplateList":
		return invoke(ctx, s, svc.TemplateList)
	case "TemplateSave":
		return invoke(ctx, s, svc.TemplateSave)
	case "TemplateInstantiate":
		return invoke(ctx, s, svc.TemplateInstantiate)
	case "TemplateExport":
		return invoke(ctx, s, svc.TemplateExport)
	case "TemplateImport":
		return invoke(ctx, s, svc.TemplateImport)
	case "ProjectUpdate":
		return invoke(ctx, s, svc.ProjectUpdate)
	case "ProjectTrash":
		return invoke(ctx, s, svc.ProjectTrash)
	case "ProjectRestore":
		return invoke(ctx, s, svc.ProjectRestore)
	case "CommandHelp":
		return invoke(ctx, s, svc.CommandHelp)
	case "ExportPresetList":
		return invoke(ctx, s, svc.ExportPresetList)
	case "ExportCheck":
		return invoke(ctx, s, svc.ExportCheck)
	case "ExportBatch":
		return invoke(ctx, s, svc.ExportBatch)
	case "MediaTrash":
		return invoke(ctx, s, svc.MediaTrash)
	case "MediaRestore":
		return invoke(ctx, s, svc.MediaRestore)
	case "JobCancel":
		return invoke(ctx, s, svc.JobCancel)
	case "ViewFrame":
		return invoke(ctx, s, svc.ViewFrame)
	case "ViewSheet":
		return invoke(ctx, s, svc.ViewSheet)
	case "AudioMeasure":
		return invoke(ctx, s, svc.AudioMeasure)
	case "MotionBrief":
		return invoke(ctx, s, svc.MotionBrief)
	case "MotionCheck":
		return invoke(ctx, s, svc.MotionCheck)
	case "TranscriptView":
		return invoke(ctx, s, svc.TranscriptView)
	case "TranscriptDetectFillers":
		return invoke(ctx, s, svc.TranscriptDetectFillers)
	case "MotionReplace":
		return invoke(ctx, s, svc.MotionReplace)
	case "Doctor":
		return invoke(ctx, s, svc.Doctor)
	case "FontList":
		return invoke(ctx, s, svc.FontList)
	case "FontImport":
		return invoke(ctx, s, svc.FontImport)
	case "BrandKitGet":
		return invoke(ctx, s, svc.BrandKitGet)
	case "BrandKitSet":
		return invoke(ctx, s, svc.BrandKitSet)
	case "ConnectionList":
		return invoke(ctx, s, svc.ConnectionList)
	case "ConnectionGet":
		return invoke(ctx, s, svc.ConnectionGet)
	case "ConnectionCreate":
		return invoke(ctx, s, svc.ConnectionCreate)
	case "ConnectionRemove":
		return invoke(ctx, s, svc.ConnectionRemove)
	case "ConnectionTest":
		return invoke(ctx, s, svc.ConnectionTest)
	case "WebhookEventList":
		return invoke(ctx, s, svc.WebhookEventList)
	case "WebhookList":
		return invoke(ctx, s, svc.WebhookList)
	case "WebhookGet":
		return invoke(ctx, s, svc.WebhookGet)
	case "WebhookCreate":
		return invoke(ctx, s, svc.WebhookCreate)
	case "WebhookUpdate":
		return invoke(ctx, s, svc.WebhookUpdate)
	case "WebhookRemove":
		return invoke(ctx, s, svc.WebhookRemove)
	case "WebhookRotateSecret":
		return invoke(ctx, s, svc.WebhookRotateSecret)
	case "WebhookTest":
		return invoke(ctx, s, svc.WebhookTest)
	case "WebhookDeliveryList":
		return invoke(ctx, s, svc.WebhookDeliveryList)
	case "WebhookRedeliver":
		return invoke(ctx, s, svc.WebhookRedeliver)
	case "AgentProfileList":
		return invoke(ctx, s, svc.AgentProfileList)
	case "ChatSessionList":
		return invoke(ctx, s, svc.ChatSessionList)
	case "ChatSessionGet":
		return invoke(ctx, s, svc.ChatSessionGet)
	case "ChatTranscriptGet":
		return invoke(ctx, s, svc.ChatTranscriptGet)
	case "ChatActivityGet":
		return invoke(ctx, s, svc.ChatActivityGet)
	case "InboxList":
		return invoke(ctx, s, svc.InboxList)
	case "SocialNetworkList":
		return invoke(ctx, s, svc.SocialNetworkList)
	case "SocialConnectBegin":
		return invoke(ctx, s, svc.SocialConnectBegin)
	case "SocialAccountList":
		return invoke(ctx, s, svc.SocialAccountList)
	case "PublishValidate":
		return invoke(ctx, s, svc.PublishValidate)
	case "PublishNow":
		return invoke(ctx, s, svc.PublishNow)
	case "PublishStatus":
		return invoke(ctx, s, svc.PublishStatus)
	case "PublicationCreate":
		return invoke(ctx, s, svc.PublicationCreate)
	case "PublicationGet":
		return invoke(ctx, s, svc.PublicationGet)
	case "PublicationList":
		return invoke(ctx, s, svc.PublicationList)
	case "PublicationUpdate":
		return invoke(ctx, s, svc.PublicationUpdate)
	case "PublicationSchedule":
		return invoke(ctx, s, svc.PublicationSchedule)
	case "PublicationSendNow":
		return invoke(ctx, s, svc.PublicationSendNow)
	case "PublicationRetry":
		return invoke(ctx, s, svc.PublicationRetry)
	case "PublicationCancel":
		return invoke(ctx, s, svc.PublicationCancel)
	case "PublicationDuplicate":
		return invoke(ctx, s, svc.PublicationDuplicate)
	case "CalendarPlan":
		return invoke(ctx, s, svc.CalendarPlan)
	case "CalendarDaySet":
		return invoke(ctx, s, svc.CalendarDaySet)
	case "CalendarQuietSet":
		return invoke(ctx, s, svc.CalendarQuietSet)
	case "CalendarSlotSave":
		return invoke(ctx, s, svc.CalendarSlotSave)
	case "CalendarSlotDelete":
		return invoke(ctx, s, svc.CalendarSlotDelete)
	case "CalendarExport":
		return invoke(ctx, s, svc.CalendarExport)
	case "ApprovalList":
		return invoke(ctx, s, svc.ApprovalList)
	case "ApprovalGet":
		return invoke(ctx, s, svc.ApprovalGet)
	case "ApprovalDecide":
		return invoke(ctx, s, svc.ApprovalDecide)
	case "ApprovalRuleList":
		return invoke(ctx, s, svc.ApprovalRuleList)
	case "ApprovalRuleSet":
		return invoke(ctx, s, svc.ApprovalRuleSet)
	case "ApprovalRuleRemove":
		return invoke(ctx, s, svc.ApprovalRuleRemove)
	case "RecordingSources":
		return invoke(ctx, s, svc.RecordingSources)
	case "RecordingStart":
		return invoke(ctx, s, svc.RecordingStart)
	case "RecordingStop":
		return invoke(ctx, s, svc.RecordingStop)
	case "RecordingPause":
		return invoke(ctx, s, svc.RecordingPause)
	case "RecordingResume":
		return invoke(ctx, s, svc.RecordingResume)
	case "RecordingEvents":
		return invoke(ctx, s, svc.RecordingEvents)
	case "RecordingCancel":
		return invoke(ctx, s, svc.RecordingCancel)
	case "RecordingGet":
		return invoke(ctx, s, svc.RecordingGet)
	case "RecordingList":
		return invoke(ctx, s, svc.RecordingList)
	case "RecordingConfirm":
		return invoke(ctx, s, svc.RecordingConfirm)
	case "RecordingDismiss":
		return invoke(ctx, s, svc.RecordingDismiss)
	case "RecordingPlace":
		return invoke(ctx, s, svc.RecordingPlace)
	case "RecordingPrepare":
		return invoke(ctx, s, svc.RecordingPrepare)
	case "RecordingMark":
		return invoke(ctx, s, svc.RecordingMark)
	case "RecordingProposeCuts":
		return invoke(ctx, s, svc.RecordingProposeCuts)
	case "RecordingProposalDecide":
		return invoke(ctx, s, svc.RecordingProposalDecide)
	case "CostSummary":
		return invoke(ctx, s, svc.CostSummary)
	case "CostCeilingSet":
		return invoke(ctx, s, svc.CostCeilingSet)
	case "ProviderList":
		return invoke(ctx, s, svc.ProviderList)
	case "ProviderModels":
		return invoke(ctx, s, svc.ProviderModels)
	case "ProviderPriceSet":
		return invoke(ctx, s, svc.ProviderPriceSet)
	case "TextGenerate":
		return invoke(ctx, s, svc.TextGenerate)
	case "ImageGenerate":
		return invoke(ctx, s, svc.ImageGenerate)
	case "VoiceGenerate":
		return invoke(ctx, s, svc.VoiceGenerate)
	case "ImageModelEdit":
		return invoke(ctx, s, svc.ImageModelEdit)
	case "VideoGenerate":
		return invoke(ctx, s, svc.VideoGenerate)
	case "VoiceList":
		return invoke(ctx, s, svc.VoiceList)
	case "AuditList":
		return invoke(ctx, s, svc.AuditList)
	case "ActivityList":
		return invoke(ctx, s, svc.ActivityList)
	case "ToolsInstall":
		return invoke(ctx, s, svc.ToolsInstall)
	case "ProjectBundleExport":
		return invoke(ctx, s, svc.ProjectBundleExport)
	case "ProjectBundleImport":
		return invoke(ctx, s, svc.ProjectBundleImport)
	case "ProjectOtioExport":
		return invoke(ctx, s, svc.ProjectOtioExport)
	case "ImageCreate":
		return invoke(ctx, s, svc.ImageCreate)
	case "ImageList":
		return invoke(ctx, s, svc.ImageList)
	case "ImageDescribe":
		return invoke(ctx, s, svc.ImageDescribe)
	case "ImageEdit":
		return invoke(ctx, s, svc.ImageEdit)
	case "ImageUndo":
		return invoke(ctx, s, svc.ImageUndo)
	case "ImageRedo":
		return invoke(ctx, s, svc.ImageRedo)
	case "ImageExport":
		return invoke(ctx, s, svc.ImageExport)
	case "ImageImport":
		return invoke(ctx, s, svc.ImageImport)
	case "ProjectOtioImport":
		return invoke(ctx, s, svc.ProjectOtioImport)
	case "ProjectDescribe":
		return invoke(ctx, s, svc.ProjectDescribe)
	case "ProjectDuplicate":
		return invoke(ctx, s, svc.ProjectDuplicate)
	case "ProjectItemAdd":
		return invoke(ctx, s, svc.ProjectItemAdd)
	case "ProjectItemMove":
		return invoke(ctx, s, svc.ProjectItemMove)
	case "ProjectItemRename":
		return invoke(ctx, s, svc.ProjectItemRename)
	case "ProjectItemTrash":
		return invoke(ctx, s, svc.ProjectItemTrash)
	case "ProjectItemRestore":
		return invoke(ctx, s, svc.ProjectItemRestore)
	case "ProjectStepSkip":
		return invoke(ctx, s, svc.ProjectStepSkip)
	case "BriefGet":
		return invoke(ctx, s, svc.BriefGet)
	case "BriefSet":
		return invoke(ctx, s, svc.BriefSet)
	case "BriefingQuestions":
		return invoke(ctx, s, svc.BriefingQuestions)
	case "BriefingAnswer":
		return invoke(ctx, s, svc.BriefingAnswer)
	}

	if res, ok, err := historyCall(ctx, svc, s); ok {
		return res, err
	}

	if res, ok, err := imageHistoryCall(ctx, svc, s); ok {
		return res, err
	}

	if res, ok, err := soundCall(ctx, svc, s); ok {
		return res, err
	}

	if res, ok, err := libraryCall(ctx, svc, s); ok {
		return res, err
	}

	if res, ok, err := writingCall(ctx, svc, s); ok {
		return res, err
	}

	return nil, fmt.Errorf("no mapping for %s", s.Call)
}

// serviceDriver runs the steps through a service.Service: the in-process one
// (the oracle) or the HTTP client in front of a server.
type serviceDriver struct {
	label string
	e     *testenv.Env
	svc   service.Service
}

func (d *serviceDriver) name() string             { return d.label }
func (d *serviceDriver) service() service.Service { return d.e.Service }
func (d *serviceDriver) env() *testenv.Env        { return d.e }

func (d *serviceDriver) do(t *testing.T, s step) (json.RawMessage, string, *service.ErrorDocument) {
	t.Helper()

	res, err := callService(callerCtx(), d.svc, s)
	if err != nil {
		if se, ok := errors.AsType[*service.Error](err); ok {
			doc := se.Document()

			return nil, "", &doc
		}

		t.Fatalf("%s %s: %v", d.label, s.Call, err)
	}

	return encode(t, res), textOf(res), nil
}

func encode(t *testing.T, v any) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

// textOf is the text member of a result, which every read result has.
func textOf(res any) string {
	raw, err := json.Marshal(res)
	if err != nil {
		return ""
	}

	var m struct {
		Text string `json:"text"`
	}

	_ = json.Unmarshal(raw, &m)

	return m.Text
}

// httpDriver is the HTTP client in front of a server, which also says which
// routes the server has.
type httpDriver struct {
	serviceDriver
	url   string
	token string
	send  func(*http.Request) (*http.Response, error)
}

func newDirect(t *testing.T) driver {
	t.Helper()

	return newDirectWith(t, testenv.Options{})
}

func newDirectWith(t *testing.T, o testenv.Options) driver {
	t.Helper()

	e := newEnv(t, o)

	return &serviceDriver{label: "in-process", e: e, svc: e.Service}
}

// newHTTP serves the API of the environment on a test server and returns the
// driver that reaches it with the HTTP client of the CLI.
func newHTTP(t *testing.T) driver {
	t.Helper()

	return newHTTPWith(t, testenv.Options{})
}

func newHTTPWith(t *testing.T, o testenv.Options) driver {
	t.Helper()

	e := newEnv(t, o)

	const token = "vvl_c0ntr4ct00000000000000000000000000000000000000000000000000000000"

	now := func() time.Time { return fixedNow }

	deps := &httpapi.Deps{
		Service: e.Service, Registry: command.Default(), Workspace: e.Dir, Token: token,
		Sessions: auth.NewSessions(now), Launch: auth.NewLaunch(now), Now: now,
	}

	app := vukemtest.New(t, func(opts ...vukem.Option) (*vukem.App, error) { return bootstrap.NewWith(deps, opts...) })

	srv := httptest.NewServer(app.Handler())
	t.Cleanup(srv.Close)

	base := serviceDriver{label: "http", e: e, svc: remote.New(srv.URL+"/", token, srv.Client())}

	return &httpDriver{serviceDriver: base, url: srv.URL, token: token, send: srv.Client().Do}
}

// mcpDriver calls the tools of the MCP server over an in-memory session.
type mcpDriver struct {
	e  *testenv.Env
	cs *sdk.ClientSession
}

func (d *mcpDriver) name() string             { return "mcp" }
func (d *mcpDriver) service() service.Service { return d.e.Service }
func (d *mcpDriver) env() *testenv.Env        { return d.e }

func newMCP(t *testing.T) driver {
	t.Helper()

	return newMCPWith(t, testenv.Options{})
}

func newMCPWith(t *testing.T, o testenv.Options) driver {
	t.Helper()

	e := newEnv(t, o)

	srv, err := mcp.New(e.Service, mcp.Options{})
	if err != nil {
		t.Fatal(err)
	}

	ct, st := sdk.NewInMemoryTransports()

	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ss.Close() })

	cs, err := sdk.NewClient(&sdk.Implementation{Name: actor, Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = cs.Close() })

	return &mcpDriver{e: e, cs: cs}
}

func renameArgument(args map[string]any, from, to string) {
	if value, found := args[from]; found {
		args[to] = value
		delete(args, from)
	}
}

// toolCall is how a Service operation is encoded as a tool call (SDD-003 7.1).
func toolCall(s step) (tool string, args map[string]any, err error) {
	args = map[string]any{}
	if len(s.Args) > 0 {
		if err := json.Unmarshal(s.Args, &args); err != nil {
			return "", nil, err
		}
	}

	switch s.Call {
	case "RecordingGet":
		return "job_get", map[string]any{"job_id": args["recording_id"]}, nil
	case "RecordingList":
		args["recordings"] = true

		return "job_get", args, nil
	case "RecordingStop":
		return "job_cancel", map[string]any{"job_id": args["recording_id"]}, nil
	case "AssetList", "AssetGet", "AssetUses", "AssetSetInfo", "AssetTag", "AssetRename", "AssetImport", "AssetUnlink":
		return assetToolCall(s.Call, args)
	case "ImageCreate", "ImageList", "ImageDescribe", "ImageEdit", "ImageUndo", "ImageRedo", "ImageExport",
		"ImageImport":
		args["action"] = imageActions[s.Call]

		// the tool names the template to start from from_template, which is not an id member
		if v, ok := args["template_id"]; ok {
			delete(args, "template_id")

			args["from_template"] = v
		}

		return "image", args, nil
	case "ProjectList":
		return "project_list", args, nil
	case "StandaloneVideoList":
		args["standalone"] = true

		return "project_list", args, nil
	case "StandaloneVideoCreate":
		args["standalone"] = true
		delete(args, "wait_ms")
		delete(args, "dry_run")

		return "project_create", args, nil
	case "StandalonePromote":
		args["action"] = "promote"
		renameArgument(args, "name", "title")
		renameArgument(args, "description", "text")
		delete(args, "dry_run")

		return "project_item", args, nil
	case "ImageOpenFromAsset":
		args["action"] = "import"
		renameArgument(args, "asset_hash", "hash")
		delete(args, "wait_ms")

		return "image", args, nil
	case "ProjectCreate":
		delete(args, "dry_run")

		return "project_create", args, nil
	case "ProjectGet":
		return "project_get", args, nil
	case "Edit":
		return "edit", args, nil
	case "HistoryList":
		args["action"] = "list"

		return "history", args, nil
	case "Undo", "Redo":
		args["action"] = strings.ToLower(s.Call)

		return "history", args, nil
	case "Lint":
		return "lint", args, nil
	case "MediaImport":
		files, _ := args["files"].([]any)
		paths, ids := make([]any, 0, len(files)), make([]any, 0, len(files))

		for _, f := range files {
			m, _ := f.(map[string]any)
			if h, ok := m["hash"]; ok {
				paths = append(paths, h)
			} else {
				paths = append(paths, m["path"])
			}

			if id, ok := m["asset_id"]; ok {
				ids = append(ids, id)
			}
		}

		delete(args, "files")
		args["paths"] = paths

		if len(ids) > 0 {
			args["asset_ids"] = ids
		}

		return "media_import", args, nil
	case "FontImport":
		return "font_import", args, nil
	case "ConnectionList", "ConnectionGet":
		return "connection", args, nil
	case "WebhookList":
		args["webhooks"] = true

		return "connection", args, nil
	case "ApprovalList":
		// the queue is read with job_get (D-093): the state is the approvals member
		if v, ok := args["state"]; ok {
			delete(args, "state")

			args["approvals"] = v
		} else {
			args["approvals"] = "pending"
		}

		return "job_get", args, nil
	case "ApprovalGet":
		args["approval_id"] = args["id"]

		delete(args, "id")

		return "job_get", args, nil
	case "PublishStatus":
		return "job_get", args, nil
	case "PublishNow":
		// a publication starts with job_start; the post is the arguments of the kind
		delete(args, "dry_run")

		inner := map[string]any{}

		for _, k := range []string{
			"connection_id", "export", "thumbnail", "title", "description", "tags", "visibility", "made_for_kids",
			"ai_disclosure",
		} {
			if v, ok := args[k]; ok {
				inner[k] = v

				delete(args, k)
			}
		}

		args["kind"], args["args"] = service.JobPublishUpload, inner

		return "job_start", args, nil
	case "MediaList":
		return "media_inspect", args, nil
	case "MediaInspect":
		return "media_inspect", args, nil
	case "TranscriptView":
		args["sections"] = []string{"words"}

		return "media_inspect", args, nil
	case "TranscriptDetectFillers":
		delete(args, "repeat_window_ms")

		args["sections"] = []string{"fillers"}

		return "media_inspect", args, nil
	case "JobStart":
		return "job_start", args, nil
	case "JobGet", "JobList":
		return "job_get", args, nil
	case "TemplateList":
		args["action"] = "list"

		return "template", args, nil
	case "TemplateSave":
		delete(args, "dry_run")

		args["action"] = "save"

		return "template", args, nil
	case "TemplateInstantiate":
		delete(args, "dry_run")

		args["action"] = "new"

		return "template", args, nil
	case "TemplateExport":
		args["action"] = "export"

		return "template", args, nil
	case "TemplateImport":
		delete(args, "dry_run")

		args["action"] = "import"

		return "template", args, nil
	case "ProjectUpdate":
		// ProjectUpdate is the action update of project_item: the name is the title and the description the text.
		delete(args, "dry_run")

		args["action"] = "update"

		if v, ok := args["name"]; ok {
			args["title"] = v

			delete(args, "name")
		}

		if v, ok := args["description"]; ok {
			args["text"] = v

			delete(args, "description")
		}

		return "project_item", args, nil
	case "ActivityList":
		args["action"] = "activity"
		for from, to := range map[string]string{"actor_kind": "actor", "domain": "area"} {
			if value, ok := args[from]; ok {
				args[to] = value
				delete(args, from)
			}
		}
		return "history", args, nil
	case "ProjectTrash", "ProjectRestore":
		delete(args, "dry_run")

		if s.Call == "ProjectRestore" {
			args["restore"] = true
		}

		return "project_trash", args, nil
	case "CommandHelp":
		return "command_help", args, nil
	case "ExportPresetList":
		args["domain"] = "export"
		delete(args, "codecs")

		return "command_help", args, nil
	case "ExportCheck":
		return "lint", args, nil
	case "ExportBatch":
		items := args["items"]

		delete(args, "items")

		args["kind"] = service.JobExportBatch
		args["args"] = map[string]any{"items": items}

		return "job_start", args, nil
	case "JobCancel":
		return "job_cancel", args, nil
	case "TextGenerate":
		// a generation starts with job_start; the model and the prompt are its arguments
		delete(args, "dry_run")

		inner := map[string]any{}

		for _, k := range []string{"connection_id", "model", "prompt", "system", "max_tokens", "temperature"} {
			if v, ok := args[k]; ok {
				inner[k] = v

				delete(args, k)
			}
		}

		args["kind"], args["args"] = "text.generate", inner

		return "job_start", args, nil
	case "ImageGenerate", "VoiceGenerate", "VideoGenerate":
		// the same: the request members are the arguments of the job kind
		delete(args, "dry_run")

		inner := map[string]any{}

		for _, k := range []string{
			"connection_id", "model", "prompt", "size", "count", "text", "voice", "language", "format",
			"seconds", "aspect", "first_frame",
		} {
			if v, ok := args[k]; ok {
				inner[k] = v

				delete(args, k)
			}
		}

		args["kind"], args["args"] = "image.generate", inner
		switch s.Call {
		case "VoiceGenerate":
			args["kind"] = "voice.generate"
		case "VideoGenerate":
			args["kind"] = "video.generate"
		}

		return "job_start", args, nil
	case "ImageModelEdit":
		// the same: the members of the request are the arguments of the job kind image.edit
		delete(args, "dry_run")

		inner := map[string]any{}

		for _, k := range []string{"connection_id", "image_id", "operation", "model", "layer_id", "prompt", "size"} {
			if v, ok := args[k]; ok {
				inner[k] = v

				delete(args, k)
			}
		}

		args["kind"], args["args"] = "image.edit", inner

		return "job_start", args, nil
	case "ViewFrame":
		args["mode"] = "frame"

		return "view", args, nil
	case "ViewSheet":
		args["mode"] = "sheet"

		return "view", args, nil
	case "AudioMeasure":
		args["mode"] = "audio"

		if v, ok := args["start"]; ok {
			args["from"] = v

			delete(args, "start")
		}

		if v, ok := args["end"]; ok {
			args["until"] = v

			delete(args, "end")
		}

		return "view", args, nil
	case "MotionBrief":
		delete(args, "track_id") // the tool has no track: SDD-011 section 15.5

		args["mode"] = "motion"

		return "view", args, nil
	case "ProjectDescribe":
		args["detail"] = "overview"

		return "project_get", args, nil
	case "ProjectDuplicate":
		delete(args, "dry_run")

		args["from"] = args["project_id"]
		delete(args, "project_id")

		return "project_create", args, nil
	case "ProjectItemAdd", "ProjectItemMove", "ProjectItemRename", "ProjectItemTrash", "ProjectItemRestore":
		delete(args, "dry_run")

		args["action"] = strings.ToLower(strings.TrimPrefix(s.Call, "ProjectItem"))

		return "project_item", args, nil
	case "ProjectStepSkip":
		// The step is the title, as the name is for the update of a project; restore is the action unskip.
		delete(args, "dry_run")

		args["title"] = args["step"]
		delete(args, "step")

		args["action"] = "skip"

		if restore, _ := args["restore"].(bool); restore {
			args["action"] = "unskip"
		}

		delete(args, "restore")

		return "project_item", args, nil
	case "BriefGet":
		args["action"] = "brief"

		return "project_item", args, nil
	case "BriefSet":
		delete(args, "dry_run")

		args["action"] = "brief"

		return "project_item", args, nil
	case "BriefingQuestions", "BriefingAnswer":
		delete(args, "dry_run")
		delete(args, "replace")

		// In project_item, kind is the kind of an item; the briefing names the kind of production apart (VV-289).
		if k, ok := args["kind"]; ok {
			delete(args, "kind")
			args["production_kind"] = k
		}

		args["action"] = "briefing"

		return "project_item", args, nil
	}

	if tool, args, ok, err := historyTool(s); ok {
		return tool, args, err
	}

	if tool, args, ok, err := imageHistoryTool(s); ok {
		return tool, args, err
	}

	if tool, args, ok, err := soundTool(s); ok {
		return tool, args, err
	}

	if tool, args, ok, err := libraryTool(s); ok {
		return tool, args, err
	}

	if tool, args, ok, err := writingTool(s); ok {
		return tool, args, err
	}

	if tool, args, ok := publicationToolCall(s.Call, args); ok {
		return tool, args, nil
	}

	return "", nil, fmt.Errorf("no tool for %s", s.Call)
}

func (d *mcpDriver) do(t *testing.T, s step) (json.RawMessage, string, *service.ErrorDocument) {
	t.Helper()

	tool, args, err := toolCall(s)
	if err != nil {
		t.Fatal(err)
	}

	res, err := d.cs.CallTool(t.Context(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("mcp %s: %v", tool, err)
	}

	if len(res.Content) != 1 {
		t.Fatalf("mcp %s: %d content blocks", tool, len(res.Content))
	}

	tc, _ := res.Content[0].(*sdk.TextContent)
	if tc == nil {
		t.Fatalf("mcp %s: the content is %T, want text (images come only from view)", tool, res.Content[0])
	}

	// A result that failed as a whole but carries data (media_import with nothing imported, VV-208) has
	// structured content; an error result has none.
	if res.IsError && res.StructuredContent == nil {
		// The last line of an error text is its envelope (SDD-003 section 1.3).
		_, last, _ := strings.Cut(tc.Text, "\n")
		last = last[strings.LastIndex(last, "\n")+1:]

		var doc service.ErrorDocument
		if err := json.Unmarshal([]byte(last), &doc); err != nil {
			t.Fatalf("mcp %s: the error text has no envelope line: %q", tool, tc.Text)
		}

		return nil, "", &doc
	}

	return encode(t, res.StructuredContent), tc.Text, nil
}

// cliDriver runs the commands of the CLI with --json over the Service of an
// environment.
type cliDriver struct {
	e *testenv.Env
}

func (d *cliDriver) name() string             { return "cli" }
func (d *cliDriver) service() service.Service { return d.e.Service }
func (d *cliDriver) env() *testenv.Env        { return d.e }

func newCLI(t *testing.T) driver {
	t.Helper()

	return newCLIWith(t, testenv.Options{})
}

func newCLIWith(t *testing.T, o testenv.Options) driver {
	t.Helper()

	return &cliDriver{e: newEnv(t, o)}
}

type fixedResolver struct{ svc service.Service }

func (r fixedResolver) Resolve(context.Context, cli.Target) (*cli.Connection, error) {
	return &cli.Connection{Service: r.svc, Workspace: "/ws"}, nil
}

// command is how a Service operation is encoded as a command line (SDD-003
// 7.1): the name, the arguments and what goes on standard input.
// command2argv is the command of a step with the --timeline of the calls that take one (SDD-003 section 1.7).
func command2argv(s step) (name string, argv []string, stdin string, err error) {
	name, argv, stdin, err = commandOf(s)
	if err != nil {
		return name, argv, stdin, err
	}

	var t struct {
		TimelineID string `json:"timeline_id"`
	}

	if len(s.Args) > 0 {
		_ = json.Unmarshal(s.Args, &t)
	}

	if t.TimelineID != "" {
		argv = append(argv, "--timeline", t.TimelineID)
	}

	return name, argv, stdin, nil
}

func commandOf(s step) (name string, argv []string, stdin string, err error) {
	if name, argv, stdin, ok, err := recordingAgentCommand(s); ok {
		return name, argv, stdin, err
	}

	if name, argv, ok, err := recordingCommand(s); ok {
		return name, argv, "", err
	}

	// The writing steps first: their from is a revision number, which the time of a motion range below refuses.
	if name, argv, stdin, ok, err := writingCommand(s); ok {
		return name, argv, stdin, err
	}

	// First: its members are numbers where the generic decoding below reads strings (until).
	if name, argv, ok, err := historyCommand(s); ok {
		return name, argv, "", err
	}

	if name, argv, ok, err := imageHistoryCommand(s); ok {
		return name, argv, "", err
	}

	if name, argv, stdin, ok, err := soundCommand(s); ok {
		return name, argv, stdin, err
	}

	var a struct {
		ProjectID string               `json:"project_id"`
		AssetID   string               `json:"asset_id"`
		JobID     string               `json:"job_id"`
		ID        string               `json:"id"`
		Name      string               `json:"name"`
		Preset    string               `json:"preset"`
		FPS       string               `json:"fps"`
		Detail    string               `json:"detail"`
		State     string               `json:"state"`
		Sections  []string             `json:"sections"`
		Kind      string               `json:"kind"`
		Step      string               `json:"step"`
		Restore   bool                 `json:"restore"`
		Files     []service.ImportFile `json:"files"`
		WaitMS    int                  `json:"wait_ms"`
		Items     []struct {
			Preset string `json:"preset"`
		} `json:"items"`
		Args struct {
			AssetID  string `json:"asset_id"`
			Language string `json:"language"`
			Format   string `json:"format"`
		} `json:"args"`
		BaseRevision *int64 `json:"base_revision"`

		Goal        service.ProjectGoal `json:"goal"`
		TemplateID  string              `json:"template_id"`
		Description string              `json:"description"`
		Fill        json.RawMessage     `json:"fill"`
		Path        string              `json:"path"`
		AssetHash   string              `json:"asset_hash"`
		At          string              `json:"at"`
		From        string              `json:"from"`
		Until       string              `json:"until"`
		TrackID     string              `json:"track_id"`
		RenderKey   string              `json:"render_key"`
		IncludeLog  *bool               `json:"include_log"`
		AsNew       bool                `json:"as_new"`
		DryRun      bool                `json:"dry_run"`
		BrandColors []string            `json:"brand_colors"`
		BrandFonts  []string            `json:"brand_fonts"`

		// ImageModelEdit (epic 30)
		ImageID   string `json:"image_id"`
		Operation string `json:"operation"`
		LayerID   string `json:"layer_id"`

		ConnectionID string `json:"connection_id"`
		Model        string `json:"model"`
		Prompt       string `json:"prompt"`
		System       string `json:"system"`
		MaxTokens    int    `json:"max_tokens"`
		Provider     string `json:"provider"`
		Currency     string `json:"currency"`
		InMicros     *int64 `json:"input_micros_per_mtok"`
		OutMicros    *int64 `json:"output_micros_per_mtok"`
		Refresh      bool   `json:"refresh"`
		Size         string `json:"size"`
		Count        int    `json:"count"`
		Voice        string `json:"voice"`
		Language     string `json:"language"`
		Format       string `json:"format"`
		Seconds      int    `json:"seconds"`
		Aspect       string `json:"aspect"`
		FirstFrame   string `json:"first_frame"`

		ItemID   string `json:"item_id"`
		Title    string `json:"title"`
		Text     string `json:"text"`
		TextKind string `json:"text_kind"`
		Position *int   `json:"position"`

		Answers map[string]string `json:"answers"`
		Replace bool              `json:"replace"`

		Start string `json:"start"`
		End   string `json:"end"`
	}

	if len(s.Args) > 0 {
		if err := json.Unmarshal(s.Args, &a); err != nil {
			return "", nil, "", err
		}
	}

	proj := []string{"--project", a.ProjectID}
	flag := func(k, v string) []string {
		if v == "" {
			return nil
		}

		return []string{"--" + k, v}
	}

	switch s.Call {
	case "AssetList", "AssetGet", "AssetUses", "AssetSetInfo", "AssetTag", "AssetRename", "AssetReveal", "AssetImport",
		"AssetUnlink":
		name, argv, err = assetArgv(s.Call, s.Args)

		return name, argv, "", err
	case "ImageCreate", "ImageList", "ImageDescribe", "ImageEdit", "ImageUndo", "ImageRedo", "ImageExport",
		"ImageImport":
		return imageArgv(s)
	case "ProjectList":
		return "project:list", nil, "", nil
	case "StandaloneVideoList":
		return "video:standalone-list", flag("state", a.State), "", nil
	case "StandaloneVideoCreate":
		argv = slices.Concat(flag("path", a.Path), flag("asset", a.AssetHash), flag("name", a.Name),
			flag("preset", a.Preset), flag("fps", a.FPS), flag("id", a.ID))
		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "video:quick-open", argv, "", nil
	case "ImageOpenFromAsset":
		argv = slices.Concat(flag("asset", a.AssetHash), flag("name", a.Name), flag("preset", a.Preset))
		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "image:quick-open", argv, "", nil
	case "ProjectCreate", "StandalonePromote":
		argv = append(argv, flag("name", a.Name)...)
		argv = append(argv, flag("description", a.Description)...)
		argv = append(argv, flag("specific", a.Goal.Specific)...)
		argv = append(argv, flag("measurable", a.Goal.Measurable)...)
		argv = append(argv, flag("achievable", a.Goal.Achievable)...)
		argv = append(argv, flag("relevant", a.Goal.Relevant)...)
		argv = append(argv, flag("time-bound", a.Goal.TimeBound)...)
		argv = append(argv, flag("due", a.Goal.Due)...)

		if s.Call == "StandalonePromote" {
			if a.DryRun {
				argv = append(argv, "--dry-run")
			}

			return "video:promote", slices.Concat(argv, proj, flag("kind", a.Kind)), "", nil
		}

		return "project:create", slices.Concat(argv, flag("id", a.ID), flag("kind", a.Kind)), "", nil
	case "ProjectGet":
		return "project:show", append(proj, flag("detail", a.Detail)...), "", nil
	case "Edit":
		return "edit", proj, withoutProject(s.Args), nil
	case "HistoryList":
		return "history", proj, "", nil
	case "Undo":
		return "undo", proj, "", nil
	case "Redo":
		return "redo", proj, "", nil
	case "Lint":
		return "lint", proj, "", nil
	case "MediaImport":
		for _, f := range a.Files {
			if f.Path != "" {
				argv = append(argv, f.Path)
			}
		}

		for _, f := range a.Files {
			argv = append(argv, flag("hash", f.Hash)...)
		}

		for _, f := range a.Files {
			argv = append(argv, flag("asset-id", f.AssetID)...)
		}

		argv = append(argv, importFlags(s.Args)...)

		return "media:import", append(argv, proj...), "", nil
	case "MediaList":
		return "media:list", proj, "", nil
	case "MediaInspect":
		argv = append([]string{a.AssetID}, proj...)

		return "media:inspect", append(argv, flag("sections", strings.Join(a.Sections, ","))...), "", nil
	case "JobStart":
		if a.Kind == service.JobTranscribe {
			argv = append(slices.Clone(proj), "--asset", a.Args.AssetID)
			argv = append(argv, flag("language", a.Args.Language)...)

			if a.WaitMS == 0 {
				return "transcribe", append(argv, "--no-wait"), "", nil
			}

			return "transcribe", append(argv, "--wait"), "", nil
		}

		argv = append(slices.Clone(proj), flag("format", a.Args.Format)...)

		if a.WaitMS == 0 {
			return "export", append(argv, "--no-wait"), "", nil
		}

		return "export", argv, "", nil
	case "JobGet":
		return "job:show", []string{a.JobID, "--wait"}, "", nil
	case "JobList":
		return "job:list", append(proj, flag("state", a.State)...), "", nil
	case "TemplateList":
		return "template:list", nil, "", nil
	case "TemplateSave":
		argv = append(slices.Clone(proj), flag("name", a.Name)...)

		return "template:save", append(argv, flag("description", a.Description)...), "", nil
	case "TemplateExport":
		return "template:export", []string{a.TemplateID}, "", nil
	case "TemplateImport":
		return "template:import", []string{a.Path}, "", nil
	case "ProjectBundleExport":
		argv = slices.Clone(proj)
		if a.IncludeLog != nil && !*a.IncludeLog {
			argv = append(argv, "--no-log")
		}

		if a.WaitMS == 0 {
			return "bundle:export", append(argv, "--no-wait"), "", nil
		}

		return "bundle:export", append(argv, "--wait"), "", nil
	case "ProjectBundleImport":
		argv = []string{a.Path}
		if a.AsNew {
			argv = append(argv, "--as-new")
		}

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "bundle:import", argv, "", nil
	case "ProjectOtioExport":
		return "otio:export", append(slices.Clone(proj), flag("out", a.Path)...), "", nil
	case "ProjectOtioImport":
		argv = append([]string{a.Path}, proj...)
		if a.BaseRevision != nil {
			argv = append(argv, "--base-revision", strconv.FormatInt(*a.BaseRevision, 10))
		}

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "otio:import", argv, "", nil
	case "ProjectUpdate":
		argv = append(argv, a.ProjectID)
		argv = append(argv, flag("name", a.Name)...)
		argv = append(argv, flag("description", a.Description)...)
		argv = append(argv, flag("specific", a.Goal.Specific)...)
		argv = append(argv, flag("measurable", a.Goal.Measurable)...)
		argv = append(argv, flag("achievable", a.Goal.Achievable)...)
		argv = append(argv, flag("relevant", a.Goal.Relevant)...)
		argv = append(argv, flag("time-bound", a.Goal.TimeBound)...)
		argv = append(argv, flag("due", a.Goal.Due)...)

		return "project:update", argv, "", nil
	case "ProjectTrash":
		return "project:trash", []string{a.ProjectID}, "", nil
	case "ProjectRestore":
		return "project:restore", []string{a.ProjectID}, "", nil
	case "CommandHelp":
		return "command:help", []string{a.Name}, "", nil
	case "ExportPresetList":
		return "export:presets", nil, "", nil
	case "ExportCheck":
		return "export:check", append(slices.Clone(proj), flag("preset", a.Preset)...), "", nil
	case "ExportBatch":
		argv = slices.Clone(proj)
		for _, it := range a.Items {
			argv = append(argv, flag("preset", it.Preset)...)
		}

		if a.WaitMS == 0 {
			return "export:batch", append(argv, "--no-wait"), "", nil
		}

		return "export:batch", argv, "", nil
	case "MediaTrash":
		return "media:trash", append([]string{a.AssetID}, proj...), "", nil
	case "MediaRestore":
		return "media:restore", append([]string{a.AssetID}, proj...), "", nil
	case "JobCancel":
		return "job:cancel", []string{a.JobID}, "", nil
	case "ViewFrame":
		return "view", append(slices.Clone(proj), flag("at", a.At)...), "", nil
	case "ViewSheet":
		argv = append(slices.Clone(proj), "--mode", "sheet")

		return "view", append(argv, flag("until", a.Until)...), "", nil
	case "AudioMeasure":
		argv = append(slices.Clone(proj), "--mode", "audio")
		argv = append(argv, flag("item", a.ItemID)...)
		argv = append(argv, flag("from", a.Start)...)

		return "view", append(argv, flag("until", a.End)...), "", nil
	case "MotionBrief":
		argv = append(slices.Clone(proj), flag("from", a.From)...)
		argv = append(argv, flag("until", a.Until)...)

		return "motion:brief", append(argv, flag("track", a.TrackID)...), "", nil
	case "MotionCheck":
		argv = append(slices.Clone(proj), flag("asset", a.AssetID)...)
		argv = append(argv, flag("from", a.From)...)
		argv = append(argv, flag("until", a.Until)...)

		return "motion:check", append(argv, flag("track", a.TrackID)...), "", nil
	case "TranscriptView":
		return "transcript:show", append(slices.Clone(proj), flag("asset", a.AssetID)...), "", nil
	case "TranscriptDetectFillers":
		return "transcript:fillers", append(slices.Clone(proj), flag("asset", a.AssetID)...), "", nil
	case "MotionReplace":
		argv = append(slices.Clone(proj), flag("asset", a.AssetID)...)
		argv = append(argv, flag("render-key", a.RenderKey)...)

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "motion:replace", argv, "", nil
	case "Doctor":
		return "doctor", []string{"--full"}, "", nil
	case "FontList":
		return "fonts", nil, "", nil
	case "FontImport":
		return "font:import", []string{a.Path}, "", nil
	case "BrandKitGet":
		return "brand:show", nil, "", nil
	case "BrandKitSet":
		return "brand:set", []string{"--kit", "-"}, string(s.Args), nil
	case "ConnectionList":
		return "connection:list", nil, "", nil
	case "ConnectionGet":
		return "connection:show", []string{a.ID}, "", nil
	case "ConnectionRemove":
		return "connection:remove", []string{a.ID}, "", nil
	case "ConnectionTest":
		return "connection:test", []string{a.ID}, "", nil
	case "WebhookEventList":
		return "webhook:events", nil, "", nil
	case "WebhookList":
		return "webhook:list", nil, "", nil
	case "WebhookGet":
		return "webhook:show", []string{a.ID}, "", nil
	case "WebhookRemove":
		return "webhook:remove", []string{a.ID}, "", nil
	case "WebhookRotateSecret":
		return "webhook:rotate-secret", []string{a.ID}, "", nil
	case "WebhookTest":
		return "webhook:test", []string{a.ID}, "", nil
	case "WebhookDeliveryList":
		return "webhook:deliveries", []string{a.ID}, "", nil
	case "WebhookRedeliver":
		var w service.WebhookRedeliverRequest
		if err := json.Unmarshal(s.Args, &w); err != nil {
			return "", nil, "", err
		}

		return "webhook:redeliver", []string{w.ID, w.DeliveryID}, "", nil
	case "WebhookCreate":
		var w service.WebhookCreateRequest
		if err := json.Unmarshal(s.Args, &w); err != nil {
			return "", nil, "", err
		}

		return "webhook:add", []string{
			"--name", w.Name, "--endpoint", w.URL, "--events", strings.Join(w.Events, ","),
		}, "", nil
	case "WebhookUpdate":
		var w service.WebhookUpdateRequest
		if err := json.Unmarshal(s.Args, &w); err != nil {
			return "", nil, "", err
		}

		argv := []string{w.ID}
		if w.Name != nil {
			argv = append(argv, "--name", *w.Name)
		}

		if w.URL != nil {
			argv = append(argv, "--endpoint", *w.URL)
		}

		if w.Events != nil {
			argv = append(argv, "--events", strings.Join(*w.Events, ","))
		}

		if w.Enabled != nil && *w.Enabled {
			argv = append(argv, "--enable")
		} else if w.Enabled != nil {
			argv = append(argv, "--disable")
		}

		return "webhook:update", argv, "", nil
	case "ConnectionCreate":
		var c service.ConnectionCreateRequest
		if err := json.Unmarshal(s.Args, &c); err != nil {
			return "", nil, "", err
		}

		return "connection:add", []string{
			"--kind", c.Kind, "--label", c.Label, "--endpoint", c.Endpoint, "--accepts", strings.Join(c.Accepts, ","),
			"--hosts", strings.Join(c.Hosts, ","),
		}, c.Secret, nil
	case "AgentProfileList":
		return "agent:profiles", nil, "", nil
	case "ChatSessionList":
		return "chat:sessions", flag("project", a.ProjectID), "", nil
	case "ChatSessionGet":
		return "chat:session", []string{a.ID}, "", nil
	case "ChatTranscriptGet":
		return "chat:transcript", []string{a.ID}, "", nil
	case "ChatActivityGet":
		return "chat:activity", []string{a.ID}, "", nil
	case "InboxList":
		return "inbox:list", nil, "", nil
	case "SocialNetworkList":
		return "social:network:list", nil, "", nil
	case "SocialAccountList":
		return "social:account:list", nil, "", nil
	case "SocialConnectBegin":
		var r service.SocialConnectBeginRequest
		if err := json.Unmarshal(s.Args, &r); err != nil {
			return "", nil, "", err
		}

		return "social:connect", slices.Concat(
			[]string{"--network", r.Network, "--redirect-uri", r.RedirectURI}, flag("client-id", r.ClientID),
			flag("label", r.Label), flag("connection", r.ConnectionID),
		), r.ClientSecret, nil
	case "PublishValidate", "PublishNow":
		var r service.PublishNowRequest
		if err := json.Unmarshal(s.Args, &r); err != nil {
			return "", nil, "", err
		}

		name := "publish:validate"
		if s.Call == "PublishNow" {
			name = "publish:now"
		}

		argv := slices.Concat(proj, flag("connection", r.ConnectionID), flag("export", r.Export),
			flag("thumbnail", r.Thumbnail), flag("title", r.Title), flag("description", r.Description),
			flag("tags", strings.Join(r.Tags, ",")), flag("visibility", r.Visibility))
		if r.MadeForKids != nil {
			argv = append(argv, "--made-for-kids", map[bool]string{true: "yes", false: "no"}[*r.MadeForKids])
		}

		return name, argv, "", nil
	case "PublishStatus":
		return "publish:status", []string{a.JobID}, "", nil
	case "PublicationCreate", "PublicationGet", "PublicationList", "PublicationUpdate", "PublicationSchedule",
		"PublicationSendNow", "PublicationRetry", "PublicationCancel", "PublicationDuplicate", "CalendarPlan",
		"CalendarDaySet", "CalendarQuietSet", "CalendarSlotSave", "CalendarSlotDelete", "CalendarExport":
		return publicationCommand(s)
	case "ApprovalList":
		return "approval:list", slices.Concat(flag("state", a.State), flag("project", a.ProjectID)), "", nil
	case "ApprovalGet":
		return "approval:show", []string{a.ID}, "", nil
	case "ApprovalDecide":
		var d service.ApprovalDecideRequest
		if err := json.Unmarshal(s.Args, &d); err != nil {
			return "", nil, "", err
		}

		return "approval:decide", slices.Concat([]string{d.ID, "--" + d.Decision}, flag("reason", d.Reason)), "", nil
	case "ApprovalRuleList":
		return "approval:rule:list", nil, "", nil
	case "ApprovalRuleSet":
		var r service.ApprovalRuleSetRequest
		if err := json.Unmarshal(s.Args, &r); err != nil {
			return "", nil, "", err
		}

		return "approval:rule:set", slices.Concat(
			[]string{"--kind", r.Kind}, flag("id", r.ID), flag("connection", r.ConnectionID),
			flag("project", r.ProjectID), flag("currency", r.Currency),
		), "", nil
	case "ApprovalRuleRemove":
		return "approval:rule:remove", []string{a.ID}, "", nil
	case "CostSummary":
		return "cost:show", nil, "", nil
	case "CostCeilingSet":
		var c service.CostCeilingSetRequest
		if err := json.Unmarshal(s.Args, &c); err != nil {
			return "", nil, "", err
		}

		return "cost:ceiling", slices.Concat([]string{"--currency", c.Currency}, flag("project", c.ProjectID)), "", nil
	case "ProviderList":
		return "provider:list", nil, "", nil
	case "ProviderModels":
		argv = []string{a.ConnectionID}
		if a.Refresh {
			argv = append(argv, "--refresh")
		}

		return "provider:models", argv, "", nil
	case "ProviderPriceSet":
		argv = slices.Concat(
			[]string{"--provider", a.Provider, "--model", a.Model}, flag("currency", a.Currency),
		)

		if a.InMicros != nil {
			argv = append(argv, "--price-in", strconv.FormatInt(*a.InMicros, 10))
		}

		if a.OutMicros != nil {
			argv = append(argv, "--price-out", strconv.FormatInt(*a.OutMicros, 10))
		}

		return "provider:price", argv, "", nil
	case "TextGenerate":
		argv = slices.Concat(
			proj, []string{"--connection", a.ConnectionID, "--model", a.Model, "--prompt", a.Prompt},
			flag("system", a.System),
		)

		if a.MaxTokens > 0 {
			argv = append(argv, "--max-tokens", strconv.Itoa(a.MaxTokens))
		}

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "text:generate", argv, "", nil
	case "ImageGenerate":
		argv = slices.Concat(
			proj, []string{"--connection", a.ConnectionID, "--model", a.Model, "--prompt", a.Prompt},
			flag("size", a.Size),
		)

		if a.Count > 0 {
			argv = append(argv, "--count", strconv.Itoa(a.Count))
		}

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "image:generate", argv, "", nil
	case "ImageModelEdit":
		argv = slices.Concat(
			proj, []string{
				"--image", a.ImageID, "--operation", a.Operation, "--connection", a.ConnectionID, "--model", a.Model,
			},
			flag("layer", a.LayerID), flag("prompt", a.Prompt), flag("size", a.Size),
		)

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "image:model-edit", argv, "", nil
	case "VideoGenerate":
		argv = slices.Concat(
			proj, []string{"--connection", a.ConnectionID, "--model", a.Model, "--prompt", a.Prompt},
			flag("aspect", a.Aspect), flag("first-frame", a.FirstFrame),
		)

		if a.Seconds > 0 {
			argv = append(argv, "--seconds", strconv.Itoa(a.Seconds))
		}

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "video:generate", argv, "", nil
	case "VoiceGenerate":
		argv = slices.Concat(
			proj, []string{"--connection", a.ConnectionID, "--model", a.Model, "--voice", a.Voice, "--text", a.Text},
			flag("language", a.Language), flag("format", a.Format),
		)

		if a.DryRun {
			argv = append(argv, "--dry-run")
		}

		return "voice:generate", argv, "", nil
	case "VoiceList":
		return "voice:list", []string{a.ConnectionID}, "", nil
	case "AuditList":
		return "audit", flag("project", a.ProjectID), "", nil
	case "ActivityList":
		return "activity", flag("project", a.ProjectID), "", nil
	case "ToolsInstall":
		return "tools:install", append([]string{a.Name}, "--yes"), "", nil
	case "ProjectDescribe":
		return "project:describe", []string{a.ProjectID}, "", nil
	case "ProjectDuplicate":
		return "project:duplicate", append([]string{a.ProjectID}, flag("name", a.Name)...), "", nil
	case "ProjectItemAdd":
		argv = append(slices.Clone(proj), "--kind", a.Kind, "--title", a.Title)
		argv = append(argv, flag("preset", a.Preset)...)
		argv = append(argv, flag("text-kind", a.TextKind)...)

		if a.Position != nil {
			argv = append(argv, "--position", strconv.Itoa(*a.Position))
		}

		if a.Text != "" {
			return "item:add", append(argv, "--text", "-"), a.Text, nil
		}

		return "item:add", argv, "", nil
	case "ProjectItemMove":
		position := 0
		if a.Position != nil {
			position = *a.Position
		}

		return "item:move", append([]string{a.ItemID, "--position", strconv.Itoa(position)}, proj...), "", nil
	case "ProjectItemRename":
		return "item:rename", append([]string{a.ItemID, "--title", a.Title}, proj...), "", nil
	case "ProjectItemTrash":
		return "item:trash", append([]string{a.ItemID}, proj...), "", nil
	case "ProjectItemRestore":
		return "item:restore", append([]string{a.ItemID}, proj...), "", nil
	case "ProjectStepSkip":
		argv = []string{a.ProjectID, a.Step}

		if a.Restore {
			argv = append(argv, "--restore")
		}

		return "project:step", argv, "", nil
	case "BriefGet":
		return "brief:show", proj, "", nil
	case "BriefSet":
		return "brief:set", append(slices.Clone(proj), "--text", "-"), a.Text, nil
	case "BriefingQuestions":
		return "briefing:questions", append(flag("project", a.ProjectID), flag("kind", a.Kind)...), "", nil
	case "BriefingAnswer":
		raw, err := json.Marshal(a.Answers)
		if err != nil {
			return "", nil, "", err
		}

		argv = append(slices.Clone(proj), "--answers", "-")
		argv = append(argv, flag("kind", a.Kind)...)

		if a.Replace {
			argv = append(argv, "--replace")
		}

		return "briefing:answer", argv, string(raw), nil
	case "TemplateInstantiate":
		argv = append([]string{a.TemplateID}, flag("name", a.Name)...)
		argv = append(argv, flag("id", a.ID)...)

		for _, c := range a.BrandColors {
			argv = append(argv, "--brand-color", c)
		}

		for _, f := range a.BrandFonts {
			argv = append(argv, "--brand-font", f)
		}

		if len(a.Fill) == 0 {
			return "template:new", argv, "", nil
		}

		return "template:new", append(argv, "--fill", "-"), string(a.Fill), nil
	}

	if name, argv, stdin, ok, err := libraryCommand(s); ok {
		return name, argv, stdin, err
	}

	return "", nil, "", fmt.Errorf("no command for %s", s.Call)
}

func (d *cliDriver) do(t *testing.T, s step) (json.RawMessage, string, *service.ErrorDocument) {
	t.Helper()

	name, argv, stdin, err := command2argv(s)
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer

	rt := &cli.Runtime{
		Stdin: strings.NewReader(stdin), Stdout: &stdout, Stderr: &stderr,
		Getenv: func(string) string { return "" }, Getwd: func() (string, error) { return t.TempDir(), nil },
		Resolver: fixedResolver{svc: d.e.Service},
	}

	argv = withJSONFlags(name, argv)

	code := rt.Execute(t.Context(), name, argv)

	return cliOutcome(t, name, code, stdout.Bytes(), stderr.String())
}

// cliOutcome reads what a command left behind: the exit code, standard output
// (one JSON document) and standard error (empty in --json mode).
func cliOutcome(
	t *testing.T, name string, code int, stdout []byte, stderr string,
) (json.RawMessage, string, *service.ErrorDocument) {
	t.Helper()

	if stderr != "" {
		t.Fatalf("cli %s: standard error is not empty in --json mode: %q", name, stderr)
	}

	if code == cli.ExitOK {
		raw := bytes.TrimSpace(stdout)

		var m struct {
			Text string `json:"text"`
		}

		_ = json.Unmarshal(raw, &m)

		return raw, m.Text, nil
	}

	// A job that ended failed or cancelled is a result, not an error: the command
	// prints the job and exits 1 (SDD-003 section 5.1).
	var job struct {
		Code  string `json:"code"`
		State string `json:"state"`
		Text  string `json:"text"`
	}

	if json.Unmarshal(stdout, &job) == nil && job.Code == "" && code == cli.ExitFailure &&
		(job.State == service.JobFailed || job.State == service.JobCancelled) {
		return bytes.TrimSpace(stdout), job.Text, nil
	}

	// An import in which files failed is a result too: the batch prints its entries and
	// exits 1 (VV-004).
	var batch struct {
		Code   string `json:"code"`
		Failed int    `json:"failed"`
		Text   string `json:"text"`
	}

	if json.Unmarshal(stdout, &batch) == nil && batch.Code == "" && code == cli.ExitFailure && batch.Failed > 0 {
		return bytes.TrimSpace(stdout), batch.Text, nil
	}

	var doc service.ErrorDocument
	if err := json.Unmarshal(stdout, &doc); err != nil || doc.Code == "" {
		t.Fatalf("cli %s: exit %d with no error document: %q", name, code, stdout)
	}

	if want := expectedExit(doc); code != want {
		t.Errorf("cli %s: exit %d for %s, want %d", name, code, doc.Code, want)
	}

	return nil, "", &doc
}

// withJSONFlags is what every driver adds to a command line.
func withJSONFlags(name string, argv []string) []string {
	argv = append(argv, "--json", "--actor", actor)
	if name == "edit" {
		argv = append(argv, "--ops", "-")
	}

	return argv
}

func expectedExit(doc service.ErrorDocument) int {
	if doc.Retryable {
		return cli.ExitTransient
	}

	return cli.ExitFailure
}

// withoutProject is the batch object of the edit input form: the project is a
// flag on the command line.
func withoutProject(args json.RawMessage) string {
	var m map[string]json.RawMessage

	_ = json.Unmarshal(args, &m)
	delete(m, "project_id")
	delete(m, "timeline_id")

	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}

	return string(raw)
}

// imageActions are the actions of the image tool, by the Service operation they stand for.
var imageActions = map[string]string{
	"ImageCreate": "create", "ImageList": "list", "ImageDescribe": "show", "ImageEdit": "edit", "ImageUndo": "undo",
	"ImageRedo": "redo", "ImageExport": "export", "ImageImport": "import",
}

// imageArgv encodes an image operation as the command line of the CLI (SDD-021 section 11).
func imageArgv(s step) (name string, argv []string, stdin string, err error) {
	var a map[string]any

	if len(s.Args) > 0 {
		if err := json.Unmarshal(s.Args, &a); err != nil {
			return "", nil, "", err
		}
	}

	str := func(k string) string {
		v, _ := a[k].(string)

		return v
	}

	num := func(k string) string {
		if f, ok := a[k].(float64); ok {
			return strconv.Itoa(int(f))
		}

		return ""
	}

	add := func(flag, v string) {
		if v != "" {
			argv = append(argv, "--"+flag, v)
		}
	}

	switch s.Call {
	case "ImageCreate":
		add("preset", str("preset"))
		add("width", num("width"))
		add("height", num("height"))
		add("name", str("name"))
		add("background", str("background"))
		add("from-template", str("template_id"))
		add("id", str("id"))

		if b, _ := a["template"].(bool); b {
			argv = append(argv, "--template")
		}

		if v, ok := a["values"]; ok {
			raw, merr := json.Marshal(v)
			if merr != nil {
				return "", nil, "", merr
			}

			argv, stdin = append(argv, "--values", "-"), string(raw)
		}

		return "image:create", argv, stdin, nil
	case "ImageList":
		add("templates", str("templates"))

		return "image:list", argv, "", nil
	case "ImageDescribe":
		return "image:show", []string{str("image_id")}, "", nil
	case "ImageEdit":
		return "image:edit", []string{str("image_id"), "--ops", "-"}, withoutKey(s.Args, "image_id"), nil
	case "ImageUndo", "ImageRedo":
		argv = []string{str("image_id")}
		if b, _ := a["dry_run"].(bool); b {
			argv = append(argv, "--dry-run")
		}

		return "image:" + strings.ToLower(strings.TrimPrefix(s.Call, "Image")), argv, "", nil
	case "ImageImport":
		add("path", str("path"))
		add("hash", str("hash"))
		add("id", str("image_id"))
		add("name", str("name"))
		add("preset", str("preset"))
		add("width", num("width"))
		add("height", num("height"))
		add("base", num("base_revision"))
		add("key", str("idempotency_key"))

		if b, _ := a["dry_run"].(bool); b {
			argv = append(argv, "--dry-run")
		}

		return "image:import", argv, "", nil
	}

	argv = []string{str("image_id")}
	add("format", str("format"))
	add("quality", num("quality"))
	add("preset", str("preset"))
	add("width", num("width"))
	add("height", num("height"))

	return "image:export", argv, "", nil
}

// withoutKey is the arguments of a step without one member, as the JSON of the standard input of a batch.
func withoutKey(args json.RawMessage, key string) string {
	var m map[string]json.RawMessage

	_ = json.Unmarshal(args, &m)
	delete(m, key)

	raw, err := json.Marshal(m)
	if err != nil {
		return ""
	}

	return string(raw)
}

// projectCreateJSON is the argument object of a valid ProjectCreate step for id and name (epic 56: the description
// and the goal are required).
func projectCreateJSON(id, name string) string {
	raw, err := json.Marshal(map[string]any{
		"id": id, "name": testproject.ValidName(name), "description": testproject.Description, "goal": testproject.Goal,
	})
	if err != nil {
		panic(err)
	}

	return string(raw)
}
