// Package contract holds the parity and contract tests of the agent surfaces
// (SDD-003 section 7, NFR-025): one scenario is driven through the in-process
// Service, the HTTP API, the CLI and the MCP tools, and the results, the errors
// and the final project document must be the same.
package contract

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/engine/ffmpeg"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/contract/testenv"
)

// loadScenario reads a scenario of web/contract/scenarios.
func loadScenario(t *testing.T, name string) (steps []step, fixtures map[string]string) {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("scenarios", name+".json"))
	if err != nil {
		t.Fatal(err)
	}

	var sc struct {
		Steps    []step            `json:"steps"`
		Fixtures map[string]string `json:"fixtures"`
	}

	if err := json.Unmarshal(raw, &sc); err != nil {
		t.Fatalf("scenario %s: %v", name, err)
	}

	return sc.Steps, sc.Fixtures
}

// withFixtures replaces $name by the path of the fixture written in the
// environment of the driver.
func withFixtures(t *testing.T, d driver, s step, fixtures map[string]string) step {
	t.Helper()

	args := string(s.Args)

	for name, content := range fixtures {
		var path string
		if fw, ok := d.(fixtureWriter); ok {
			path = fw.writeFixture(t, name)
		} else {
			path = d.env().WriteFile(t, name+".mov", content)
		}

		args = strings.ReplaceAll(args, `"$`+name+`"`, mustJSON(t, path))
	}

	s.Args = json.RawMessage(args)

	return s
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()

	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}

// timelineMember finds the timeline ids a result names, in order: a scenario reads the first as "$timeline:0".
var timelineMember = regexp.MustCompile(`"timeline_id":\s*"(prj_[0-9a-hjkmnp-tv-z]{10})"`)

var jobID = regexp.MustCompile(`job_[0-9a-hjkmnp-tv-z]{10}`)

// mcpSession is the session id the MCP server appends to the actor label of a client (VV-026,
// web/app/mcp sessionLabel); the other surfaces have no session, so it is dropped to compare them.
var mcpSession = regexp.MustCompile(`(local:contract)-[0-9a-hjkmnp-tv-z]{6}\b`)

// templateID is the identifier a saved template is given: the Service makes it, so a scenario reads it back by
// the template name, as "$template:name=Quote card". There is no positional form: the built-in templates come
// first in a list and their number grows (VV-299).
var templateID = regexp.MustCompile(`tpl_[0-9a-hjkmnp-tv-z]{10}`)

// itemID is the identifier of a project item (SDD-000 section 2), read back as "$item:n".
var itemID = regexp.MustCompile(`pit_[0-9a-hjkmnp-tv-z]{10}`)

// normalize makes a result comparable across runs: job identifiers and
// workspace paths are placeholders, and the text and the bulk members are
// dropped (the text is compared on its own).
func normalize(t *testing.T, d driver, raw json.RawMessage) string {
	t.Helper()

	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}

	ws := string(d.env().Dir)
	files := d.env().Files

	var walk func(any) any

	walk = func(x any) any {
		switch x := x.(type) {
		case map[string]any:
			delete(x, "text")
			delete(x, "document")

			for k, e := range x {
				x[k] = walk(e)
			}

			return x
		case []any:
			for i, e := range x {
				x[i] = walk(e)
			}

			return x
		case string:
			for _, dir := range []string{ws, filepath.ToSlash(ws), files, filepath.ToSlash(files)} {
				x = strings.ReplaceAll(x, dir, "<dir>")
			}

			x = strings.ReplaceAll(x, "\\", "/")

			return mcpSession.ReplaceAllString(
				templateID.ReplaceAllString(jobID.ReplaceAllString(x, "job_X"), "tpl_X"),
				"$1",
			)
		}

		return x
	}

	out, err := json.Marshal(walk(v))
	if err != nil {
		t.Fatal(err)
	}

	return string(out)
}

func normalizeText(d driver, text string) string {
	for _, dir := range []string{string(d.env().Dir), d.env().Files} {
		text = strings.ReplaceAll(text, dir, "<dir>")
	}

	text = templateID.ReplaceAllString(jobID.ReplaceAllString(strings.ReplaceAll(text, "\\", "/"), "job_X"), "tpl_X")

	return mcpSession.ReplaceAllString(text, "$1")
}

