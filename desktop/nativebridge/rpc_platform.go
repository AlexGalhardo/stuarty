package nativebridge

import (
	"context"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/agenthost"
	"github.com/AlexGalhardo/stuarty/service/approval"
	"github.com/AlexGalhardo/stuarty/service/connections"
)

func (s *session) callPlatform(ctx context.Context, method, payload string) (any, bool, error) {
	if res, ok, err := s.callRecordingAndChat(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callAgentLibrary(ctx, method, payload); ok {
		return res, true, err
	}
	if res, ok, err := s.callApprovalsAndPublish(ctx, method, payload); ok {
		return res, true, err
	}
	return s.callConnectionsAndKeys(ctx, method, payload)
}

func (s *session) callRecordingAndChat(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "recording.sources":
		return runRPC(payload, func(r service.RecordingSourcesRequest) (*service.RecordingSourcesResult, error) {
			return svc.RecordingSources(ctx, r)
		})
	case "recording.list":
		return runRPC(payload, func(r service.RecordingListRequest) (*service.RecordingListResult, error) {
			return svc.RecordingList(ctx, r)
		})
	case "recording.start":
		return runRPC(payload, func(r service.RecordingStartRequest) (*service.Recording, error) {
			return svc.RecordingStart(ctx, r)
		})
	case "recording.stop":
		return runRPC(payload, func(r service.RecordingRef) (*service.Recording, error) {
			return svc.RecordingStop(ctx, r)
		})
	case "recording.pause":
		return runRPC(payload, func(r service.RecordingRef) (*service.Recording, error) {
			return svc.RecordingPause(ctx, r)
		})
	case "recording.resume":
		return runRPC(payload, func(r service.RecordingRef) (*service.Recording, error) {
			return svc.RecordingResume(ctx, r)
		})
	case "recording.cancel":
		return runRPC(payload, func(r service.RecordingRef) (*service.Recording, error) {
			return svc.RecordingCancel(ctx, r)
		})
	case "recording.confirm":
		return runRPC(payload, func(r service.RecordingConfirmRequest) (*service.Recording, error) {
			return svc.RecordingConfirm(ctx, r)
		})
	case "recording.dismiss":
		return runRPC(payload, func(r service.RecordingRef) (*service.Recording, error) {
			return svc.RecordingDismiss(ctx, r)
		})
	case "chat.profiles":
		return runRPC(payload, func(r service.AgentProfileListRequest) (*service.AgentProfileListResult, error) {
			return svc.AgentProfileList(ctx, r)
		})
	case "chat.profile_set":
		return runRPC(payload, func(r service.AgentProfileSetRequest) (*agenthost.Profile, error) {
			return svc.AgentProfileSet(ctx, r)
		})
	case "chat.sessions":
		return runRPC(payload, func(r service.ChatSessionListRequest) (*service.ChatSessionListResult, error) {
			return svc.ChatSessionList(ctx, r)
		})
	case "chat.start":
		return runRPC(payload, func(r service.ChatSessionStartRequest) (*service.ChatSession, error) {
			return svc.ChatSessionStart(ctx, r)
		})
	case "chat.send":
		return runRPC(payload, func(r service.ChatSendRequest) (*service.ChatSession, error) {
			return svc.ChatSend(ctx, r)
		})
	case "chat.permission":
		return runRPC(payload, func(r service.ChatAnswerRequest) (*service.ChatSession, error) {
			return svc.ChatAnswerPermission(ctx, r)
		})
	case "inbox.list":
		return runRPC(payload, func(r service.InboxListRequest) (*service.InboxListResult, error) {
			return svc.InboxList(ctx, r)
		})
	default:
		return nil, false, nil
	}
}

