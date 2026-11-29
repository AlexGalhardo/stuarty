package servicetest

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/approval"
	"github.com/AlexGalhardo/stuarty/service/testproject"
)

const foreignCanary = "foreigncanary"

// foreignWorld is a project that a key is not limited to: each kind of thing it holds has the canary in what a
// reader sees, and ids are the ids that name them.
type foreignWorld struct {
	e             *env
	mine, foreign string
	ids           []string
}

func newForeignWorld(t *testing.T) *foreignWorld {
	t.Helper()

	e := keysEnv(t)
	w := &foreignWorld{e: e, mine: e.newProject("mine"), foreign: e.newProject(foreignCanary + " project")}
	ctx, person := context.Background(), e.asPerson()

	must := func(what string, err error) {
		t.Helper()

		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}

	_, err := e.svc.BriefSet(person, service.BriefSetRequest{ProjectID: w.foreign, Text: foreignCanary + " brief"})
	must("brief", err)

	text, err := e.svc.TextWrite(person, service.TextWriteRequest{
		ProjectID: w.foreign, Title: foreignCanary + " text", Text: foreignCanary + " body",
	})
	must("text", err)

	var textItem struct {
		Item struct {
			ItemID string `json:"item_id"`
			ID     string `json:"id"`
		} `json:"item"`
		ItemID string `json:"item_id"`
	}

	raw, err := json.Marshal(text)
	must("text", err)
	must("text", json.Unmarshal(raw, &textItem))

	timelines, err := e.store.Productions().ActiveTimelines(ctx, w.foreign)
	must("timelines", err)

	e.mustEdit(ui, w.foreign, 0, op("track.add", `{"kind":"visual","name":"`+foreignCanary+`"}`))

	_, err = e.svc.CheckpointCreate(person, service.CheckpointCreateRequest{
		ProjectID: w.foreign, Name: foreignCanary + " mark",
	})
	must("checkpoint", err)

	job := service.JobRow{
		ID: "job_f0re1gnj0b", Kind: "export", ProjectID: &w.foreign, Actor: "local:" + foreignCanary, State: "queued",
		CreatedMs: 1, UpdatedMs: 1,
	}

	must("job", e.store.Write(ctx, func(ctx context.Context, tx service.Tx) error {
		return tx.Jobs().CreateLimited(ctx, job, nil)
	}))

	now := e.clock.now().UnixMilli()
	request := approval.Row{
		ID: e.newID("apr"), Actor: "local:mcp", Kind: "publish.post", Summary: foreignCanary + " request",
		ProjectID: w.foreign, PayloadRef: "draft:1", Estimate: core.Money{}, State: approval.StatePending,
		CreatedMs: now, ExpiresMs: now + approval.ExpireAfter.Milliseconds(),
	}
	must("approval", e.store.Approvals().InsertRequest(ctx, &request))

	w.ids = []string{w.foreign, job.ID, request.ID}

	for _, id := range []string{textItem.Item.ItemID, textItem.Item.ID, textItem.ItemID} {
		if id != "" {
			w.ids = append(w.ids, id)
		}
	}

	for _, tl := range timelines {
		w.ids = append(w.ids, tl.TimelineID, tl.ItemID)
	}

	if len(w.ids) < 5 {
		t.Fatalf("the project was seeded with %v only", w.ids)
	}

	return w
}

// idField says whether a string field of a request names something by its id. A cursor is a place in a list and
// not an id: one that is not valid refuses the request, and the list would not be read at all.
func idField(name string) bool {
	return name == "ID" || name == "Ref" || name == "Scope" || strings.HasSuffix(name, "ID") ||
		strings.HasSuffix(name, "IDs")
}

// fillIDs gives every id of a request, in the nested members and the lists too, the value id. The project of the
// request itself is project when that is not empty.
func fillIDs(v reflect.Value, project, id string, depth int) {
	if depth > 4 {
		return
	}

	for f := range v.Type().Fields() {
		field := v.FieldByIndex(f.Index)
		if !field.CanSet() {
			continue
		}

		switch {
		case field.Kind() == reflect.String && f.Name == "ProjectID" && project != "":
			field.SetString(project)
		case field.Kind() == reflect.String && idField(f.Name):
			field.SetString(id)
		case field.Kind() == reflect.Pointer && field.Type().Elem().Kind() == reflect.String && idField(f.Name):
			field.Set(reflect.New(field.Type().Elem()))
			field.Elem().SetString(id)
		case field.Kind() == reflect.Slice && field.Type().Elem().Kind() == reflect.String && idField(f.Name):
			field.Set(reflect.MakeSlice(field.Type(), 1, 1))
			field.Index(0).SetString(id)
		case field.Kind() == reflect.Slice && field.Type().Elem().Kind() == reflect.Struct:
			field.Set(reflect.MakeSlice(field.Type(), 1, 1))
			fillIDs(field.Index(0), "", id, depth+1)
		case field.Kind() == reflect.Struct:
			fillIDs(field, "", id, depth+1)
		}
	}
}