// surfaceNames and toolNames are the words a hint uses for the commands of a surface (service.Surface).
var (
	surfaceNames = regexp.MustCompile(
		`project:(list|show|create|trash)|command:help|media:(import|inspect)|job:(show|cancel)|font:import|` +
			`(GET|POST) /api/v1|go back to the projects page|with transcribe |--as-new`)
	toolNames = regexp.MustCompile(
		`(project_list|project_create|project_get|project_trash|command_help|media_import|media_inspect|` +
			`job_start|job_get|job_cancel|font_import|as_new)`)
)

func errorLine(doc *service.ErrorDocument) string {
	if doc == nil {
		return ""
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return err.Error()
	}

	// Through a map the members come out in key order, whatever the surface that
	// decoded them put them in.
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return err.Error()
	}

	// The hint names the commands of the surface that answered (VV-101, SDD-003 section 1.4), so only
	// its presence is compared; code, message and details are equal on every surface.
	if m, ok := generic.(map[string]any); ok {
		if h, _ := m["hint"].(string); surfaceNames.MatchString(h) || toolNames.MatchString(h) {
			m["hint"] = "<hint>"
		}
	}

	canonical, err := json.Marshal(generic)
	if err != nil {
		return err.Error()
	}

	return string(canonical)
}

type outcome struct {
	result, text, fail string
	// unsettled marks a step whose answer said how far a job had got on this run, not what the surface does
	// (an import that returned before its jobs ended, VV-277): its result and text are compared with no other run.
	unsettled bool
}

// settled says whether the result and the text of a step can be compared between two runs: neither of them
// answered before the work it reports on had ended.
func settled(a, b outcome) bool { return !a.unsettled && !b.unsettled }

// runAs sends a step of another actor straight to the Service of the workspace.
func runAs(t *testing.T, d driver, s step) {
	t.Helper()

	if _, err := callService(testenv.Caller("local:"+s.As), d.service(), s); err != nil {
		t.Fatalf("%s: step %s as %s: %v", d.name(), s.Call, s.As, err)
	}
}

func run(t *testing.T, d driver, steps []step, fixtures map[string]string) []outcome {
	t.Helper()

	out := make([]outcome, len(steps))

	// jobs are the identifiers the results of this driver have named so far, in
	// order: a later step reads them as "$job:0", "$job:1" and so on.
	// bundles are the paths of the bundles the exports wrote, read back as "$bundle:0"; imported are the
	// ids the server gave to imported projects, read back as "$project:0" and masked in the results,
	// because the server chooses them.
	var jobs, bundles, imported, timelines, items []string

	// templateByName maps the name of each template a result named to its id; a name two templates share maps
	// to "", so that a step that picks it fails instead of taking one of them at random.
	templateByName := map[string]string{}

	for i, s := range steps {
		s = withFixtures(t, d, s, fixtures)

		for n, id := range jobs {
			s.Args = json.RawMessage(strings.ReplaceAll(string(s.Args), `"$job:`+strconv.Itoa(n)+`"`, `"`+id+`"`))
		}

		for n, id := range timelines {
			s.Args = json.RawMessage(strings.ReplaceAll(string(s.Args), `"$timeline:`+strconv.Itoa(n)+`"`, `"`+id+`"`))
		}

		args, err := resolveTemplateNames(string(s.Args), templateByName)
		if err != nil {
			t.Fatalf("%s step %d (%s): %v", d.name(), i, s.Call, err)
		}

		s.Args = json.RawMessage(args)

		for n, id := range items {
			s.Args = json.RawMessage(strings.ReplaceAll(string(s.Args), `"$item:`+strconv.Itoa(n)+`"`, `"`+id+`"`))
		}

		for n, p := range bundles {
			key := `"$bundle:` + strconv.Itoa(n) + `"`
			s.Args = json.RawMessage(strings.ReplaceAll(string(s.Args), key, mustJSON(t, p)))
		}

		for n, id := range imported {
			s.Args = json.RawMessage(strings.ReplaceAll(string(s.Args), `"$project:`+strconv.Itoa(n)+`"`, `"`+id+`"`))
		}

		if s.Call == "SeedRecording" {
			seedRecording(t, d, s)

			continue
		}

		if s.As != "" {
			runAs(t, d, s)

			continue
		}

		raw, text, fail := d.do(t, s)

		switch {
		case s.ExpectError != nil && fail == nil:
			t.Fatalf("%s step %d (%s): expected %s, got success", d.name(), i, s.Call, s.ExpectError.Code)
		case s.ExpectError != nil && fail.Code != s.ExpectError.Code:
			t.Fatalf("%s step %d (%s): code %s, want %s", d.name(), i, s.Call, fail.Code, s.ExpectError.Code)
		case s.ExpectError == nil && fail != nil:
			t.Fatalf("%s step %d (%s): %s", d.name(), i, s.Call, errorLine(fail))
		}

		bundles, imported = learnBundleResults(t, d, s, raw, bundles, imported)

		o := outcome{text: normalizeText(d, text), fail: errorLine(fail)}
		if raw != nil {
			o.result = normalize(t, d, raw)

			for _, id := range jobID.FindAllString(string(raw), -1) {
				if !slices.Contains(jobs, id) {
					jobs = append(jobs, id)
				}
			}

			for _, m := range timelineMember.FindAllStringSubmatch(string(raw), -1) {
				if !slices.Contains(timelines, m[1]) {
					timelines = append(timelines, m[1])
				}
			}

			learnTemplateNames(raw, templateByName)

			// The text items a result named, in order: a scenario of the writing domain reads the first as "$item:0".
			for _, id := range itemID.FindAllString(string(raw), -1) {
				if !slices.Contains(items, id) {
					items = append(items, id)
				}
			}
		}

		// An import answers when its jobs end or when its wait_ms ends, whichever comes first, and on a
		// loaded machine the wait may end first: the next step would then read a project that has not
		// received the assets yet (VV-277). The step waits for the event of each job instead of a deadline,
		// and when it had to, what it returned says how far the work was, not what the surface does, so it
		// is compared with no other run (settled), while every later step and the final document still are.
		if s.Call == "MediaImport" && waitForImportJobs(t, d, raw) {
			o.result, o.text, o.unsettled = "", "", true
		}

		if s.Settles {
			o.result, o.text = "", ""
		}

		for _, id := range imported {
			o.result = strings.ReplaceAll(o.result, id, "prj_I")
			o.text = strings.ReplaceAll(o.text, id, "prj_I")
			o.fail = strings.ReplaceAll(o.fail, id, "prj_I")
		}

		out[i] = o
	}

	return out
}

