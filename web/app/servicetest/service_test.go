package servicetest

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/testproject"
)

// SDD-007 T-05.
func TestSecurity_T05_ServiceRejectsMissingCaller(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	ctx := context.Background()

	const id = "aud_0000000001"

	checks := map[string]func() error{
		"ProjectList":   func() error { _, err := e.svc.ProjectList(ctx, service.ProjectListRequest{}); return err },
		"ProjectCreate": func() error { _, err := testproject.CreateWithTimeline(ctx, e.svc, "x"); return err },
		"ProjectUpdate": func() error {
			_, err := e.svc.ProjectUpdate(ctx, service.ProjectUpdateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectGet": func() error {
			_, err := e.svc.ProjectGet(ctx, service.ProjectGetRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectTrash": func() error {
			_, err := e.svc.ProjectTrash(ctx, service.ProjectTrashRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectRestore": func() error {
			_, err := e.svc.ProjectRestore(ctx, service.ProjectTrashRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"Edit": func() error { _, err := e.svc.Edit(ctx, service.EditRequest{ProjectID: "prj_0000000001"}); return err },
		"HistoryList": func() error {
			_, err := e.svc.HistoryList(ctx, service.HistoryListRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"CommandHelp": func() error { _, err := e.svc.CommandHelp(ctx, service.CommandHelpRequest{}); return err },
		"HistoryRevert": func() error {
			_, err := e.svc.HistoryRevert(ctx, service.HistoryRevertRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"HistoryDiff": func() error {
			_, err := e.svc.HistoryDiff(ctx, service.HistoryDiffRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"CheckpointCreate": func() error {
			_, err := e.svc.CheckpointCreate(ctx, service.CheckpointCreateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"CheckpointList": func() error {
			_, err := e.svc.CheckpointList(ctx, service.CheckpointListRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"CheckpointRename": func() error {
			_, err := e.svc.CheckpointRename(ctx, service.CheckpointRenameRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"CheckpointRemove": func() error {
			_, err := e.svc.CheckpointRemove(ctx, service.CheckpointRemoveRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"Undo": func() error { _, err := e.svc.Undo(ctx, service.UndoRequest{ProjectID: "prj_0000000001"}); return err },
		"Redo": func() error { _, err := e.svc.Redo(ctx, service.UndoRequest{ProjectID: "prj_0000000001"}); return err },
		"Lint": func() error { _, err := e.svc.Lint(ctx, service.LintRequest{ProjectID: "prj_0000000001"}); return err },
		"MediaImport": func() error {
			_, err := e.svc.MediaImport(ctx, service.MediaImportRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"MediaInspect": func() error {
			_, err := e.svc.MediaInspect(ctx, service.MediaInspectRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"MediaTrash": func() error {
			_, err := e.svc.MediaTrash(ctx, service.MediaTrashRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"MediaRestore": func() error {
			_, err := e.svc.MediaRestore(ctx, service.MediaTrashRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"MediaList": func() error {
			_, err := e.svc.MediaList(ctx, service.MediaListRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"JobStart": func() error {
			_, err := e.svc.JobStart(ctx, service.JobStartRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ExportPresetList": func() error {
			_, err := e.svc.ExportPresetList(ctx, service.ExportPresetListRequest{Codecs: true})
			return err
		},
		"ExportCheck": func() error {
			_, err := e.svc.ExportCheck(ctx, service.ExportCheckRequest{ProjectID: "prj_0000000001", Preset: "tiktok"})
			return err
		},
		"AudioMeasure": func() error {
			_, err := e.svc.AudioMeasure(ctx, service.AudioMeasureRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ExportBatch": func() error {
			_, err := e.svc.ExportBatch(ctx, service.ExportBatchRequest{
				ProjectID: "prj_0000000001", Items: []service.ExportBatchItem{{Preset: "tiktok"}},
			})
			return err
		},
		"JobGet": func() error { _, err := e.svc.JobGet(ctx, service.JobGetRequest{JobID: "job_0000000001"}); return err },
		"TemplateList": func() error {
			_, err := e.svc.TemplateList(ctx, service.TemplateListRequest{})
			return err
		},
		"TemplateSave": func() error {
			_, err := e.svc.TemplateSave(ctx, service.TemplateSaveRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"TemplateInstantiate": func() error {
			_, err := e.svc.TemplateInstantiate(ctx, service.TemplateInstantiateRequest{TemplateID: "tpl_0000000001"})
			return err
		},
		"TemplateExport": func() error {
			_, err := e.svc.TemplateExport(ctx, service.TemplateRef{TemplateID: "tpl_0000000001"})
			return err
		},
		"ProjectBundleExport": func() error {
			_, err := e.svc.ProjectBundleExport(ctx, service.ProjectBundleExportRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectBundleImport": func() error {
			_, err := e.svc.ProjectBundleImport(ctx, service.ProjectBundleImportRequest{Path: "/x"})
			return err
		},
		"ProjectOtioExport": func() error {
			_, err := e.svc.ProjectOtioExport(ctx, service.ProjectOtioExportRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectOtioImport": func() error {
			_, err := e.svc.ProjectOtioImport(
				ctx,
				service.ProjectOtioImportRequest{ProjectID: "prj_0000000001", Path: "/x"},
			)
			return err
		},
		"ImageCreate": func() error {
			_, err := e.svc.ImageCreate(ctx, service.ImageCreateRequest{Width: 10, Height: 10})
			return err
		},
		"ImageList": func() error {
			_, err := e.svc.ImageList(ctx, service.ImageListRequest{})
			return err
		},
		"ImageDescribe": func() error {
			_, err := e.svc.ImageDescribe(ctx, service.ImageDescribeRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageEdit": func() error {
			_, err := e.svc.ImageEdit(ctx, service.ImageEditRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageUndo": func() error {
			_, err := e.svc.ImageUndo(ctx, service.ImageStepRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageRedo": func() error {
			_, err := e.svc.ImageRedo(ctx, service.ImageStepRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageRevert": func() error {
			_, err := e.svc.ImageRevert(ctx, service.ImageRevertRequest{ImageID: "img_0000000001", Revision: 1})
			return err
		},
		"ImageDiff": func() error {
			_, err := e.svc.ImageDiff(ctx, service.ImageDiffRequest{ImageID: "img_0000000001", From: 1})
			return err
		},
		"ImageCheckpointCreate": func() error {
			_, err := e.svc.ImageCheckpointCreate(
				ctx,
				service.ImageCheckpointCreateRequest{ImageID: "img_0000000001", Name: "x"},
			)
			return err
		},
		"ImageCheckpointList": func() error {
			_, err := e.svc.ImageCheckpointList(ctx, service.ImageCheckpointListRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageCheckpointRename": func() error {
			_, err := e.svc.ImageCheckpointRename(
				ctx,
				service.ImageCheckpointRenameRequest{ImageID: "img_0000000001", Name: "x", NewName: "y"},
			)
			return err
		},
		"ImageCheckpointRemove": func() error {
			_, err := e.svc.ImageCheckpointRemove(
				ctx,
				service.ImageCheckpointRemoveRequest{ImageID: "img_0000000001", Name: "x"},
			)
			return err
		},
		"ImageExport": func() error {
			_, err := e.svc.ImageExport(ctx, service.ImageExportRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageImport": func() error {
			_, err := e.svc.ImageImport(ctx, service.ImageImportRequest{Hash: "sha256:" + strings.Repeat("a", 64)})
			return err
		},
		"ImageImportFile": func() error {
			_, err := e.svc.ImageImportFile(ctx, service.ImageImportFileRequest{Body: strings.NewReader("x"), Size: 1})
			return err
		},
		"ImageFrame": func() error {
			_, err := e.svc.ImageFrame(ctx, service.ImageFrameRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageHistory": func() error {
			_, err := e.svc.ImageHistory(ctx, service.ImageHistoryRequest{ImageID: "img_0000000001"})
			return err
		},
		"ImageFile": func() error {
			_, err := e.svc.ImageFile(
				ctx,
				service.ImageFileRequest{ImageID: "img_0000000001", Name: "1-000000000000.png"},
			)
			return err
		},
		"FontImport": func() error {
			_, err := e.svc.FontImport(ctx, service.FontImportRequest{Path: "/x"})
			return err
		},
		"BrandKitGet": func() error {
			_, err := e.svc.BrandKitGet(ctx, service.BrandKitGetRequest{})
			return err
		},
		"BrandKitSet": func() error {
			_, err := e.svc.BrandKitSet(ctx, service.BrandKitSetRequest{})
			return err
		},
		"TemplateImport": func() error {
			_, err := e.svc.TemplateImport(ctx, service.TemplateImportRequest{Path: "/x"})
			return err
		},
		"ToolsInstall": func() error {
			_, err := e.svc.ToolsInstall(ctx, service.ToolsInstallRequest{Name: "whisper"})
			return err
		},
		"ToolsStatus": func() error {
			_, err := e.svc.ToolsStatus(ctx, service.ToolsStatusRequest{})
			return err
		},
		"TrashEmpty": func() error {
			_, err := e.svc.TrashEmpty(ctx, service.TrashEmptyRequest{})
			return err
		},
		"JobCancel": func() error {
			_, err := e.svc.JobCancel(ctx, service.JobCancelRequest{JobID: "job_0000000001"})
			return err
		},
		"JobList": func() error {
			_, err := e.svc.JobList(ctx, service.JobListRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"PlanWindow": func() error {
			_, err := e.svc.PlanWindow(ctx, service.PlanWindowRequest{ProjectID: "prj_0000000001", Until: 30})
			return err
		},
		"ViewFrame": func() error {
			_, err := e.svc.ViewFrame(ctx, service.ViewFrameRequest{ProjectID: "prj_0000000001", At: "0s"})
			return err
		},
		"ViewSheet": func() error {
			_, err := e.svc.ViewSheet(ctx, service.ViewSheetRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"Doctor": func() error {
			_, err := e.svc.Doctor(ctx, service.DoctorRequest{Full: true})
			return err
		},
		"SnapPoints": func() error {
			_, err := e.svc.SnapPoints(ctx, service.SnapPointsRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"TranscriptView": func() error {
			_, err := e.svc.TranscriptView(ctx, service.TranscriptViewRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"TranscriptDetectFillers": func() error {
			_, err := e.svc.TranscriptDetectFillers(ctx, service.TranscriptDetectRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"CutsPropose": func() error {
			_, err := e.svc.CutsPropose(ctx, service.CutsProposeRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"FontList": func() error {
			_, err := e.svc.FontList(ctx, service.FontListRequest{})
			return err
		},
		"AssetList": func() error {
			_, err := e.svc.AssetList(ctx, service.AssetListRequest{})
			return err
		},
		"AssetGet": func() error {
			_, err := e.svc.AssetGet(ctx, service.AssetRef{Hash: "sha256:" + strings.Repeat("0", 64)})
			return err
		},
		"AssetUses": func() error {
			_, err := e.svc.AssetUses(ctx, service.AssetUsesRequest{Hash: "sha256:" + strings.Repeat("0", 64)})
			return err
		},
		"AssetSetInfo": func() error {
			_, err := e.svc.AssetSetInfo(ctx, service.AssetSetInfoRequest{Hash: "sha256:" + strings.Repeat("0", 64)})
			return err
		},
		"AssetTag": func() error {
			_, err := e.svc.AssetTag(ctx, service.AssetTagRequest{Hash: "sha256:" + strings.Repeat("0", 64)})
			return err
		},
		"AssetRename": func() error {
			_, err := e.svc.AssetRename(ctx, service.AssetRenameRequest{
				Hash: "sha256:" + strings.Repeat("0", 64), Name: "x",
			})
			return err
		},
		"AssetReveal": func() error {
			_, err := e.svc.AssetReveal(ctx, service.AssetRevealRequest{Hash: "sha256:" + strings.Repeat("0", 64)})
			return err
		},
		"ExportFile": func() error {
			_, err := e.svc.ExportFile(ctx, service.ExportFileRequest{JobID: "job_0000000001"})
			return err
		},
		"AuditList": func() error {
			_, err := e.svc.AuditList(ctx, service.AuditListRequest{})
			return err
		},
		"ActivityList": func() error {
			_, err := e.svc.ActivityList(ctx, service.ActivityListRequest{})
			return err
		},
		"KeyCreate": func() error {
			_, err := e.svc.KeyCreate(ctx, service.KeyCreateRequest{Name: "k", Scopes: []string{"read"}})
			return err
		},
		"KeyList": func() error {
			_, err := e.svc.KeyList(ctx, service.KeyListRequest{})
			return err
		},
		"KeyRevoke": func() error {
			_, err := e.svc.KeyRevoke(ctx, service.KeyRevokeRequest{KeyID: "key_0000000001"})
			return err
		},
		"ProjectDescribe": func() error {
			_, err := e.svc.ProjectDescribe(ctx, service.ProjectDescribeRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectDuplicate": func() error {
			_, err := e.svc.ProjectDuplicate(ctx, service.ProjectDuplicateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectItemAdd": func() error {
			_, err := e.svc.ProjectItemAdd(ctx, service.ProjectItemAddRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectItemMove": func() error {
			_, err := e.svc.ProjectItemMove(ctx, service.ProjectItemMoveRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectItemRename": func() error {
			_, err := e.svc.ProjectItemRename(ctx, service.ProjectItemRenameRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectItemTrash": func() error {
			_, err := e.svc.ProjectItemTrash(ctx, service.ProjectItemTrashRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectItemRestore": func() error {
			_, err := e.svc.ProjectItemRestore(ctx, service.ProjectItemTrashRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ProjectStepSkip": func() error {
			_, err := e.svc.ProjectStepSkip(ctx, service.ProjectStepSkipRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"BriefGet": func() error {
			_, err := e.svc.BriefGet(ctx, service.BriefGetRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"BriefSet": func() error {
			_, err := e.svc.BriefSet(ctx, service.BriefSetRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"BriefingQuestions": func() error {
			_, err := e.svc.BriefingQuestions(ctx, service.BriefingQuestionsRequest{})
			return err
		},
		"BriefingAnswer": func() error {
			_, err := e.svc.BriefingAnswer(ctx, service.BriefingAnswerRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"MotionBrief": func() error {
			_, err := e.svc.MotionBrief(ctx, service.MotionBriefRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"MotionCheck": func() error {
			_, err := e.svc.MotionCheck(ctx, service.MotionCheckRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"MotionReplace": func() error {
			_, err := e.svc.MotionReplace(ctx, service.MotionReplaceRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ConnectionList": func() error {
			_, err := e.svc.ConnectionList(ctx, service.ConnectionListRequest{})
			return err
		},
		"ConnectionGet": func() error {
			_, err := e.svc.ConnectionGet(ctx, service.ConnectionRef{ID: "con_0000000001"})
			return err
		},
		"ConnectionCreate": func() error {
			_, err := e.svc.ConnectionCreate(ctx, service.ConnectionCreateRequest{})
			return err
		},
		"ConnectionRemove": func() error {
			_, err := e.svc.ConnectionRemove(ctx, service.ConnectionRef{ID: "con_0000000001"})
			return err
		},
		"ConnectionTest": func() error {
			_, err := e.svc.ConnectionTest(ctx, service.ConnectionRef{ID: "con_0000000001"})
			return err
		},
		"WebhookEventList": func() error {
			_, err := e.svc.WebhookEventList(ctx, service.WebhookEventListRequest{})
			return err
		},
		"WebhookList": func() error {
			_, err := e.svc.WebhookList(ctx, service.WebhookListRequest{})
			return err
		},
		"WebhookGet": func() error {
			_, err := e.svc.WebhookGet(ctx, service.WebhookRef{ID: "whk_0000000001"})
			return err
		},
		"WebhookCreate": func() error {
			_, err := e.svc.WebhookCreate(ctx, service.WebhookCreateRequest{})
			return err
		},
		"WebhookUpdate": func() error {
			_, err := e.svc.WebhookUpdate(ctx, service.WebhookUpdateRequest{ID: "whk_0000000001"})
			return err
		},
		"WebhookRemove": func() error {
			_, err := e.svc.WebhookRemove(ctx, service.WebhookRef{ID: "whk_0000000001"})
			return err
		},
		"WebhookRotateSecret": func() error {
			_, err := e.svc.WebhookRotateSecret(ctx, service.WebhookRef{ID: "whk_0000000001"})
			return err
		},
		"WebhookTest": func() error {
			_, err := e.svc.WebhookTest(ctx, service.WebhookRef{ID: "whk_0000000001"})
			return err
		},
		"WebhookDeliveryList": func() error {
			_, err := e.svc.WebhookDeliveryList(ctx, service.WebhookDeliveriesRequest{ID: "whk_0000000001"})
			return err
		},
		"WebhookRedeliver": func() error {
			_, err := e.svc.WebhookRedeliver(
				ctx,
				service.WebhookRedeliverRequest{ID: "whk_0000000001", DeliveryID: "wdl_0000000001"},
			)
			return err
		},
		"ApprovalList": func() error {
			_, err := e.svc.ApprovalList(ctx, service.ApprovalListRequest{})
			return err
		},
		"ApprovalGet": func() error {
			_, err := e.svc.ApprovalGet(ctx, service.ApprovalRef{ID: "apr_0000000001"})
			return err
		},
		"ApprovalDecide": func() error {
			_, err := e.svc.ApprovalDecide(
				ctx,
				service.ApprovalDecideRequest{ID: "apr_0000000001", Decision: "approve"},
			)
			return err
		},
		"ApprovalRuleList": func() error {
			_, err := e.svc.ApprovalRuleList(ctx, service.ApprovalRuleListRequest{})
			return err
		},
		"ApprovalRuleSet": func() error {
			_, err := e.svc.ApprovalRuleSet(ctx, service.ApprovalRuleSetRequest{Kind: "k"})
			return err
		},
		"ApprovalRuleRemove": func() error {
			_, err := e.svc.ApprovalRuleRemove(ctx, service.ApprovalRef{ID: "rul_0000000001"})
			return err
		},
		"CostSummary": func() error {
			_, err := e.svc.CostSummary(ctx, service.CostSummaryRequest{})
			return err
		},
		"CostCeilingSet": func() error {
			_, err := e.svc.CostCeilingSet(ctx, service.CostCeilingSetRequest{Currency: "USD"})
			return err
		},
		"SocialNetworkList": func() error {
			_, err := e.svc.SocialNetworkList(ctx, service.SocialNetworkListRequest{})
			return err
		},
		"SocialConnectBegin": func() error {
			_, err := e.svc.SocialConnectBegin(ctx, service.SocialConnectBeginRequest{})
			return err
		},
		"SocialConnectComplete": func() error {
			_, err := e.svc.SocialConnectComplete(ctx, service.SocialConnectCompleteRequest{})
			return err
		},
		"SocialAccountList": func() error {
			_, err := e.svc.SocialAccountList(ctx, service.SocialAccountListRequest{})
			return err
		},
		"SocialAccountSelect": func() error {
			_, err := e.svc.SocialAccountSelect(ctx, service.SocialAccountSelectRequest{})
			return err
		},
		"SocialPriceSet": func() error {
			_, err := e.svc.SocialPriceSet(ctx, service.SocialPriceSetRequest{})
			return err
		},
		"PublishValidate": func() error {
			_, err := e.svc.PublishValidate(ctx, service.PublishValidateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"PublishNow": func() error {
			_, err := e.svc.PublishNow(ctx, service.PublishNowRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"PublishStatus": func() error {
			_, err := e.svc.PublishStatus(ctx, service.PublishStatusRequest{JobID: "job_0000000001"})
			return err
		},
		"PublicationCreate": func() error {
			_, err := e.svc.PublicationCreate(ctx, service.PublicationCreateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"PublicationGet": func() error {
			_, err := e.svc.PublicationGet(ctx, service.PublicationGetRequest{ID: "pub_0000000001"})
			return err
		},
		"PublicationList": func() error {
			_, err := e.svc.PublicationList(ctx, service.PublicationListRequest{})
			return err
		},
		"PublicationUpdate": func() error {
			_, err := e.svc.PublicationUpdate(ctx, service.PublicationUpdateRequest{ID: "pub_0000000001"})
			return err
		},
		"PublicationSchedule": func() error {
			_, err := e.svc.PublicationSchedule(ctx, service.PublicationScheduleRequest{ID: "pub_0000000001"})
			return err
		},
		"PublicationSendNow": func() error {
			_, err := e.svc.PublicationSendNow(ctx, service.PublicationSendNowRequest{ID: "pub_0000000001"})
			return err
		},
		"PublicationRetry": func() error {
			_, err := e.svc.PublicationRetry(ctx, service.PublicationRetryRequest{ID: "pub_0000000001"})
			return err
		},
		"PublicationCancel": func() error {
			_, err := e.svc.PublicationCancel(ctx, service.PublicationCancelRequest{ID: "pub_0000000001"})
			return err
		},
		"PublicationDuplicate": func() error {
			_, err := e.svc.PublicationDuplicate(
				ctx, service.PublicationDuplicateRequest{ID: "pub_0000000001", At: "2026-12-02T18:00"},
			)
			return err
		},
		"CalendarPlan": func() error {
			_, err := e.svc.CalendarPlan(ctx, service.CalendarPlanRequest{From: "2026-12-01", To: "2026-12-02"})
			return err
		},
		"CalendarDaySet": func() error {
			_, err := e.svc.CalendarDaySet(ctx, service.CalendarDaySetRequest{Date: "2026-12-01"})
			return err
		},
		"CalendarQuietSet": func() error {
			_, err := e.svc.CalendarQuietSet(ctx, service.CalendarQuietSetRequest{Date: "2026-12-01", Quiet: true})
			return err
		},
		"CalendarSlotSave": func() error {
			_, err := e.svc.CalendarSlotSave(
				ctx, service.CalendarSlotSaveRequest{Network: "instagram", Weekday: "tue", Time: "18:00"},
			)
			return err
		},
		"CalendarSlotDelete": func() error {
			_, err := e.svc.CalendarSlotDelete(ctx, service.CalendarSlotDeleteRequest{ID: "slt_0000000001"})
			return err
		},
		"CalendarExport": func() error {
			_, err := e.svc.CalendarExport(ctx, service.CalendarExportRequest{From: "2026-12-01", To: "2026-12-02"})
			return err
		},
		"ProviderList": func() error {
			_, err := e.svc.ProviderList(ctx, service.ProviderListRequest{})
			return err
		},
		"ProviderModels": func() error {
			_, err := e.svc.ProviderModels(ctx, service.ProviderModelsRequest{ConnectionID: "con_0000000001"})
			return err
		},
		"ProviderPriceSet": func() error {
			_, err := e.svc.ProviderPriceSet(ctx, service.ProviderPriceSetRequest{Provider: "openai", Model: "m"})
			return err
		},
		"ProviderSignInBegin": func() error {
			_, err := e.svc.ProviderSignInBegin(ctx, service.ProviderSignInBeginRequest{Provider: "openai"})
			return err
		},
		"ProviderSignInComplete": func() error {
			_, err := e.svc.ProviderSignInComplete(ctx, service.ProviderSignInCompleteRequest{State: "s"})
			return err
		},
		"ProviderSignInList": func() error {
			_, err := e.svc.ProviderSignInList(ctx, service.ProviderSignInListRequest{})
			return err
		},
		"TextGenerate": func() error {
			_, err := e.svc.TextGenerate(ctx, service.TextGenerateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ImageGenerate": func() error {
			_, err := e.svc.ImageGenerate(ctx, service.ImageGenerateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"VoiceGenerate": func() error {
			_, err := e.svc.VoiceGenerate(ctx, service.VoiceGenerateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ImageModelEdit": func() error {
			_, err := e.svc.ImageModelEdit(ctx, service.ImageModelEditRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"VideoGenerate": func() error {
			_, err := e.svc.VideoGenerate(ctx, service.VideoGenerateRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"VoiceList": func() error {
			_, err := e.svc.VoiceList(ctx, service.VoiceListRequest{ConnectionID: "con_0000000001"})
			return err
		},
		"MemoryList": func() error {
			_, err := e.svc.MemoryList(ctx, service.MemoryListRequest{})
			return err
		},
		"MemoryGet": func() error {
			_, err := e.svc.MemoryGet(ctx, service.LibraryRef{Name: "a"})
			return err
		},
		"MemoryWrite": func() error {
			_, err := e.svc.MemoryWrite(ctx, service.MemoryWriteRequest{Description: "d"})
			return err
		},
		"MemoryRemove": func() error {
			_, err := e.svc.MemoryRemove(ctx, service.LibraryRef{Name: "a"})
			return err
		},
		"SkillList": func() error {
			_, err := e.svc.SkillList(ctx, service.SkillListRequest{})
			return err
		},
		"SkillGet": func() error {
			_, err := e.svc.SkillGet(ctx, service.LibraryRef{Name: "a"})
			return err
		},
		"SkillWrite": func() error {
			_, err := e.svc.SkillWrite(ctx, service.SkillWriteRequest{Name: "a"})
			return err
		},
		"SkillImport": func() error {
			_, err := e.svc.SkillImport(ctx, service.SkillImportRequest{Path: "/x"})
			return err
		},
		"SkillMarkReviewed": func() error {
			_, err := e.svc.SkillMarkReviewed(ctx, service.SkillReviewRequest{Name: "a"})
			return err
		},
		"SkillLint": func() error {
			_, err := e.svc.SkillLint(ctx, service.LibraryRef{Name: "a"})
			return err
		},
		"SkillExport": func() error {
			_, err := e.svc.SkillExport(ctx, service.SkillExportRequest{})
			return err
		},
		"PromptList": func() error {
			_, err := e.svc.PromptList(ctx, service.PromptListRequest{})
			return err
		},
		"PromptGet": func() error {
			_, err := e.svc.PromptGet(ctx, service.LibraryRef{Name: "a"})
			return err
		},
		"PromptWrite": func() error {
			_, err := e.svc.PromptWrite(ctx, service.PromptWriteRequest{Name: "a"})
			return err
		},
		"PromptRender": func() error {
			_, err := e.svc.PromptRender(ctx, service.PromptRenderRequest{Name: "a"})
			return err
		},
		"LibrarySearch": func() error {
			_, err := e.svc.LibrarySearch(ctx, service.LibrarySearchRequest{Query: "a"})
			return err
		},
		"LibraryReindex": func() error {
			_, err := e.svc.LibraryReindex(ctx, service.LibraryReindexRequest{})
			return err
		},
		"TextList": func() error {
			_, err := e.svc.TextList(ctx, service.TextListRequest{})
			return err
		},
		"TextGet": func() error {
			_, err := e.svc.TextGet(ctx, service.TextGetRequest{ProjectID: "prj_0000000001", ItemID: "pit_0000000001"})
			return err
		},
		"TextWrite": func() error {
			_, err := e.svc.TextWrite(ctx, service.TextWriteRequest{ProjectID: "prj_0000000001", Title: "t"})
			return err
		},
		"TextRevisions": func() error {
			_, err := e.svc.TextRevisions(
				ctx,
				service.TextRevisionsRequest{ProjectID: "prj_0000000001", ItemID: "pit_0000000001"},
			)
			return err
		},
		"TextRevert": func() error {
			_, err := e.svc.TextRevert(
				ctx,
				service.TextRevertRequest{ProjectID: "prj_0000000001", ItemID: "pit_0000000001", Revision: 1},
			)
			return err
		},
		"TextDraft": func() error {
			_, err := e.svc.TextDraft(ctx, service.TextDraftRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"CaptionValidate": func() error {
			_, err := e.svc.CaptionValidate(ctx, service.CaptionValidateRequest{Text: "a", Network: "x"})
			return err
		},
		"ScriptEstimate": func() error {
			_, err := e.svc.ScriptEstimate(ctx, service.ScriptEstimateRequest{Text: "a"})
			return err
		},
		"PostCheck": func() error {
			_, err := e.svc.PostCheck(
				ctx,
				service.PostCheckRequest{ProjectID: "prj_0000000001", ItemID: "pit_0000000001"},
			)
			return err
		},
		"PublishedPostList": func() error {
			_, err := e.svc.PublishedPostList(ctx, service.PublishedPostListRequest{})
			return err
		},
		"PublishedPostGet": func() error {
			_, err := e.svc.PublishedPostGet(ctx, service.PublishedPostGetRequest{Slug: "a"})
			return err
		},
		"PublishedPostMedia": func() error {
			_, err := e.svc.PublishedPostMedia(ctx, service.PublishedPostMediaRequest{Slug: "a", Name: "cover.png"})
			return err
		},
		"AgentProfileList": func() error {
			_, err := e.svc.AgentProfileList(ctx, service.AgentProfileListRequest{})
			return err
		},
		"AgentProfileSet": func() error {
			_, err := e.svc.AgentProfileSet(ctx, service.AgentProfileSetRequest{Name: "a", Command: "a"})
			return err
		},
		"AgentProfileRemove": func() error {
			_, err := e.svc.AgentProfileRemove(ctx, service.AgentProfileRemoveRequest{Name: "a"})
			return err
		},
		"ChatSessionStart": func() error {
			_, err := e.svc.ChatSessionStart(
				ctx, service.ChatSessionStartRequest{ProjectID: "prj_0000000001", Profile: "a"},
			)
			return err
		},
		"ChatSend": func() error {
			_, err := e.svc.ChatSend(ctx, service.ChatSendRequest{SessionID: "cht_0000000001", Text: "a"})
			return err
		},
		"ChatCancel": func() error {
			_, err := e.svc.ChatCancel(ctx, service.ChatCancelRequest{SessionID: "cht_0000000001"})
			return err
		},
		"ChatAnswerPermission": func() error {
			_, err := e.svc.ChatAnswerPermission(
				ctx,
				service.ChatAnswerRequest{SessionID: "cht_0000000001", RequestID: "cpr_0000000001", Answer: "allow"},
			)
			return err
		},
		"ChatSessionList": func() error {
			_, err := e.svc.ChatSessionList(ctx, service.ChatSessionListRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ChatSessionGet": func() error {
			_, err := e.svc.ChatSessionGet(ctx, service.ChatRef{SessionID: "cht_0000000001"})
			return err
		},
		"ChatTranscriptGet": func() error {
			_, err := e.svc.ChatTranscriptGet(ctx, service.ChatTranscriptRequest{SessionID: "cht_0000000001"})
			return err
		},
		"ChatActivityGet": func() error {
			_, err := e.svc.ChatActivityGet(ctx, service.ChatRef{SessionID: "cht_0000000001"})
			return err
		},
		"InboxList": func() error {
			_, err := e.svc.InboxList(ctx, service.InboxListRequest{})
			return err
		},
		"ChatSessionDelete": func() error {
			_, err := e.svc.ChatSessionDelete(ctx, service.ChatRef{SessionID: "cht_0000000001"})
			return err
		},
		"OpenFile": func() error {
			_, err := e.svc.OpenFile(
				ctx,
				service.FileRef{Kind: "proxy", ProjectID: "prj_0000000001", ID: "ast_0000000001"},
			)
			return err
		},
		"RecordingSources": func() error {
			_, err := e.svc.RecordingSources(ctx, service.RecordingSourcesRequest{})
			return err
		},
		"RecordingStart": func() error {
			_, err := e.svc.RecordingStart(ctx, service.RecordingStartRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"RecordingStop": func() error {
			_, err := e.svc.RecordingStop(ctx, service.RecordingRef{ID: "rec_0000000001"})
			return err
		},
		"RecordingPause": func() error {
			_, err := e.svc.RecordingPause(ctx, service.RecordingRef{ID: "rec_0000000001"})
			return err
		},
		"RecordingResume": func() error {
			_, err := e.svc.RecordingResume(ctx, service.RecordingRef{ID: "rec_0000000001"})
			return err
		},
		"RecordingEvents": func() error {
			_, err := e.svc.RecordingEvents(ctx, service.RecordingEventsRequest{ID: "rec_0000000001"})
			return err
		},
		"RecordingCancel": func() error {
			_, err := e.svc.RecordingCancel(ctx, service.RecordingRef{ID: "rec_0000000001"})
			return err
		},
		"RecordingGet": func() error {
			_, err := e.svc.RecordingGet(ctx, service.RecordingRef{ID: "rec_0000000001"})
			return err
		},
		"RecordingList": func() error {
			_, err := e.svc.RecordingList(ctx, service.RecordingListRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"RecordingConfirm": func() error {
			_, err := e.svc.RecordingConfirm(ctx, service.RecordingConfirmRequest{ID: "rec_0000000001"})
			return err
		},
		"RecordingDismiss": func() error {
			_, err := e.svc.RecordingDismiss(ctx, service.RecordingRef{ID: "rec_0000000001"})
			return err
		},
		"RecordingPlace": func() error {
			_, err := e.svc.RecordingPlace(ctx, service.RecordingPlaceRequest{ID: "rec_0000000001"})
			return err
		},
		"RecordingPrepare": func() error {
			_, err := e.svc.RecordingPrepare(ctx, service.RecordingPrepareRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"RecordingMark": func() error {
			_, err := e.svc.RecordingMark(ctx, service.RecordingMarkRequest{ID: "rec_0000000001", Kind: "good"})
			return err
		},
		"RecordingProposeCuts": func() error {
			_, err := e.svc.RecordingProposeCuts(ctx, service.RecordingProposeCutsRequest{ID: "rec_0000000001"})
			return err
		},
		"RecordingProposalDecide": func() error {
			_, err := e.svc.RecordingProposalDecide(ctx, service.RecordingProposalDecideRequest{
				ID: "rec_0000000001", ProposalID: "prp_0000000001",
			})
			return err
		},
		"SoundCreate": func() error {
			_, err := e.svc.SoundCreate(ctx, service.SoundCreateRequest{})
			return err
		},
		"SoundList": func() error {
			_, err := e.svc.SoundList(ctx, service.SoundListRequest{})
			return err
		},
		"SoundDescribe": func() error {
			_, err := e.svc.SoundDescribe(ctx, service.SoundDescribeRequest{SoundID: id})
			return err
		},
		"SoundEdit": func() error {
			_, err := e.svc.SoundEdit(ctx, service.SoundEditRequest{SoundID: id})
			return err
		},
		"SoundUndo": func() error {
			_, err := e.svc.SoundUndo(ctx, service.SoundStepRequest{SoundID: id})
			return err
		},
		"SoundRedo": func() error {
			_, err := e.svc.SoundRedo(ctx, service.SoundStepRequest{SoundID: id})
			return err
		},
		"SoundRevert": func() error {
			_, err := e.svc.SoundRevert(ctx, service.SoundRevertRequest{SoundID: id})
			return err
		},
		"SoundDiff": func() error {
			_, err := e.svc.SoundDiff(ctx, service.SoundDiffRequest{SoundID: id})
			return err
		},
		"SoundCheckpointCreate": func() error {
			_, err := e.svc.SoundCheckpointCreate(ctx, service.SoundCheckpointCreateRequest{SoundID: id, Name: "x"})
			return err
		},
		"SoundCheckpointList": func() error {
			_, err := e.svc.SoundCheckpointList(ctx, service.SoundCheckpointListRequest{SoundID: id})
			return err
		},
		"SoundCheckpointRename": func() error {
			_, err := e.svc.SoundCheckpointRename(
				ctx,
				service.SoundCheckpointRenameRequest{SoundID: id, Name: "x", NewName: "y"},
			)
			return err
		},
		"SoundCheckpointRemove": func() error {
			_, err := e.svc.SoundCheckpointRemove(ctx, service.SoundCheckpointRemoveRequest{SoundID: id, Name: "x"})
			return err
		},
		"SoundExport": func() error {
			_, err := e.svc.SoundExport(ctx, service.SoundExportRequest{SoundID: id})
			return err
		},
		"SoundAnalyze": func() error {
			_, err := e.svc.SoundAnalyze(ctx, service.SoundAnalyzeRequest{SoundID: id})
			return err
		},
		"SoundImportFile": func() error {
			_, err := e.svc.SoundImportFile(ctx, service.SoundImportFileRequest{Body: strings.NewReader("x"), Size: 1})
			return err
		},
		"SoundWaveform": func() error {
			_, err := e.svc.SoundWaveform(ctx, service.SoundWaveformRequest{SoundID: id})
			return err
		},
		"SoundSpectrogram": func() error {
			_, err := e.svc.SoundSpectrogram(ctx, service.SoundSpectrogramRequest{SoundID: id})
			return err
		},
		"SoundHistory": func() error {
			_, err := e.svc.SoundHistory(ctx, service.SoundHistoryRequest{SoundID: id})
			return err
		},
		"SoundFile": func() error {
			_, err := e.svc.SoundFile(ctx, service.SoundFileRequest{SoundID: id, Name: "1-000000000000.wav"})
			return err
		},
		"SoundPreview": func() error {
			_, err := e.svc.SoundPreview(ctx, service.SoundPreviewRequest{SoundID: id})

			return err
		},
		"RecordingUploadBegin": func() error {
			_, err := e.svc.RecordingUploadBegin(ctx, service.RecordingUploadBeginRequest{
				ProjectID: "prj_0000000001", Container: "webm",
			})
			return err
		},
		"RecordingUploadChunk": func() error {
			_, err := e.svc.RecordingUploadChunk(ctx, service.RecordingUploadChunkRequest{
				ID: "rec_0000000001", Track: "screen",
			})
			return err
		},
		"RecordingUploadFinish": func() error {
			_, err := e.svc.RecordingUploadFinish(ctx, service.RecordingUploadFinishRequest{ID: "rec_0000000001"})
			return err
		},
		"StandaloneVideoList": func() error {
			_, err := e.svc.StandaloneVideoList(ctx, service.StandaloneVideoListRequest{})
			return err
		},
		"StandaloneVideoCreate": func() error {
			_, err := e.svc.StandaloneVideoCreate(ctx, service.StandaloneVideoCreateRequest{})
			return err
		},
		"StandaloneVideoUpload": func() error {
			_, err := e.svc.StandaloneVideoUpload(
				ctx,
				service.StandaloneVideoUploadRequest{Body: strings.NewReader("x")},
			)
			return err
		},
		"StandalonePromote": func() error {
			_, err := e.svc.StandalonePromote(ctx, service.StandalonePromoteRequest{ProjectID: "prj_0000000001"})
			return err
		},
		"ImageOpenFromAsset": func() error {
			_, err := e.svc.ImageOpenFromAsset(
				ctx,
				service.ImageOpenFromAssetRequest{AssetHash: "sha256:" + strings.Repeat("0", 64)},
			)
			return err
		},
		"AssetImport": func() error {
			_, err := e.svc.AssetImport(ctx, service.AssetImportRequest{Paths: []string{"x"}})
			return err
		},
		"AssetUpload": func() error {
			_, err := e.svc.AssetUpload(ctx, service.AssetUploadRequest{FileName: "x", Body: strings.NewReader("x")})
			return err
		},
		"AssetUnlink": func() error {
			_, err := e.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: "sha256:" + strings.Repeat("0", 64)})
			return err
		},
	}

	// Every method of the interface is checked here and has a scope entry.
	typ := reflect.TypeFor[service.Service]()
	for method := range typ.Methods() {
		name := method.Name
		if _, ok := checks[name]; !ok {
			t.Errorf("method %s has no missing-caller check", name)
		}

		if _, ok := service.Scopes[name]; !ok {
			t.Errorf("method %s has no entry in service.Scopes", name)
		}
	}

	for name, call := range checks {
		if got := code(call()); got != service.CodeUnauthorized {
			t.Errorf("%s without a caller = %q, want %s", name, got, service.CodeUnauthorized)
		}
	}

	if _, ok := service.CallerFrom(service.WithCaller(ctx, service.Caller{})); ok {
		t.Error("a caller with no actor must not count")
	}
}

func TestScopesAreEnforcedPerMethod(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	project := e.newProject("p")

	only := func(scopes ...string) context.Context {
		return service.WithCaller(context.Background(), service.Caller{Actor: ui, Scopes: scopes})
	}

	if _, err := e.svc.ProjectGet(only(service.ScopeRead), service.ProjectGetRequest{ProjectID: project}); err != nil {
		t.Errorf("read must read: %v", err)
	}

	if _, err := e.svc.Edit(
		only(service.ScopeRead),
		service.EditRequest{ProjectID: project, Operations: []command.Operation{op("track.add", `{"kind":"visual"}`)}},
	); code(
		err,
	) != service.CodeForbidden {
		t.Errorf("a read key editing = %v, want E_FORBIDDEN", err)
	}

	if _, err := e.svc.ProjectGet(
		only(service.ScopeEdit),
		service.ProjectGetRequest{ProjectID: project},
	); code(
		err,
	) != service.CodeForbidden {
		t.Errorf("an edit key reading = %v, want E_FORBIDDEN", err)
	}

	// A key limited to one project cannot reach another.
	limited := service.WithCaller(
		context.Background(),
		service.Caller{Actor: "key:key_h8v2n5q7w3", Scopes: service.AllScopes, ProjectID: "prj_0000000099"},
	)
	if _, err := e.svc.ProjectGet(
		limited,
		service.ProjectGetRequest{ProjectID: project},
	); code(
		err,
	) != service.CodeForbidden {
		t.Errorf("a project-limited key = %v, want E_FORBIDDEN", err)
	}

	// A batch needs the scope of every command in it: asset.add is internal and unknown to callers.
	_, err := e.edit(ui, project, 0, op("asset.add", `{}`))
	se := serviceError(t, err)

	if se.Code != command.CodeUnknownCommand || se.Path != "operations[0].op" || se.OpIndex == nil || *se.OpIndex != 0 {
		t.Errorf("asset.add from a caller = %+v, want E_UNKNOWN_COMMAND at operations[0].op", se)
	}

	known, _ := se.Details["known"].([]string)
	if len(known) == 0 || slices.Contains(known, "asset.add") {
		t.Errorf("known = %v, want the public commands without asset.add", known)
	}
}

func TestProjectCreateListGetAndTrash(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	ctx := e.as(ui)

	// The preset and the frame rate are deprecated: accepted, ignored, and the project has no timeline.
	res, err := e.svc.ProjectCreate(
		ctx,
		testproject.Fill(service.ProjectCreateRequest{Name: "Launch teaser", Preset: "16:9", FPS: "30000/1001"}),
	)
	if err != nil {
		t.Fatal(err)
	}

	if res.Width != 0 || res.Height != 0 || res.FPS != "" || res.Revision != 0 || !res.Created {
		t.Errorf("created = %+v", res)
	}

	if !strings.Contains(res.Text, `"Launch teaser"`) || !strings.HasPrefix(res.Text, "note:") {
		t.Errorf("text = %s", res.Text)
	}

	// A dry run creates nothing.
	dry, err := e.svc.ProjectCreate(ctx, testproject.Fill(service.ProjectCreateRequest{Name: "dry run", DryRun: true}))
	if err != nil || dry.Created {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}

	for name, req := range map[string]service.ProjectCreateRequest{
		"empty name": {Name: ""},
		"long name":  {Name: strings.Repeat("n", 33)},
		"bad id":     {Name: "name ok", ID: "prj_short"},
	} {
		if _, err := e.svc.ProjectCreate(ctx, testproject.Fill(req)); code(err) != command.CodeValidation {
			t.Errorf("%s: err = %v, want E_VALIDATION", name, err)
		}
	}

	again, err := e.svc.ProjectCreate(
		ctx,
		testproject.Fill(service.ProjectCreateRequest{Name: "same id", ID: res.ProjectID}),
	)
	if code(err) != command.CodeIDExists || again != nil {
		t.Errorf("a taken id = %v, want E_ID_EXISTS", err)
	}

	// A project with no timeline has no size, and the list says so.
	empty, err := e.svc.ProjectList(ctx, service.ProjectListRequest{})
	if err != nil || len(empty.Projects) != 1 || empty.Projects[0].Timelines != 0 || empty.Projects[0].FPS != "" ||
		!strings.Contains(empty.Text, "no timeline") {
		t.Fatalf("list of a project with no timeline = %+v, %v", empty, err)
	}

	// A video asks for the size when it is added, and the first timeline has the id of its project.
	if _, err := e.svc.ProjectItemAdd(ctx, service.ProjectItemAddRequest{
		ProjectID: res.ProjectID, Kind: "timeline", Title: "Video", Preset: "16:9", FPS: "30000/1001",
	}); err != nil {
		t.Fatal(err)
	}

	list, err := e.svc.ProjectList(ctx, service.ProjectListRequest{})
	if err != nil || len(list.Projects) != 1 || list.Projects[0].ID != res.ProjectID ||
		list.Projects[0].FPS != "30000/1001" || list.Projects[0].Width != 1920 || list.Projects[0].TimelineID != res.ProjectID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	if !strings.Contains(list.Text, "projects (1 of 1, active)") {
		t.Errorf("list text = %s", list.Text)
	}

	// Trash and restore are idempotent, touch neither revision nor document, and are audited.
	before := e.document(res.ProjectID)

	for range 2 {
		if st, err := e.svc.ProjectTrash(
			ctx,
			service.ProjectTrashRequest{ProjectID: res.ProjectID},
		); err != nil ||
			st.State != "trashed" {
			t.Fatalf("trash = %+v, %v", st, err)
		}
	}

	if l, _ := e.svc.ProjectList(ctx, service.ProjectListRequest{}); len(l.Projects) != 0 {
		t.Error("a trashed project is not in the active list")
	}

	for state, want := range map[string]int{"trashed": 1, "all": 1} {
		if l, _ := e.svc.ProjectList(ctx, service.ProjectListRequest{State: state}); len(l.Projects) != want {
			t.Errorf("list %s = %d, want %d", state, len(l.Projects), want)
		}
	}

	if _, err := e.edit(
		ui,
		res.ProjectID,
		0,
		op("track.add", `{"kind":"visual"}`),
	); code(
		err,
	) != command.CodeInvalidState {
		t.Errorf("edit of a trashed project = %v, want E_INVALID_STATE", err)
	}

	if _, err := e.svc.ProjectRestore(ctx, service.ProjectTrashRequest{ProjectID: res.ProjectID}); err != nil {
		t.Fatal(err)
	}

	if h := e.head(
		res.ProjectID,
	); h.Revision != 0 || h.State != service.ProjectActive ||
		!bytes.Equal(e.document(res.ProjectID), before) {
		t.Errorf("trash changed the revision or the document: %+v", h)
	}

	audit, err := e.store.Audit().List(context.Background(), res.ProjectID, 0, 10)
	if err != nil || len(audit) != 4 {
		t.Fatalf("audit = %+v, %v; want project.create, project.item.add, project.trash, project.restore", audit, err)
	}

	if _, err := e.svc.ProjectList(
		ctx,
		service.ProjectListRequest{State: "everything"},
	); code(
		err,
	) != command.CodeValidation {
		t.Errorf("unknown state = %v", err)
	}

	if _, err := e.svc.ProjectList(
		ctx,
		service.ProjectListRequest{Cursor: "!!"},
	); code(
		err,
	) != command.CodeValidation {
		t.Errorf("bad cursor = %v", err)
	}

	if _, err := e.svc.ProjectTrash(
		ctx,
		service.ProjectTrashRequest{ProjectID: "prj_0000000777"},
	); code(
		err,
	) != command.CodeNotFound {
		t.Errorf("trash of a missing project = %v", err)
	}
}

func TestProjectGetViews(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	project, track := e.withTrack()

	for i := range 3 {
		if _, err := e.addText(ui, project, track, int64(1+i), []string{"0s", "2s", "4s"}[i], "hello"); err != nil {
			t.Fatal(err)
		}
	}

	ctx := e.as(agent)

	got, err := e.svc.ProjectGet(ctx, service.ProjectGetRequest{ProjectID: project})
	if err != nil {
		t.Fatal(err)
	}

	if got.Revision != 4 || got.Counts.Items != 3 || got.Counts.Tracks != 1 || got.Duration.Frame != 150 ||
		got.Document != nil {
		t.Errorf("head = %+v", got)
	}

	for _, want := range []string{"project " + project, "rev 4", "tracks=1 items=3", `"hello"`} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("concise text lacks %q:\n%s", want, got.Text)
		}
	}

	doc, err := e.svc.ProjectGet(ctx, service.ProjectGetRequest{ProjectID: project, Detail: "document"})
	if err != nil || doc.Document == nil || doc.Text != "" || len(doc.Document.Items) != 3 {
		t.Fatalf("document = %+v, %v", doc, err)
	}

	if _, err := e.svc.ProjectGet(
		ctx,
		service.ProjectGetRequest{ProjectID: project, Detail: "document", Limit: 5},
	); code(
		err,
	) != command.CodeValidation {
		t.Errorf("document with limit = %v", err)
	}

	if _, err := e.svc.ProjectGet(
		ctx,
		service.ProjectGetRequest{ProjectID: project, Detail: "weird"},
	); code(
		err,
	) != command.CodeValidation {
		t.Errorf("unknown detail = %v", err)
	}

	full, err := e.svc.ProjectGet(ctx, service.ProjectGetRequest{ProjectID: project, Detail: "full"})
	if err != nil || !strings.Contains(full.Text, "end=") {
		t.Errorf("full view = %v\n%s", err, full.Text)
	}

	// Paging by item, a cursor that goes stale after a write.
	page1, err := e.svc.ProjectGet(ctx, service.ProjectGetRequest{ProjectID: project, Limit: 1})
	if err != nil || page1.NextCursor == nil || !strings.Contains(page1.Text, "next_cursor: ") {
		t.Fatalf("page 1 = %+v, %v", page1, err)
	}

	page2, err := e.svc.ProjectGet(
		ctx,
		service.ProjectGetRequest{ProjectID: project, Cursor: *page1.NextCursor, Limit: 1},
	)
	if err != nil || !strings.Contains(page2.Text, "(page 2)") {
		t.Fatalf("page 2 = %v\n%s", err, page2.Text)
	}

	if _, err := e.addText(ui, project, track, 4, "6s", "late"); err != nil {
		t.Fatal(err)
	}

	_, err = e.svc.ProjectGet(
		ctx,
		service.ProjectGetRequest{ProjectID: project, Cursor: *page1.NextCursor},
	)
	se := serviceError(t, err)

	if se.Code != command.CodeValidation || se.Path != "cursor" || se.Details["reason"] != "stale" ||
		se.Details["revision"] != int64(5) {
		t.Errorf("stale cursor = %+v", se)
	}

	if _, err := e.svc.ProjectGet(
		ctx,
		service.ProjectGetRequest{ProjectID: "prj_0000000777"},
	); code(
		err,
	) != command.CodeNotFound {
		t.Errorf("missing project = %v", err)
	}
}

func TestNetworkModeOwnersSeeOnlyTheirProjects(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	alice := service.WithCaller(
		context.Background(),
		service.Caller{Actor: "user:usr_a", Scopes: service.AllScopes, OwnerUserID: "usr_a"},
	)
	bob := service.WithCaller(
		context.Background(),
		service.Caller{Actor: "user:usr_b", Scopes: service.AllScopes, OwnerUserID: "usr_b"},
	)

	res, err := testproject.CreateWithTimeline(alice, e.svc, "alice's")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.ProjectGet(
		bob,
		service.ProjectGetRequest{ProjectID: res.ProjectID},
	); code(
		err,
	) != command.CodeNotFound {
		t.Errorf("bob reading alice's project = %v, want E_NOT_FOUND (no disclosure)", err)
	}

	if _, err := e.svc.Edit(
		bob,
		service.EditRequest{
			ProjectID:  res.ProjectID,
			Operations: []command.Operation{op("track.add", `{"kind":"visual"}`)},
		},
	); code(
		err,
	) != command.CodeNotFound {
		t.Errorf("bob editing alice's project = %v", err)
	}

	if l, _ := e.svc.ProjectList(bob, service.ProjectListRequest{}); len(l.Projects) != 0 {
		t.Errorf("bob's list = %+v", l.Projects)
	}

	if l, _ := e.svc.ProjectList(alice, service.ProjectListRequest{}); len(l.Projects) != 1 {
		t.Errorf("alice's list = %+v", l.Projects)
	}
}

func TestErrorStatusAndExitCode(t *testing.T) {
	t.Parallel()

	for code, want := range map[string]int{
		command.CodeValidation: 400, service.CodeUnauthorized: 401, service.CodeForbidden: 403, command.CodeNotFound: 404,
		command.CodeRevisionConflict: 409, service.CodePayloadTooLarge: 413, command.CodeOverlap: 409, service.CodeLintBlocking: 422,
		service.CodeQueueFull: 429, service.CodeWorkspaceLocked: 503, command.CodeInternal: 500, "E_SOMETHING_ELSE": 500,
		service.CodeNothingToUndo: 409,
	} {
		if got := (&service.Error{Code: code}).HTTPStatus(); got != want {
			t.Errorf("HTTPStatus(%s) = %d, want %d", code, got, want)
		}
	}

	if (&service.Error{Retryable: true}).ExitCode() != 2 || (&service.Error{}).ExitCode() != 1 {
		t.Error("exit code is 2 when retryable and 1 otherwise")
	}
}

func network(actor, owner string) context.Context {
	return service.WithCaller(
		context.Background(),
		service.Caller{Actor: actor, Scopes: service.AllScopes, OwnerUserID: owner},
	)
}

func TestSecurity_T06_ProjectLimitedKeyConfined(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	owner := network("user:usr_a", "usr_a")

	var ids []string

	for _, n := range []string{"one", "two", "three"} {
		res, err := testproject.CreateWithTimeline(owner, e.svc, n)
		if err != nil {
			t.Fatal(err)
		}

		ids = append(ids, res.ProjectID)
	}

	key := service.WithCaller(context.Background(), service.Caller{
		Actor: "key:key_0000000001", Scopes: service.AllScopes, OwnerUserID: "usr_a", ProjectID: ids[1],
	})

	l, err := e.svc.ProjectList(key, service.ProjectListRequest{State: "all"})
	if err != nil {
		t.Fatal(err)
	}

	if len(l.Projects) != 1 || l.Projects[0].ID != ids[1] || !strings.Contains(l.Text, "(1 of 1") {
		t.Errorf("a project-limited key lists %+v\n%s", l.Projects, l.Text)
	}

	if _, err := e.svc.ProjectCreate(
		key,
		testproject.Request("more"),
	); code(
		err,
	) != service.CodeForbidden {
		t.Errorf("a project-limited key creating a project = %v, want E_FORBIDDEN", err)
	}

	if _, err := e.svc.ProjectGet(
		key,
		service.ProjectGetRequest{ProjectID: ids[0]},
	); code(
		err,
	) != service.CodeForbidden {
		t.Errorf("a project-limited key reading another project = %v, want E_FORBIDDEN", err)
	}
}

func TestSecurity_T06_ListAndCountAreScopedToTheOwner(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	alice, bob := network("user:usr_a", "usr_a"), network("user:usr_b", "usr_b")

	for i := range 5 {
		if _, err := e.svc.ProjectCreate(
			bob,
			testproject.Request(fmt.Sprintf("bob %d", i)),
		); err != nil {
			t.Fatal(err)
		}

		e.clock.advance(time.Second)
	}

	mine, err := testproject.CreateWithTimeline(alice, e.svc, "alice")
	if err != nil {
		t.Fatal(err)
	}

	// Alice's project is the oldest of the ones created after Bob's; with a
	// limit of 1 an in-memory filter would return an empty page with a cursor.
	l, err := e.svc.ProjectList(alice, service.ProjectListRequest{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}

	if len(l.Projects) != 1 || l.Projects[0].ID != mine.ProjectID || l.NextCursor != nil {
		t.Errorf("alice's page = %+v, next %v", l.Projects, l.NextCursor)
	}

	if strings.Contains(l.Text, "of 6") || strings.Contains(l.Text, "bob") {
		t.Errorf("the text leaks the total of other owners:\n%s", l.Text)
	}

	n, err := e.store.Projects().Count(context.Background(), service.ProjectQuery{OwnerUserID: "usr_a"})
	if err != nil || n != 1 {
		t.Errorf("Count for alice = %d, %v", n, err)
	}
}

func TestSecurity_T06_ProjectIDIsNotAnExistenceOracle(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	alice, bob := network("user:usr_a", "usr_a"), network("user:usr_b", "usr_b")

	theirs, err := testproject.CreateWithTimeline(alice, e.svc, "alice")
	if err != nil {
		t.Fatal(err)
	}

	takenReq, freeReq := testproject.Request("xxxx"), testproject.Request("xxxx")
	takenReq.ID, freeReq.ID = theirs.ProjectID, "prj_00000zzzzz"

	_, taken := e.svc.ProjectCreate(bob, takenReq)
	_, free := e.svc.ProjectCreate(bob, freeReq)

	if code(taken) != command.CodeValidation || code(free) != command.CodeValidation {
		t.Fatalf("taken = %v, free = %v: network mode must refuse a client id the same way", taken, free)
	}

	if serviceError(t, taken).Message != serviceError(t, free).Message {
		t.Errorf("the answers differ: %q and %q", serviceError(t, taken).Message, serviceError(t, free).Message)
	}

	// Local mode keeps the client-chosen id (and E_ID_EXISTS), there is no other owner.
	if _, err := e.svc.ProjectCreate(
		e.as(ui),
		testproject.Fill(service.ProjectCreateRequest{Name: "llll", ID: "prj_00000aaaaa"}),
	); err != nil {
		t.Errorf("local create with an id: %v", err)
	}
}

func TestCommandHelp(t *testing.T) {
	t.Parallel()

	e := newEnv(t)

	list, err := e.svc.CommandHelp(e.as(ui), service.CommandHelpRequest{})
	if err != nil || len(list.Commands) == 0 || list.Text == "" {
		t.Fatalf("list = %+v, %v", list, err)
	}

	for _, c := range list.Commands {
		if c.Name == "asset.add" {
			t.Error("the list shows the internal command asset.add")
		}
	}

	// The call with no name and no domain also lists the domains (SDD-003 section 4.8); one with a domain does not.
	if len(list.Domains) != len(command.Domains()) || !strings.Contains(list.Text, "\nimage: ") {
		t.Errorf("the discovery lists %d domains, want %d, in %q", len(list.Domains), len(command.Domains()), list.Text)
	}

	imageList, err := e.svc.CommandHelp(e.as(ui), service.CommandHelpRequest{Domain: command.DomainImage})
	if err != nil || len(imageList.Commands) == 0 || len(imageList.Domains) != 0 {
		t.Errorf("image list = %+v, %v", imageList, err)
	}

	for _, d := range []string{"publish", "memory"} {
		empty, derr := e.svc.CommandHelp(e.as(ui), service.CommandHelpRequest{Domain: d})
		if derr != nil || len(empty.Commands) != 0 || !strings.Contains(empty.Text, "No edit operations") {
			t.Errorf("%s list = %+v, %v", d, empty, derr)
		}
	}

	if _, err = e.svc.CommandHelp(
		e.as(ui),
		service.CommandHelpRequest{Domain: "nope"},
	); serviceError(
		t,
		err,
	).Path != "domain" {
		t.Errorf("an unknown domain: %v", err)
	}

	one, err := e.svc.CommandHelp(e.as(ui), service.CommandHelpRequest{Name: "item.move"})
	if err != nil || one.Command == nil || one.Command.ArgsSchema["$schema"] == nil ||
		one.Command.Example["item_id"] == nil {
		t.Fatalf("detail = %+v, %v", one, err)
	}

	// VV-283: an image operation with no domain asked is found when its name is unique among the domains.
	img, err := e.svc.CommandHelp(e.as(ui), service.CommandHelpRequest{Name: "layer.add_text"})
	if err != nil || img.Command == nil || img.Command.Name != "layer.add_text" {
		t.Fatalf("layer.add_text with no domain = %+v, %v", img, err)
	}

	if !strings.HasPrefix(img.Text, "Domain: image.\n") {
		t.Errorf("the help of an operation found with no domain does not name its domain: %q", img.Text)
	}

	named, err := e.svc.CommandHelp(
		e.as(ui),
		service.CommandHelpRequest{Name: "layer.add_text", Domain: command.DomainImage},
	)
	if err != nil || strings.HasPrefix(named.Text, "Domain:") {
		t.Errorf("the help asked with domain=image = %+v, %v", named, err)
	}

	_, err = e.svc.CommandHelp(
		e.as(ui),
		service.CommandHelpRequest{Name: "layer.add_text", Domain: command.DomainVideo},
	)
	if se := serviceError(t, err); se.Code != command.CodeUnknownCommand {
		t.Errorf("layer.add_text in the video domain = %+v, want E_UNKNOWN_COMMAND", se)
	}

	_, err = e.svc.CommandHelp(e.as(ui), service.CommandHelpRequest{Name: "nope.nothing"})
	if se := serviceError(t, err); !strings.Contains(se.Hint, "domain=image") {
		t.Errorf("the hint of an unknown name does not point at the domain parameter: %q", se.Hint)
	}

	for _, name := range []string{"asset.add", "nope.nothing"} {
		_, err = e.svc.CommandHelp(e.as(ui), service.CommandHelpRequest{Name: name})
		if se := serviceError(t, err); se.Code != command.CodeUnknownCommand || se.Details["known"] == nil {
			t.Errorf("CommandHelp(%s) = %+v, want E_UNKNOWN_COMMAND with the known names", name, se)
		}
	}

	if _, err = e.svc.CommandHelp(
		context.Background(),
		service.CommandHelpRequest{},
	); code(
		err,
	) != service.CodeUnauthorized {
		t.Errorf("without a caller: %v", err)
	}
}
