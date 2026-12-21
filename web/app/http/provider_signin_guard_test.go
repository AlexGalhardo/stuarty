package httpapi_test

import (
	"maps"
	"net/http"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/connections/oauth"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
)

// Epic 12 (SDD-007 section 3.6 item 4, T-75, T-76): the sign-in page of an AI provider is exactly one more
// page a provider may send the browser to, with the same conditions as the one of a social network, and
// nothing else is let in.

func TestSecurity_T76_GuardExceptionIsOnePathAndOneNavigation(t *testing.T) {
	t.Parallel()

	if httpapi.ProviderSignInCallbackPath != oauth.CallbackPath {
		t.Fatalf("the guard names %q and the sign-in %q", httpapi.ProviderSignInCallbackPath, oauth.CallbackPath)
	}

	h := newHarness(t)

	navigate := map[string]string{
		"Sec-Fetch-Site": "cross-site",
		"Sec-Fetch-Mode": "navigate",
		"Sec-Fetch-Dest": "document",
	}
	with := func(extra map[string]string) map[string]string {
		out := map[string]string{}

		maps.Copy(out, navigate)
		maps.Copy(out, extra)

		return out
	}

	if res := h.do(
		req{path: httpapi.ProviderSignInCallbackPath, headers: navigate},
	); res.status == http.StatusForbidden {
		t.Errorf("the cross-site navigation to the provider sign-in page = %d, want it let in", res.status)
	}

	for name, r := range map[string]req{
		"a fetch": {
			path:    httpapi.ProviderSignInCallbackPath,
			headers: map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"},
		},
		"a frame": {
			path:    httpapi.ProviderSignInCallbackPath,
			headers: map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "iframe"},
		},
		"a POST":                 {method: http.MethodPost, path: httpapi.ProviderSignInCallbackPath, body: "{}", headers: navigate},
		"an Origin":              {path: httpapi.ProviderSignInCallbackPath, headers: with(map[string]string{"Origin": "http://evil.example"})},
		"a trailing slash":       {path: httpapi.ProviderSignInCallbackPath + "/", headers: navigate},
		"a longer path":          {path: httpapi.ProviderSignInCallbackPath + "x", headers: navigate},
		"a sibling of the path":  {path: "/auth/login", headers: navigate},
		"the launch address":     {path: "/auth/launch?code=x", headers: navigate},
		"the page of the social": {path: "/connections", headers: navigate},
		"the completion by a navigation": {
			method: http.MethodPost, path: "/api/v1/providers/signin/complete", body: `{"state":"x"}`, headers: navigate,
		},
		"the begin by a navigation": {
			method: http.MethodPost, path: "/api/v1/providers/signin", body: `{"provider":"openai"}`, headers: navigate,
		},
	} {
		if res := h.do(r); res.status != http.StatusForbidden {
			t.Errorf("%s = %d, want 403", name, res.status)
		}
	}
}