// templatePlaceholder is a "$template:..." a step still holds once the names it can resolve are replaced.
var templatePlaceholder = regexp.MustCompile(`"\$template:(?:name=)?([^"]*)"`)

// resolveTemplateNames replaces each "$template:name=<name>" of the arguments of a step by the id of the template
// of that name, and fails when one is left: a name no earlier result listed, or one two templates share.
func resolveTemplateNames(args string, byName map[string]string) (string, error) {
	for name, id := range byName {
		if id != "" {
			args = strings.ReplaceAll(args, `"$template:name=`+name+`"`, `"`+id+`"`)
		}
	}

	m := templatePlaceholder.FindStringSubmatch(args)
	if m == nil {
		return args, nil
	}

	why := "no earlier result listed a template of that name"
	if id, seen := byName[m[1]]; seen && id == "" {
		why = "two templates have that name"
	}

	return "", fmt.Errorf(`%s does not resolve: %s (a step names a template as "$template:name=<name>"; known: %q)`,
		m[0], why, slices.Sorted(maps.Keys(byName)))
}

// learnTemplateNames records, for every object of a result that has a "template_id" and a name, the
// id under the name, so a scenario can pick a template by name instead of by position.
func learnTemplateNames(raw json.RawMessage, into map[string]string) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return
	}

	var walk func(any)

	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			id, _ := x["template_id"].(string)
			name, _ := x["name"].(string)

			if templateID.MatchString(id) && name != "" {
				if known, seen := into[name]; seen && known != id {
					id = "" // two templates share the name: a step that picks it fails
				}

				into[name] = id
			}

			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}

	walk(v)
}