func (s *session) callAgentLibrary(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "skill.list":
		return runRPC(payload, func(r service.SkillListRequest) (*service.LibraryListResult, error) {
			return svc.SkillList(ctx, r)
		})
	case "skill.get":
		return runRPC(payload, func(r service.LibraryRef) (*service.SkillGetResult, error) {
			return svc.SkillGet(ctx, r)
		})
	case "skill.write":
		return runRPC(payload, func(r service.SkillWriteRequest) (*service.SkillWriteResult, error) {
			return svc.SkillWrite(ctx, r)
		})
	case "skill.mark_reviewed":
		return runRPC(payload, func(r service.SkillReviewRequest) (*service.SkillReviewResult, error) {
			return svc.SkillMarkReviewed(ctx, r)
		})
	case "prompt.list":
		return runRPC(payload, func(r service.PromptListRequest) (*service.LibraryListResult, error) {
			return svc.PromptList(ctx, r)
		})
	case "prompt.get":
		return runRPC(payload, func(r service.LibraryRef) (*service.PromptGetResult, error) {
			return svc.PromptGet(ctx, r)
		})
	case "prompt.write":
		return runRPC(payload, func(r service.PromptWriteRequest) (*service.PromptWriteResult, error) {
			return svc.PromptWrite(ctx, r)
		})
	case "memory.list":
		return runRPC(payload, func(r service.MemoryListRequest) (*service.LibraryListResult, error) {
			return svc.MemoryList(ctx, r)
		})
	case "memory.get":
		return runRPC(payload, func(r service.LibraryRef) (*service.MemoryGetResult, error) {
			return svc.MemoryGet(ctx, r)
		})
	case "memory.write":
		return runRPC(payload, func(r service.MemoryWriteRequest) (*service.MemoryWriteResult, error) {
			return svc.MemoryWrite(ctx, r)
		})
	case "memory.remove":
		return runRPC(payload, func(r service.LibraryRef) (*service.LibraryRemoveResult, error) {
			return svc.MemoryRemove(ctx, r)
		})
	default:
		return nil, false, nil
	}
}

func (s *session) callApprovalsAndPublish(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "approval.list":
		return runRPC(payload, func(r service.ApprovalListRequest) (*service.ApprovalListResult, error) {
			return svc.ApprovalList(ctx, r)
		})
	case "approval.decide":
		return runRPC(payload, func(r service.ApprovalDecideRequest) (*approval.Request, error) {
			return svc.ApprovalDecide(ctx, r)
		})
	case "approval.rule_list":
		return runRPC(payload, func(r service.ApprovalRuleListRequest) (*service.ApprovalRuleListResult, error) {
			return svc.ApprovalRuleList(ctx, r)
		})
	case "approval.rule_set":
		return runRPC(payload, func(r service.ApprovalRuleSetRequest) (*approval.RuleView, error) {
			return svc.ApprovalRuleSet(ctx, r)
		})
	case "approval.rule_remove":
		return runRPC(payload, func(r service.ApprovalRef) (*approval.RuleView, error) {
			return svc.ApprovalRuleRemove(ctx, r)
		})
	case "cost.summary":
		return runRPC(payload, func(r service.CostSummaryRequest) (*service.CostSummaryResult, error) {
			return svc.CostSummary(ctx, r)
		})
	case "cost.ceiling_set":
		return runRPC(payload, func(r service.CostCeilingSetRequest) (*service.CostSummaryResult, error) {
			return svc.CostCeilingSet(ctx, r)
		})
	case "publication.list":
		return runRPC(payload, func(r service.PublicationListRequest) (*service.PublicationListResult, error) {
			return svc.PublicationList(ctx, r)
		})
	case "publication.create":
		return runRPC(payload, func(r service.PublicationCreateRequest) (*service.Publication, error) {
			return svc.PublicationCreate(ctx, r)
		})
	case "publication.schedule":
		return runRPC(payload, func(r service.PublicationScheduleRequest) (*service.Publication, error) {
			return svc.PublicationSchedule(ctx, r)
		})
	case "publication.cancel":
		return runRPC(payload, func(r service.PublicationCancelRequest) (*service.Publication, error) {
			return svc.PublicationCancel(ctx, r)
		})
	case "calendar.plan":
		return runRPC(payload, func(r service.CalendarPlanRequest) (*service.CalendarPlanResult, error) {
			return svc.CalendarPlan(ctx, r)
		})
	case "calendar.day_set":
		return runRPC(payload, func(r service.CalendarDaySetRequest) (*service.CalendarDay, error) {
			return svc.CalendarDaySet(ctx, r)
		})
	case "calendar.quiet_set":
		return runRPC(payload, func(r service.CalendarQuietSetRequest) (*service.CalendarDay, error) {
			return svc.CalendarQuietSet(ctx, r)
		})
	case "calendar.slot_save":
		return runRPC(payload, func(r service.CalendarSlotSaveRequest) (*service.CalendarSlot, error) {
			return svc.CalendarSlotSave(ctx, r)
		})
	case "calendar.export":
		return runRPC(payload, func(r service.CalendarExportRequest) (*service.CalendarExportResult, error) {
			return svc.CalendarExport(ctx, r)
		})
	default:
		return nil, false, nil
	}
}