// each calls every operation of the Service with every id of the other project, with the request's own project
// left out, the key's or the other one.
func (w *foreignWorld) each(ctx context.Context, seen func(method, id, answer string)) int {
	value := reflect.ValueOf(w.e.svc)
	calls := 0

	for m := range reflect.TypeFor[service.Service]().Methods() {
		if m.Type.NumIn() != 2 || m.Type.In(1).Kind() != reflect.Struct {
			continue
		}

		// With no other id, the project stands alone: a timeline named beside it has a check of its own, which
		// would hide that the one of the project is missing.
		for _, id := range append([]string{""}, w.ids...) {
			for _, project := range []string{"", w.mine, w.foreign} {
				req := reflect.New(m.Type.In(1)).Elem()
				fillIDs(req, project, id, 0)

				out := value.MethodByName(m.Name).Call([]reflect.Value{reflect.ValueOf(ctx), req})
				calls++

				raw, err := json.Marshal(out[0].Interface())
				if err != nil {
					raw = fmt.Appendf(nil, "%+v", out[0].Interface())
				}

				failure, _ := reflect.TypeAssert[error](out[1])
				seen(m.Name, id, string(raw)+fmt.Sprintf(" %+v", failure))
			}
		}
	}

	return calls
}

// state is what the other project holds, as a person reads it.
func (w *foreignWorld) state(t *testing.T) string {
	t.Helper()

	person := w.e.asPerson()

	var all []string

	add := func(v any, err error) {
		t.Helper()

		raw, merr := json.Marshal(v)
		if err != nil || merr != nil {
			t.Fatalf("%v %v", err, merr)
		}

		all = append(all, string(raw))
	}

	add(w.e.svc.ProjectDescribe(person, service.ProjectDescribeRequest{ProjectID: w.foreign}))
	add(w.e.svc.TextList(person, service.TextListRequest{ProjectID: w.foreign}))
	add(w.e.svc.JobList(person, service.JobListRequest{ProjectID: w.foreign}))
	add(w.e.svc.ApprovalList(person, service.ApprovalListRequest{State: "all"}))
	add(w.e.svc.HistoryList(person, service.HistoryListRequest{ProjectID: w.foreign}))
	add(w.e.svc.CheckpointList(person, service.CheckpointListRequest{ProjectID: w.foreign}))

	return strings.Join(all, "\n")
}

// No operation shows a key limited to a project anything of another one, or changes it, whatever member of the
// request carries its ids, nested members and lists included. The operations come from the Service, so a new
// one is called too (SDD-007 section 3.11 item 6, T-302).
func TestSecurity_T302_NoIDOfAnotherProjectLeadsALimitedKeyToIt(t *testing.T) {
	t.Parallel()

	w := newForeignWorld(t)
	before := w.state(t)

	key := service.WithCaller(context.Background(), service.Caller{
		Actor: "key:key_0000000001", Scopes: []string{"read", "edit", "media", "render"}, ProjectID: w.mine,
	})

	calls := w.each(key, func(method, id, answer string) {
		if at := strings.Index(answer, foreignCanary); at >= 0 {
			t.Errorf("%s with %s shows another project: %.200s", method, id, answer[max(0, at-100):])
		}
	})

	if after := w.state(t); after != before {
		t.Errorf("the other project changed from\n%s\nto\n%s", before, after)
	}

	if calls < 2000 {
		t.Errorf("only %d calls were made", calls)
	}

	// The control: the same calls show the canary to a caller with no limit, so the requests do reach the data.
	shown := map[string]bool{}

	w.each(service.WithCaller(context.Background(), service.Caller{
		Actor: "key:key_0000000002", Scopes: []string{"read"},
	}), func(method, _, answer string) {
		if strings.Contains(answer, foreignCanary) {
			shown[method] = true
		}
	})

	for _, method := range []string{
		"ProjectList", "ProjectDescribe", "TextList", "TextGet", "BriefGet", "JobGet", "ApprovalGet", "ApprovalList",
		"CheckpointList",
	} {
		if !shown[method] {
			t.Errorf("%s shows nothing of the project to a key with no limit: the test does not reach it", method)
		}
	}
}

// A project that is given the id of one that was deleted is not the project of the keys of the old one, and the
// trash changes nothing about a key (SDD-007 section 3.11 item 12, T-302).
func TestSecurity_T302_AReusedProjectIDRevivesNoKey(t *testing.T) {
	t.Parallel()

	e := keysEnv(t)
	person := e.asPerson()
	project := e.newProject("first")

	count := func() int {
		t.Helper()

		list, err := e.svc.KeyList(person, service.KeyListRequest{})
		if err != nil {
			t.Fatal(err)
		}

		return len(list.Keys)
	}

	if _, err := e.svc.KeyCreate(person, service.KeyCreateRequest{
		Name: "k", Scopes: []string{"read"}, ProjectID: project,
	}); err != nil {
		t.Fatal(err)
	}

	for _, step := range []func(context.Context, service.ProjectTrashRequest) (*service.ProjectStateResult, error){
		e.svc.ProjectTrash, e.svc.ProjectRestore, e.svc.ProjectTrash,
	} {
		if _, err := step(person, service.ProjectTrashRequest{ProjectID: project}); err != nil {
			t.Fatal(err)
		}

		if n := count(); n != 1 {
			t.Errorf("%d keys after the trash or the restore, want 1", n)
		}
	}

	if _, err := e.svc.TrashEmpty(person, service.TrashEmptyRequest{ProjectID: project}); err != nil {
		t.Fatal(err)
	}

	again := testproject.Request("second")
	again.ID = project

	if _, err := e.svc.ProjectCreate(e.as("local:mcp"), again); err != nil {
		t.Fatalf("a project with the id of a deleted one: %v", err)
	}

	if n := count(); n != 0 {
		t.Errorf("%d keys reach the new project with the old id", n)
	}
}
