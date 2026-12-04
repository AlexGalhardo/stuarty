package nativebridge

import (
	"context"
	"encoding/json"
	"os/exec"
	"runtime"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/desktop/shell"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/account"
)

type pickFilesRequest struct {
	Title  string `json:"title,omitempty"`
	Filter string `json:"filter,omitempty"`
	Multi  bool   `json:"multi,omitempty"`
}

type pickFilesResult struct {
	Paths []string `json:"paths"`
}

type assetRevealResponse struct {
	Display  string `json:"display"`
	Revealed bool   `json:"revealed"`
}

func (s *session) call(ctx context.Context, method, payload string) []string {
	if s.owner == nil {
		return []string{"error", command.CodeInvalidState}
	}
	if s.owner.Account.State() != account.StateUnlocked {
		return []string{"error", service.CodeLocked}
	}

	uiCtx := service.WithCaller(ctx, service.Caller{
		Actor:   "local:ui",
		Scopes:  service.AllScopes,
		Browser: true,
	})

	result, handled, err := s.dispatchCall(uiCtx, method, payload)
	if !handled {
		return []string{"error", command.CodeValidation}
	}
	if err != nil {
		return failure(err)
	}
	encoded, merr := json.Marshal(result)
	if merr != nil {
		return []string{"error", command.CodeInternal}
	}
	return []string{"ok", string(encoded)}
}