func (s *session) callConnectionsAndKeys(ctx context.Context, method, payload string) (any, bool, error) {
	svc := s.owner.Service
	switch method {
	case "connection.list":
		return runRPC(payload, func(r service.ConnectionListRequest) (*service.ConnectionListResult, error) {
			return svc.ConnectionList(ctx, r)
		})
	case "connection.create":
		return runRPC(payload, func(r service.ConnectionCreateRequest) (*connections.Connection, error) {
			return svc.ConnectionCreate(ctx, r)
		})
	case "connection.remove":
		return runRPC(payload, func(r service.ConnectionRef) (*connections.Connection, error) {
			return svc.ConnectionRemove(ctx, r)
		})
	case "provider.list":
		return runRPC(payload, func(r service.ProviderListRequest) (*service.ProviderListResult, error) {
			return svc.ProviderList(ctx, r)
		})
	case "social.networks":
		return runRPC(payload, func(r service.SocialNetworkListRequest) (*service.SocialNetworkListResult, error) {
			return svc.SocialNetworkList(ctx, r)
		})
	case "social.accounts":
		return runRPC(payload, func(r service.SocialAccountListRequest) (*service.SocialAccountListResult, error) {
			return svc.SocialAccountList(ctx, r)
		})
	case "webhook.list":
		return runRPC(payload, func(r service.WebhookListRequest) (*service.WebhookListResult, error) {
			return svc.WebhookList(ctx, r)
		})
	case "webhook.create":
		return runRPC(payload, func(r service.WebhookCreateRequest) (*service.WebhookSecretResult, error) {
			return svc.WebhookCreate(ctx, r)
		})
	case "webhook.remove":
		return runRPC(payload, func(r service.WebhookRef) (*service.Webhook, error) {
			return svc.WebhookRemove(ctx, r)
		})
	case "tools.status":
		return runRPC(payload, func(r service.ToolsStatusRequest) (*service.ToolsStatusResult, error) {
			return svc.ToolsStatus(ctx, r)
		})
	case "tools.install":
		return runRPC(payload, func(r service.ToolsInstallRequest) (*service.ToolsInstallResult, error) {
			return svc.ToolsInstall(ctx, r)
		})
	case "key.list":
		return runRPC(payload, func(r service.KeyListRequest) (*service.KeyListResult, error) {
			return svc.KeyList(ctx, r)
		})
	case "key.create":
		return runRPC(payload, func(r service.KeyCreateRequest) (*service.KeyCreateResult, error) {
			return svc.KeyCreate(ctx, r)
		})
	case "key.revoke":
		return runRPC(payload, func(r service.KeyRevokeRequest) (*service.Key, error) {
			return svc.KeyRevoke(ctx, r)
		})
	default:
		return nil, false, nil
	}
}