// finalDocument is the canonical bytes of the document of the project, read
// from the Service of the workspace the driver wrote.
func finalDocument(t *testing.T, d driver, project string) []byte {
	t.Helper()

	res, err := d.service().ProjectGet(callerCtx(), service.ProjectGetRequest{ProjectID: project, Detail: "document"})
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(res.Document)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

var renderedByAdapter = map[string]bool{
	"Edit": true, "Undo": true, "Redo": true, "ImageEdit": true, "ImageUndo": true, "ImageRedo": true,
	"ImageExport": true, "BriefGet": true, "BriefSet": true, "BriefingAnswer": true,
	// the CLI and the MCP tool write the count and one line for each recording; the Service has no text
	"RecordingList": true,
}

func TestScenarioIsTheSameThroughEverySurface(t *testing.T) {
	docs := sameThroughEverySurface(t, "prototype", "prj_7k2m9x4q1b")

	checkRecordedHash(t, "prototype", docs["prj_7k2m9x4q1b"])
}

// TestTemplateScenarioIsTheSameThroughEverySurface (P2-AGT-006): a template is
// saved from a project, instantiated with a slot left unfilled, refused by the
// export gate until the slot is filled, then exported.
func TestTemplateScenarioIsTheSameThroughEverySurface(t *testing.T) {
	docs := sameThroughEverySurface(t, "template", "prj_7k2m9x4q1b", "prj_6t4y2w8j1m")

	sum := sha256.Sum256(append(append([]byte{}, docs["prj_7k2m9x4q1b"]...), docs["prj_6t4y2w8j1m"]...))
	checkRecordedSum(t, "template", hex.EncodeToString(sum[:]))
}

// TestCaptionsScenarioIsTheSameThroughEverySurface (P2-AGT-006): a clip is
// transcribed with the stub provider, captions are made from the transcript and
// the silences of the clip are removed, with the ids supplied by the scenario.
// TestCaptionsScenarioOnSixRuns runs it through the real binary too.
func TestCaptionsScenarioIsTheSameThroughEverySurface(t *testing.T) {
	docs := sameThroughEverySurfaceWith(t, "captions", captionsOptions(), "prj_7k2m9x4q1b")

	checkRecordedHash(t, "captions", docs["prj_7k2m9x4q1b"])
}

// sameThroughEverySurface runs the scenario through Direct, HTTP, CLI and MCP
// and fails when a result, an error, a text or a final document of the projects
// differs from the Direct one. It returns the documents Direct ended with.
func sameThroughEverySurface(t *testing.T, scenario string, projects ...string) map[string][]byte {
	t.Helper()

	return sameThroughEverySurfaceWith(t, scenario, testenv.Options{}, projects...)
}

// sameThroughEverySurfaceWith is sameThroughEverySurface over environments made
// with the options.
func sameThroughEverySurfaceWith(
	t *testing.T, scenario string, o testenv.Options, projects ...string,
) map[string][]byte {
	t.Helper()

	steps, fixtures := loadScenario(t, scenario)

	oracle := newDirectWith(t, o)
	want := run(t, oracle, steps, fixtures)
	wantDocs := map[string][]byte{}

	for _, p := range projects {
		wantDocs[p] = finalDocument(t, oracle, p)
	}

	for _, mk := range []func(*testing.T, testenv.Options) driver{newHTTPWith, newCLIWith, newMCPWith} {
		d := mk(t, o)
		got := run(t, d, steps, fixtures)

		for i := range steps {
			if settled(got[i], want[i]) && got[i].result != want[i].result {
				t.Errorf("%s step %d (%s): result differs\n got: %s\nwant: %s",
					d.name(), i, steps[i].Call, got[i].result, want[i].result)
			}

			if got[i].fail != want[i].fail {
				t.Errorf("%s step %d (%s): error differs\n got: %s\nwant: %s",
					d.name(), i, steps[i].Call, got[i].fail, want[i].fail)
			}

			// The text of an edit, an undo and a redo is rendered by the adapter from
			// the result; every other text is the one of the Service.
			if !renderedByAdapter[steps[i].Call] && settled(got[i], want[i]) && got[i].text != want[i].text {
				t.Errorf("%s step %d (%s): text differs\n got: %q\nwant: %q",
					d.name(), i, steps[i].Call, got[i].text, want[i].text)
			}
		}

		for _, p := range projects {
			if doc := finalDocument(t, d, p); !bytes.Equal(doc, wantDocs[p]) {
				t.Errorf("%s: the final document of %s differs\n got: %s\nwant: %s", d.name(), p, doc, wantDocs[p])
			}
		}
	}

	return wantDocs
}

// checkRecordedHash compares the document with the SHA-256 recorded next to the
// scenario; UPDATE_CONTRACT=1 rewrites it after a deliberate change.
func checkRecordedHash(t *testing.T, scenario string, doc []byte) {
	t.Helper()

	sum := sha256.Sum256(doc)
	checkRecordedSum(t, scenario, hex.EncodeToString(sum[:]))
}

func checkRecordedSum(t *testing.T, scenario, got string) {
	t.Helper()

	path := filepath.Join("scenarios", scenario+".sha256")

	if os.Getenv("UPDATE_CONTRACT") == "1" {
		if err := os.WriteFile(path, []byte(got+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		return
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (UPDATE_CONTRACT=1 go test ./web/contract/ records it)", err)
	}

	if want := strings.TrimSpace(string(raw)); want != got {
		t.Errorf("the final document hashes to %s, the recorded hash is %s", got, want)
	}
}

func TestErrorScenarioCarriesTheSameCodeEverywhere(t *testing.T) {
	steps := []step{
		{Call: "ProjectCreate", Args: json.RawMessage(projectCreateJSON("prj_7k2m9x4q1b", "Alpha"))},
		{
			Call: "ProjectItemAdd",
			Args: json.RawMessage(`{"project_id":"prj_7k2m9x4q1b","kind":"timeline","title":"A"}`),
		},
		{
			Call: "Edit", ExpectError: &struct {
				Code string `json:"code"`
			}{Code: "E_VALIDATION"},
			Args: json.RawMessage(`{"project_id":"prj_7k2m9x4q1b","base_revision":7,"operations":[` +
				`{"op":"track.add","args":{"kind":"visual"}}]}`),
		},
		{
			Call: "ProjectGet", ExpectError: &struct {
				Code string `json:"code"`
			}{Code: "E_NOT_FOUND"},
			Args: json.RawMessage(`{"project_id":"prj_0000000000"}`),
		},
	}

	var first []outcome

	for _, mk := range []func(*testing.T) driver{newDirect, newHTTP, newCLI, newMCP} {
		d := mk(t)
		got := run(t, d, steps, nil)

		if first == nil {
			first = got

			continue
		}

		for i := range steps {
			if got[i].fail != first[i].fail {
				t.Errorf("%s step %d: error differs\n got: %s\nwant: %s", d.name(), i, got[i].fail, first[i].fail)
			}
		}
	}

	if !slices.ContainsFunc(first, func(o outcome) bool { return strings.Contains(o.fail, "E_VALIDATION") }) {
		t.Errorf("the conflict scenario produced no E_VALIDATION: %v", first)
	}
}

// failureDrivers are the four ways of reaching a Service in one process; the
// subprocess drivers have their own tests.
var failureDrivers = []func(*testing.T, testenv.Options) driver{newDirectWith, newHTTPWith, newCLIWith, newMCPWith}

// runEverywhere drives the steps through the four drivers, each over its own
// workspace made with the options, and fails when the outcome of any step, error
// documents included, differs from the Direct one. It returns the drivers, so a
// test can read what the workspaces ended up as.
func runEverywhere(
	t *testing.T, steps []step, fixtures map[string]string, o testenv.Options,
) (drivers []driver, outcomes []outcome) {
	t.Helper()

	for _, mk := range failureDrivers {
		d := mk(t, o)
		got := run(t, d, steps, fixtures)

		drivers = append(drivers, d)

		if outcomes == nil {
			outcomes = got

			continue
		}

		for i := range steps {
			if got[i].fail != outcomes[i].fail {
				t.Errorf("%s step %d (%s): error differs\n got: %s\nwant: %s",
					d.name(), i, steps[i].Call, got[i].fail, outcomes[i].fail)
			}

			if settled(got[i], outcomes[i]) && got[i].result != outcomes[i].result {
				t.Errorf("%s step %d (%s): result differs\n got: %s\nwant: %s",
					d.name(), i, steps[i].Call, got[i].result, outcomes[i].result)
			}
		}
	}

	return drivers, outcomes
}

// TestConflictScenario: two actors change the same track from the same revision;
// the second gets E_REVISION_CONFLICT (409, retryable, exit 2) with the diff and a
// hint to re-plan, and the document stays the first actor's, on every surface.
func TestConflictScenario(t *testing.T) {
	steps, fixtures := loadScenario(t, "conflict")
	drivers, outcomes := runEverywhere(t, steps, fixtures, testenv.Options{})

	var doc service.ErrorDocument
	if err := json.Unmarshal([]byte(outcomes[4].fail), &doc); err != nil {
		t.Fatal(err)
	}

	if doc.Code != "E_REVISION_CONFLICT" || doc.Status != 409 || !doc.Retryable {
		t.Errorf("the conflict is %+v", doc)
	}

	if _, ok := doc.Details["diff"]; !ok {
		t.Errorf("the conflict carries no details.diff: %+v", doc)
	}

	// The hint is the same on every surface: read details.diff, re-plan, resend.
	for _, want := range []string{"details.diff", "re-plan", "send it again"} {
		if !strings.Contains(doc.Hint, want) {
			t.Errorf("the conflict hint does not contain %q: %q", want, doc.Hint)
		}
	}

	for _, d := range drivers {
		final := string(finalDocument(t, d, "prj_7k2m9x4q1b"))
		if !strings.Contains(final, "Theirs") || strings.Contains(final, "Mine") {
			t.Errorf("%s: the document is not the first actor's: %s", d.name(), final)
		}
	}
}

// TestErrorsScenario: one call for each error the public surface can provoke,
// with the HTTP status of SDD-000 section 8 and retryable as it says, equal
// through every surface.
func TestErrorsScenario(t *testing.T) {
	steps, fixtures := loadScenario(t, "errors")

	hold := func(ctx context.Context, _ service.ExportInput) (*service.ExportOutput, error) {
		<-ctx.Done()

		return nil, ctx.Err()
	}

	_, outcomes := runEverywhere(t, steps, fixtures, testenv.Options{
		Export: hold,
		Limits: service.Limits{
			MaxImportBytes: 100, MaxExports: 1, Ceilings: ffmpeg.Ceilings{MaxSeconds: 3, MaxPixels: 100_000},
		},
	})

	// The duration and the resolution ceilings fire in the ingest job, not at the
	// call: the import is accepted, and the failed job carries the error, read
	// through the import result and through the job list of every surface.
	checkIngestLimits(t, steps, outcomes)

	retryable := map[string]bool{"E_REVISION_CONFLICT": true, "E_QUEUE_FULL": true, "E_WORKSPACE_LOCKED": true}

	for i, s := range steps {
		if s.ExpectError == nil {
			continue
		}

		var doc service.ErrorDocument
		if err := json.Unmarshal([]byte(outcomes[i].fail), &doc); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}

		if want := (&service.Error{Code: doc.Code}).HTTPStatus(); doc.Status != want || doc.Status == 500 {
			t.Errorf("step %d: %s has status %d, SDD-000 section 8 says %d", i, doc.Code, doc.Status, want)
		}

		if doc.Retryable != retryable[doc.Code] {
			t.Errorf("step %d: %s has retryable %v", i, doc.Code, doc.Retryable)
		}

		if doc.Message == "" {
			t.Errorf("step %d: %s has no message", i, doc.Code)
		}

		// A limit says which ceiling it hit and the value it has (RF-132).
		if limit := doc.Code == "E_LIMIT_EXCEEDED" || doc.Code == "E_QUEUE_FULL"; limit &&
			(doc.Details["ceiling"] == nil || doc.Details["variable"] == nil) {
			t.Errorf("step %d: %s does not name its ceiling and variable: %+v", i, doc.Code, doc.Details)
		}

		// ...and tells the actor what would be accepted (RF-112).
		if limit := doc.Code == "E_LIMIT_EXCEEDED" || doc.Code == "E_QUEUE_FULL"; limit && doc.Hint == "" {
			t.Errorf("step %d: %s has no hint", i, doc.Code)
		}
	}
}

// limitError is the error member of a failed asset or job.
type limitError struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Hint      string         `json:"hint"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details"`
}

// checkIngestLimits reads the failed ingest jobs of the errors scenario: one for
// the duration ceiling and one for the resolution ceiling, each stating the
// limit, the value seen, the ceiling, the variable that raises it and what to
// do, and not retryable (RF-132, RF-112, SDD-000 section 8).
func checkIngestLimits(t *testing.T, steps []step, outcomes []outcome) {
	t.Helper()

	type expected struct {
		value, ceiling float64
		variable       string
	}

	want := map[string]expected{
		"import_seconds": {6, 3, "STUARTY_MAX_IMPORT_SECONDS"},
		"import_pixels":  {230_400, 100_000, "STUARTY_MAX_IMPORT_PIXELS"},
	}

	check := func(where string, e limitError, variable bool) {
		t.Helper()

		name, _ := e.Details["limit"].(string)

		w, known := want[name]
		if !known || e.Code != "E_LIMIT_EXCEEDED" || e.Retryable || e.Message == "" || e.Hint == "" {
			t.Errorf("%s: the ingest limit error is %+v", where, e)

			return
		}

		if e.Details["value"] != w.value || e.Details["ceiling"] != w.ceiling ||
			(variable && e.Details["variable"] != w.variable) {
			t.Errorf("%s: %s has details %+v, want value %v, ceiling %v, variable %s",
				where, name, e.Details, w.value, w.ceiling, w.variable)
		}
	}

	seen := 0

	for i, s := range steps {
		where := fmt.Sprintf("step %d (%s)", i, s.Call)

		switch s.Call {
		case "MediaImport":
			var res struct {
				Assets []struct {
					State string      `json:"state"`
					Error *limitError `json:"error"`
				} `json:"assets"`
			}

			if json.Unmarshal([]byte(outcomes[i].result), &res) != nil || len(res.Assets) != 2 {
				continue
			}

			for _, a := range res.Assets {
				if a.State != "failed" || a.Error == nil {
					t.Errorf("%s: an oversized import is %+v, want a failed asset with its error", where, a)

					continue
				}

				check(where, *a.Error, true)

				seen++
			}
		case "MediaList":
			var res struct {
				Assets []struct {
					State string      `json:"state"`
					Error *limitError `json:"error"`
				} `json:"assets"`
			}

			if json.Unmarshal([]byte(outcomes[i].result), &res) != nil {
				continue
			}

			for _, a := range res.Assets {
				if a.State != "failed" || a.Error == nil {
					t.Errorf("%s: an asset of the list is %+v", where, a)

					continue
				}

				// The stored error of an asset keeps the limit, the value and the
				// ceiling but not the variable that raises it (reported to the
				// service owner).
				check(where, *a.Error, false)

				seen++
			}
		case "JobGet":
			var res struct {
				State string      `json:"state"`
				Error *limitError `json:"error"`
			}

			if json.Unmarshal([]byte(outcomes[i].result), &res) != nil || res.State != "failed" || res.Error == nil {
				t.Errorf("%s: the job is %s, want a failed job with its error", where, outcomes[i].result)

				continue
			}

			check(where, *res.Error, true)

			seen++
		}
	}

	if seen != 6 {
		t.Errorf(
			"read %d ingest limit errors, want 2 each from the import result, the asset list and the failed jobs",
			seen,
		)
	}
}

// learnBundleResults notes what a bundle step answered that a later step reads back: the file of an
// export and the id of an imported project.
func learnBundleResults(
	t *testing.T, d driver, s step, raw json.RawMessage, bundles, imported []string,
) (newBundles, newImported []string) {
	t.Helper()

	var res struct {
		ProjectID string `json:"project_id"`
		Result    struct {
			Export struct {
				Path string `json:"path"`
			} `json:"export"`
		} `json:"result"`
	}

	if raw == nil || json.Unmarshal(raw, &res) != nil {
		return bundles, imported
	}

	switch {
	case s.Call == "ProjectBundleExport" && res.Result.Export.Path != "":
		// The import reads from the folders the workspace allows, not from where the export wrote.
		data, err := os.ReadFile(res.Result.Export.Path)
		if err != nil {
			t.Fatal(err)
		}

		copyPath := filepath.Join(d.env().Files, "export.vvbundle")
		if err := os.WriteFile(copyPath, data, 0o600); err != nil {
			t.Fatal(err)
		}

		bundles = append(bundles, copyPath)
	case s.Call == "ProjectBundleImport" && res.ProjectID != "" && !slices.Contains(imported, res.ProjectID):
		imported = append(imported, res.ProjectID)
	}

	return bundles, imported
}

// TestBundleScenarioIsTheSameThroughDirectHTTPAndCLI (P3-AGT-002): a project is exported to a bundle
// and imported as a new project. The bundle commands have no MCP tool (SDD-003 section 7.1, exception
// E-3), so the scenario runs through the other three surfaces. The imported document is the exported
// one with the id the server chose, byte for byte, and its canonical hash is recorded.
func TestBundleScenarioIsTheSameThroughDirectHTTPAndCLI(t *testing.T) {
	const original = "prj_7k2m9x4q1b"

	steps, fixtures := loadScenario(t, "bundle")

	oracle := newDirect(t)
	want := run(t, oracle, steps, fixtures)

	var wantDoc []byte

	for _, mk := range []func(*testing.T) driver{newDirect, newHTTP, newCLI} {
		d := mk(t)
		if d.name() == oracle.name() {
			d = oracle
		}

		got := want
		if d != oracle {
			got = run(t, d, steps, fixtures)
		}

		for i := range steps {
			if got[i] != want[i] {
				t.Errorf("%s step %d (%s): differs\n got: %+v\nwant: %+v", d.name(), i, steps[i].Call, got[i], want[i])
			}
		}

		doc := importedDocument(t, d, original)
		if wantDoc == nil {
			wantDoc = doc
		} else if !bytes.Equal(doc, wantDoc) {
			t.Errorf("%s: the imported document differs from the Direct one", d.name())
		}

		if !bytes.Equal(doc, finalDocument(t, d, original)) {
			t.Errorf("%s: the imported document is not the exported one\n got: %s\nwant: %s",
				d.name(), doc, finalDocument(t, d, original))
		}
	}

	checkRecordedHash(t, "bundle", wantDoc)
}

// importedDocument is the canonical document of the one project the workspace holds besides the
// original, with the original id put back, so that it is comparable with the exported one.
func importedDocument(t *testing.T, d driver, original string) []byte {
	t.Helper()

	list, err := d.service().ProjectList(callerCtx(), service.ProjectListRequest{})
	if err != nil {
		t.Fatal(err)
	}

	var ids []string

	for i := range list.Projects {
		if id := list.Projects[i].ID; id != original {
			ids = append(ids, id)
		}
	}

	if len(ids) != 1 {
		t.Fatalf("%s: %d imported projects, want 1", d.name(), len(ids))
	}

	return bytes.ReplaceAll(finalDocument(t, d, ids[0]), []byte(ids[0]), []byte(original))
}

// TestProductionScenarioIsTheSameThroughEverySurface (epic 06): a project gets a brief, a text and a second
// timeline; a command without timeline_id is refused with the choices; each timeline is edited by its id; the
// project is described, reordered and copied. The results are the same on the four surfaces.
func TestProductionScenarioIsTheSameThroughEverySurface(t *testing.T) {
	sameThroughEverySurface(t, "production")
}

// TestWorkflowScenarioIsTheSameThroughEverySurface (epic 78): a text project and an undecided one are made, read,
// described and listed, an optional step is skipped and restored, a required step and a step of another kind are
// refused, and a text project that gets a timeline gains the video steps. The kind and the workflow are the same
// on the four surfaces.
func TestWorkflowScenarioIsTheSameThroughEverySurface(t *testing.T) {
	sameThroughEverySurface(t, "workflow")
}

// TestCompositionSpeedScenarioIsTheSameThroughEverySurface (epic 53): a composition is placed and takes a
// constant speed through clip.set_speed, and a curve and a reverse on it are refused with E_VALIDATION, the same
// on the four surfaces.
func TestCompositionSpeedScenarioIsTheSameThroughEverySurface(t *testing.T) {
	sameThroughEverySurface(t, "composition-speed")
}

// TestBriefingScenarioIsTheSameThroughEverySurface (epic 16): the questions are asked, the answers become the
// brief, the questions read them back, a bad answer and a brief written by hand are refused the same way, and
// replace overrides. The results are the same on the four surfaces.
func TestBriefingScenarioIsTheSameThroughEverySurface(t *testing.T) {
	sameThroughEverySurface(t, "briefing")
}

// TestMotionHandoffScenarioIsTheSameThroughEverySurface (epic 33): the brief of a whole timeline and of a range,
// with the captions inside it, and the refusals of a bad range and of an unknown project. The results are the
// same on the four surfaces (the environment renders no frame, so the paths of the reference frames, which differ
// by workspace, are not compared).
func TestMotionHandoffScenarioIsTheSameThroughEverySurface(t *testing.T) {
	sameThroughEverySurface(t, "motion-handoff", "prj_7k2m9x4q1b")
}

// waitForImportJobs waits until every job named by the result of MediaImport is final. It says whether
// any of them had not ended when the import returned.
func waitForImportJobs(t *testing.T, d driver, raw json.RawMessage) bool {
	t.Helper()

	var res struct {
		Assets []struct {
			JobID string `json:"job_id"`
			State string `json:"state"`
		} `json:"assets"`
	}

	if err := json.Unmarshal(raw, &res); err != nil {
		return false
	}

	waited := false

	for _, a := range res.Assets {
		if a.JobID == "" {
			continue
		}

		if a.State != string(service.IngestReady) && a.State != string(service.IngestFailed) {
			waited = true
		}

		args := json.RawMessage(`{"job_id":"` + a.JobID + `","wait_ms":25000}`)

		for {
			rawJob, _, fail := d.do(t, step{Call: "JobGet", Args: args})
			if fail != nil {
				t.Fatalf("%s JobGet %s: %s", d.name(), a.JobID, errorLine(fail))
			}

			var job struct {
				State string `json:"state"`
			}

			if err := json.Unmarshal(rawJob, &job); err != nil {
				t.Fatal(err)
			}

			if service.JobFinal(job.State) {
				break
			}
		}
	}

	return waited
}

// An import that one run answered before its jobs ended is compared with no other run, whichever side lagged;
// two settled runs are compared as before (VV-277).
func TestAnUnsettledStepIsComparedWithNoOtherRun(t *testing.T) {
	t.Parallel()

	done := outcome{result: `{"assets":[{"state":"ready"}]}`}
	lagged := outcome{unsettled: true}

	if !settled(done, done) {
		t.Error("two settled runs are not compared")
	}

	if settled(done, lagged) || settled(lagged, done) || settled(lagged, lagged) {
		t.Error("a run that answered before its jobs ended is compared")
	}
}
