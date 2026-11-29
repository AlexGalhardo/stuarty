package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/chat"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// SDD-017 section 14.5: what a failed model request means to the person, whether it ends the session, and whether
// its reservation is kept, for each status a provider answers. Only an unknown model is about the tools.
func TestAFailedStepHasItsReasonAndItsCost(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		status    int
		code      string
		reason    string
		ends, pay bool
	}{
		{400, "invalid_request_error", chat.ReasonProviderRefused, false, false},
		{400, "context_length_exceeded", chat.ReasonContextFull, false, false},
		{400, "content_policy_violation", chat.ReasonProviderRefused, false, false},
		{401, "", chat.ReasonProviderAuth, true, false},
		{402, "", chat.ReasonProviderRefused, false, false},
		{403, "", chat.ReasonProviderAuth, true, false},
		{404, "", chat.ReasonModelNoTools, true, false},
		{413, "", chat.ReasonContextFull, false, false},
		{422, "", chat.ReasonProviderRefused, false, false},
		{429, "", chat.ReasonRateLimited, false, false},
		{429, "subscription_sharing_usage_limit_exceeded", chat.ReasonPlanLimit, false, false},
		{500, "", chat.ReasonProviderUnavailable, false, true},
		{503, "", chat.ReasonProviderUnavailable, false, true},
	} {
		err := fmt.Errorf("a step: %w", wire.StatusError(
			tc.status, "", fmt.Appendf(nil, `{"error":{"code":%q}}`, tc.code),
		))

		reason := providerReason(err)
		if reason != tc.reason || chat.ReasonEnds(reason) != tc.ends || sent(err) != tc.pay {
			t.Errorf("%d %q = %s (ends %v, kept %v), want %s (%v, %v)", tc.status, tc.code,
				reason, chat.ReasonEnds(reason), sent(err), tc.reason, tc.ends, tc.pay)
		}
	}

	for name, tc := range map[string]struct {
		err    error
		reason string
		pay    bool
	}{
		"an unreadable answer": {
			&providers.Error{Kind: providers.KindUnreadable, Status: 200}, chat.ReasonModelUnreadable, true,
		},
		"no answer in time": {&providers.Error{Kind: providers.KindTimeout}, chat.ReasonProviderUnavailable, true},
		"a sign-in refused by the provider": {
			&providers.Error{Kind: providers.KindAuth, Code: providers.CodeNeedsSignIn}, chat.ReasonNeedsSignIn, false,
		},
		"a sign-in to do again": {connections.ErrNeedsSignIn, chat.ReasonNeedsSignIn, false},
		"a ChatGPT sign-in":     {errChatSignIn, chat.ReasonSignInNotSupported, false},
		"a cancel in flight":    {context.Canceled, chat.ReasonProviderUnavailable, true},
	} {
		if reason := providerReason(tc.err); reason != tc.reason || sent(tc.err) != tc.pay {
			t.Errorf("%s = %s (kept %v), want %s (%v)", name, reason, sent(tc.err), tc.reason, tc.pay)
		}
	}
}