func (s *session) dispatchCall(ctx context.Context, method, payload string) (any, bool, error) {
	if res, ok, err := s.callProjects(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callAssets(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callWriting(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callStudioMisc(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callVideoEditor(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callImageEditor(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callSoundEditor(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callPlatform(ctx, method, payload); ok {
		return res, true, err
	}
	return s.callSystem(ctx, method, payload)
}

func decodeJSON[T any](payload string) (T, error) {
	var req T
	if payload == "" || payload == "{}" {
		return req, nil
	}
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return req, &service.Error{Code: command.CodeValidation, Message: "invalid JSON payload"}
	}
	return req, nil
}

func runRPC[Req, Res any](payload string, fn func(Req) (Res, error)) (any, bool, error) {
	req, err := decodeJSON[Req](payload)
	if err != nil {
		return nil, true, err
	}
	res, err := fn(req)
	return res, true, err
}

func (s *session) callProjects(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "project.list":
		return runRPC(payload, func(r service.ProjectListRequest) (*service.ProjectListResult, error) {
			return svc.ProjectList(ctx, r)
		})
	case "project.create":
		return runRPC(payload, func(r service.ProjectCreateRequest) (*service.ProjectCreateResult, error) {
			return svc.ProjectCreate(ctx, r)
		})
	case "project.get":
		return runRPC(payload, func(r service.ProjectGetRequest) (*service.ProjectGetResult, error) {
			return svc.ProjectGet(ctx, r)
		})
	case "project.describe":
		return runRPC(payload, func(r service.ProjectDescribeRequest) (*service.ProjectDescribeResult, error) {
			return svc.ProjectDescribe(ctx, r)
		})
	case "project.update":
		return runRPC(payload, func(r service.ProjectUpdateRequest) (*service.ProjectUpdateResult, error) {
			return svc.ProjectUpdate(ctx, r)
		})
	case "project.trash":
		return runRPC(payload, func(r service.ProjectTrashRequest) (*service.ProjectStateResult, error) {
			return svc.ProjectTrash(ctx, r)
		})
	case "project.restore":
		return runRPC(payload, func(r service.ProjectTrashRequest) (*service.ProjectStateResult, error) {
			return svc.ProjectRestore(ctx, r)
		})
	case "project.duplicate":
		return runRPC(payload, func(r service.ProjectDuplicateRequest) (*service.ProjectCreateResult, error) {
			return svc.ProjectDuplicate(ctx, r)
		})
	case "project.step_skip":
		return runRPC(payload, func(r service.ProjectStepSkipRequest) (*service.ProjectStepSkipResult, error) {
			return svc.ProjectStepSkip(ctx, r)
		})
	case "project.item_add":
		return runRPC(payload, func(r service.ProjectItemAddRequest) (*service.ProjectItemResult, error) {
			return svc.ProjectItemAdd(ctx, r)
		})
	case "project.item_rename":
		return runRPC(payload, func(r service.ProjectItemRenameRequest) (*service.ProjectItemResult, error) {
			return svc.ProjectItemRename(ctx, r)
		})
	case "project.item_trash":
		return runRPC(payload, func(r service.ProjectItemTrashRequest) (*service.ProjectItemResult, error) {
			return svc.ProjectItemTrash(ctx, r)
		})
	case "project.item_restore":
		return runRPC(payload, func(r service.ProjectItemTrashRequest) (*service.ProjectItemResult, error) {
			return svc.ProjectItemRestore(ctx, r)
		})
	default:
		return s.callBriefing(ctx, method, payload)
	}
}

func (s *session) callBriefing(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "brief.get":
		return runRPC(payload, func(r service.BriefGetRequest) (*service.BriefResult, error) {
			return svc.BriefGet(ctx, r)
		})
	case "brief.set":
		return runRPC(payload, func(r service.BriefSetRequest) (*service.BriefResult, error) {
			return svc.BriefSet(ctx, r)
		})
	case "briefing.questions":
		return runRPC(payload, func(r service.BriefingQuestionsRequest) (*service.BriefingQuestionsResult, error) {
			return svc.BriefingQuestions(ctx, r)
		})
	case "briefing.answer":
		return runRPC(payload, func(r service.BriefingAnswerRequest) (*service.BriefResult, error) {
			return svc.BriefingAnswer(ctx, r)
		})
	default:
		return nil, false, nil
	}
}

func (s *session) callAssets(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "asset.list":
		return runRPC(payload, func(r service.AssetListRequest) (*service.AssetListResult, error) {
			return svc.AssetList(ctx, r)
		})
	case "asset.get":
		return runRPC(payload, func(r service.AssetRef) (*service.AssetResult, error) {
			return svc.AssetGet(ctx, r)
		})
	case "asset.uses":
		return runRPC(payload, func(r service.AssetUsesRequest) (*service.AssetUsesResult, error) {
			return svc.AssetUses(ctx, r)
		})
	case "asset.import":
		return runRPC(payload, func(r service.AssetImportRequest) (*service.AssetImportResult, error) {
			return svc.AssetImport(ctx, r)
		})
	case "asset.rename":
		return runRPC(payload, func(r service.AssetRenameRequest) (*service.AssetResult, error) {
			return svc.AssetRename(ctx, r)
		})
	case "asset.tag":
		return runRPC(payload, func(r service.AssetTagRequest) (*service.AssetResult, error) {
			return svc.AssetTag(ctx, r)
		})
	case "asset.set_info":
		return runRPC(payload, func(r service.AssetSetInfoRequest) (*service.AssetResult, error) {
			return svc.AssetSetInfo(ctx, r)
		})
	case "asset.unlink":
		return runRPC(payload, func(r service.AssetUnlinkRequest) (*service.AssetUnlinkResult, error) {
			return svc.AssetUnlink(ctx, r)
		})
	case "asset.reveal":
		return runRPC(payload, func(r service.AssetRevealRequest) (*assetRevealResponse, error) {
			res, err := svc.AssetReveal(ctx, r)
			if err != nil {
				return nil, err
			}
			if err := s.revealStoredFile(res.Path); err != nil {
				return nil, &service.Error{Code: command.CodeInternal, Message: err.Error()}
			}
			return &assetRevealResponse{Display: res.Display, Revealed: true}, nil
		})
	default:
		return nil, false, nil
	}
}

func (s *session) callWriting(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "text.list":
		return runRPC(payload, func(r service.TextListRequest) (*service.TextListResult, error) {
			return svc.TextList(ctx, r)
		})
	case "text.get":
		return runRPC(payload, func(r service.TextGetRequest) (*service.TextGetResult, error) {
			return svc.TextGet(ctx, r)
		})
	case "text.write":
		return runRPC(payload, func(r service.TextWriteRequest) (*service.TextWriteResult, error) {
			return svc.TextWrite(ctx, r)
		})
	case "text.revisions":
		return runRPC(payload, func(r service.TextRevisionsRequest) (*service.TextRevisionsResult, error) {
			return svc.TextRevisions(ctx, r)
		})
	case "text.revert":
		return runRPC(payload, func(r service.TextRevertRequest) (*service.TextWriteResult, error) {
			return svc.TextRevert(ctx, r)
		})
	case "text.draft":
		return runRPC(payload, func(r service.TextDraftRequest) (*service.Job, error) {
			return svc.TextDraft(ctx, r)
		})
	case "caption.validate":
		return runRPC(payload, func(r service.CaptionValidateRequest) (*service.CaptionValidateResult, error) {
			return svc.CaptionValidate(ctx, r)
		})
	case "script.estimate":
		return runRPC(payload, func(r service.ScriptEstimateRequest) (*service.ScriptEstimateResult, error) {
			return svc.ScriptEstimate(ctx, r)
		})
	case "post.check":
		return runRPC(payload, func(r service.PostCheckRequest) (*service.PostCheckResult, error) {
			return svc.PostCheck(ctx, r)
		})
	default:
		return nil, false, nil
	}
}

func (s *session) callStudioMisc(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "brandkit.get":
		return runRPC(payload, func(r service.BrandKitGetRequest) (*service.BrandKit, error) {
			return svc.BrandKitGet(ctx, r)
		})
	case "brandkit.set":
		return runRPC(payload, func(r service.BrandKitSetRequest) (*service.BrandKit, error) {
			return svc.BrandKitSet(ctx, r)
		})
	case "activity.list":
		return runRPC(payload, func(r service.ActivityListRequest) (*service.ActivityListResult, error) {
			return svc.ActivityList(ctx, r)
		})
	case "media.plan_window":
		return runRPC(payload, func(r service.PlanWindowRequest) (*service.PlanWindowResult, error) {
			return svc.PlanWindow(ctx, r)
		})
	case "media.view_frame":
		return runRPC(payload, func(r service.ViewFrameRequest) (*service.ViewResult, error) {
			return svc.ViewFrame(ctx, r)
		})
	case "dialog.pick_files":
		return runRPC(payload, func(r pickFilesRequest) (*pickFilesResult, error) {
			picker := s.pickFilesFn
			if picker == nil {
				picker = pickFilesOS
			}
			paths, err := picker(r.Title, r.Filter, r.Multi)
			if err != nil {
				return nil, &service.Error{Code: command.CodeInternal, Message: err.Error()}
			}
			if paths == nil {
				paths = []string{}
			}
			return &pickFilesResult{Paths: paths}, nil
		})
	default:
		return nil, false, nil
	}
}

func (s *session) revealStoredFile(path string) error {
	if s.revealFn != nil {
		return s.revealFn(path)
	}
	r := shell.Revealer{
		GOOS: runtime.GOOS,
		Root: shell.MediaRoot(string(s.owner.Dir)),
		Start: func(name string, args []string) error {
			return exec.CommandContext(context.Background(), name, args...).Start()
		},
	}
	return r.Reveal(path)
}
