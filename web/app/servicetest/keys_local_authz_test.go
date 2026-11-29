package servicetest

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/auth"
	httpapi "github.com/AlexGalhardo/stuarty/web/app/http"
)

// personOnlyOperations are the operations a key never does whatever scopes it holds: they are for a person
// (SDD-007 section 3.11 item 5). The test below walks every method of service.Service: a method that answers a
// key differently from this list and from service.Scopes fails it, so a new operation has to be given its rule.
var personOnlyOperations = []string{
	"KeyCreate", "KeyList", "KeyRevoke",
	"ApprovalDecide", "ApprovalRuleSet", "ApprovalRuleRemove", "CostCeilingSet",
	"AssetReveal",
	"AgentProfileSet", "AgentProfileRemove", "ChatSessionStart", "ChatSend", "ChatCancel", "ChatAnswerPermission",
	"ChatSessionDelete",
	"RecordingStart", "RecordingResume", "RecordingConfirm", "RecordingDismiss",
	"RecordingProposalDecide", "RecordingUploadBegin", "RecordingUploadChunk", "RecordingUploadFinish",
	"ProviderSignInBegin", "ProviderSignInComplete", "ProviderPriceSet",
	"SocialConnectComplete", "SocialAccountSelect", "SocialPriceSet", "ConnectionRemove",
	"CalendarQuietSet",
}

// validatesBeforeTheProject are the operations that check the shape of a request before they hold its project to
// the key. They still hold it before anything is read or written; TestSecurity_T302 calls them with a valid request.
var validatesBeforeTheProject = []string{"RecordingPrepare"}

// notCallable are the methods whose shape is not (ctx, request) and an error: they are not operations a key
// calls with a body.
var notCallable = map[string]string{}

var keyScopeSets = [][]string{
	{"read"}, {"edit"}, {"media"}, {"render"}, {"read", "edit", "media", "render"},
}

func errCode(err error) string {
	if se, ok := errors.AsType[*service.Error](err); ok {
		return se.Code
	}

	if err == nil {
		return ""
	}

	return "<" + err.Error() + ">"
}

// isScopeRefusal tells the refusal for a scope that the key does not hold from the refusal for a project.
func isScopeRefusal(err error) bool {
	se, ok := errors.AsType[*service.Error](err)

	return ok && se.Code == service.CodeForbidden &&
		(se.Details["scope"] != nil || strings.Contains(se.Message, "lacks the"))
}

// Every method of the Service, for every combination of scopes and project limit of a key of local mode
// (SDD-007 section 3.11 item 5, T-301). Every adapter (HTTP, MCP, the CLI) ends in these methods, so what a key
// can do is what they answer.
func TestSecurity_T301_EveryServiceOperationAgainstEveryKey(t *testing.T) {
	t.Parallel()

	e := newEnvWith(t, func(e *env, o *service.Options) {
		o.Keys = auth.NewLocalKeys(e.store.DB(), nil, nil).Store()
	})
	mine, other := e.newProject("mine"), e.newProject("other")

	svcType := reflect.TypeFor[service.Service]()
	value := reflect.ValueOf(e.svc)

	calls := 0

	for m := range svcType.Methods() {
		scope, listed := service.Scopes[m.Name]
		if !listed {
			t.Errorf("%s has no scope in service.Scopes: it has no rule for a key", m.Name)

			continue
		}

		mt := m.Type
		if mt.NumIn() != 2 || mt.NumOut() != 2 || mt.In(0) != reflect.TypeFor[context.Context]() ||
			mt.Out(1) != reflect.TypeFor[error]() || mt.In(1).Kind() != reflect.Struct {
			if _, skip := notCallable[m.Name]; !skip {
				t.Errorf("%s has a shape this test cannot call (%s): give it a rule in notCallable", m.Name, mt)
			}

			continue
		}

		person := slices.Contains(personOnlyOperations, m.Name)

		// The routes of the registry that take a second scope (a job of media or transcription is cancelled with
		// media): the key holds the operation with either.
		alsoScope := ""

		for _, ep := range httpapi.Endpoints {
			if ep.Service == m.Name {
				alsoScope = ep.AlsoScope
			}
		}

		for _, scopes := range keyScopeSets {
			for _, limit := range []string{"none", "own", "other"} {
				c := service.Caller{Actor: "key:key_0000000001", Scopes: scopes}

				switch limit {
				case "own":
					c.ProjectID = mine
				case "other":
					c.ProjectID = other
				}

				req := reflect.New(mt.In(1)).Elem()
				if f := req.FieldByName("ProjectID"); f.IsValid() && f.Kind() == reflect.String && f.CanSet() {
					f.SetString(mine)
				}

				out := value.MethodByName(m.Name).
					Call([]reflect.Value{reflect.ValueOf(service.WithCaller(t.Context(), c)), req})
				err, _ := reflect.TypeAssert[error](out[1])
				calls++

				code := errCode(err)
				validatesFirst := code == command.CodeValidation && slices.Contains(validatesBeforeTheProject, m.Name)
				has := slices.Contains(scopes, scope) || (alsoScope != "" && slices.Contains(scopes, alsoScope))

				switch {
				case code == service.CodeUnauthorized:
					t.Errorf("%s with %v and project %s: unauthorized", m.Name, scopes, limit)
				case person && has && code != service.CodePrivilegedSession && code != service.CodeLocked:
					t.Errorf("%s with %v and project %s: a key got %q (%v), want %s",
						m.Name, scopes, limit, code, err, service.CodePrivilegedSession)
				case person && !has && code != service.CodePrivilegedSession && !isScopeRefusal(err):
					t.Errorf("%s with %v and project %s: a key got %q (%v)", m.Name, scopes, limit, code, err)
				case !person && !has && !isScopeRefusal(err):
					// A request that needs a scope the key does not hold is refused for that scope, whatever
					// else is wrong with it, because the caller is checked first (ADR-0008).
					t.Errorf(
						"%s with %v and project %s: lacks %s but got %q (%v)",
						m.Name,
						scopes,
						limit,
						scope,
						code,
						err,
					)
				case !person && has && code == service.CodePrivilegedSession:
					t.Errorf(
						"%s with %v and project %s: refused as not a person, but is not a person operation",
						m.Name,
						scopes,
						limit,
					)
				case !person && has && limit == "none" && code == service.CodeForbidden && !isScopeRefusal(err):
					t.Errorf("%s with %v and no project limit: refused for a project: %v", m.Name, scopes, err)
				case !person && has && limit == "other" && hasProjectField(mt.In(1)) && code != service.CodeForbidden &&
					code != command.CodeNotFound && !isScopeRefusal(err) && !validatesFirst:
					// The id of another project in the request is held to the key before anything is read.
					t.Errorf("%s with %v: a key of another project got %q (%v)", m.Name, scopes, code, err)
				}
			}
		}
	}

	if calls < 1500 {
		t.Errorf("only %d calls were checked", calls)
	}
}

func hasProjectField(t reflect.Type) bool {
	f, ok := t.FieldByName("ProjectID")

	return ok && f.Type.Kind() == reflect.String
}
