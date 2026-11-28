package servicetest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	coreimage "github.com/AlexGalhardo/stuarty/core/image"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service"
)

// Epic 114 (SDD-016 sections 2.4 and 6.5): inpaint, erase, outpaint and upscale are jobs of image.edit, behind the
// same approval, ceilings and ledger as the removal of a background. The provider is the fake server of
// generate_test.go.

func (e *editEnv) retouch(op string, mutate func(a *service.ImageModelArgs)) (*service.Job, error) {
	a := service.ImageModelArgs{
		ConnectionID: e.imageConn, ImageID: e.image, Operation: op, Model: imageModel, LayerID: e.layer,
	}

	switch op {
	case provider.OperationInpaintFill, provider.OperationMagicEraser:
		a.Strokes = []coreimage.Stroke{{
			Points: []coreimage.BrushPoint{{X: 100, Y: 500}, {X: 400, Y: 500}}, Radius: 150,
		}}

		if op == provider.OperationInpaintFill {
			a.Prompt = "a red sofa"
		}
	case provider.OperationOutpaintExpand:
		a.Expand = &service.ImageExpand{Left: 16, Right: 16, Top: 0, Bottom: 12}
	}

	if mutate != nil {
		mutate(&a)
	}

	return e.svc.ImageModelEdit(e.as(token), service.ImageModelEditRequest{ProjectID: e.prj, ImageModelArgs: a})
}

// sentRequest is the last request the fake provider got, decoded.
type sentRequest struct {
	Prompt string `json:"prompt"`
	Size   string `json:"size"`
	Images []struct {
		URL string `json:"image_url"`
	} `json:"images"`
	Mask *struct {
		URL string `json:"image_url"`
	} `json:"mask"`
}

func (e *editEnv) lastRequest() sentRequest {
	e.t.Helper()

	e.api.mu.Lock()
	raw := e.api.bodies[len(e.api.bodies)-1]
	e.api.mu.Unlock()

	var r sentRequest
	if err := json.Unmarshal(raw, &r); err != nil {
		e.t.Fatalf("the provider got %.200s: %v", raw, err)
	}

	return r
}

func decodeDataURL(t *testing.T, url string) *image.NRGBA {
	t.Helper()

	_, b64, ok := strings.Cut(url, "base64,")
	if !ok {
		t.Fatalf("not a data URL: %.60s", url)
	}

	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}

	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}

	out := image.NewNRGBA(img.Bounds())
	for y := range out.Bounds().Dy() {
		for x := range out.Bounds().Dx() {
			out.Set(x, y, img.At(x, y))
		}
	}

	return out
}

func (e *editEnv) approveAndFinish(job *service.Job) *service.GeneratedResult {
	e.t.Helper()

	if aerr := e.approve(job.ApprovalID); aerr != nil {
		e.t.Fatal(aerr)
	}

	done := e.jobOf(job.JobID)
	if done.State != service.JobSucceeded || done.Result == nil || done.Result.Generated == nil {
		e.t.Fatalf("job after approval = %+v", done)
	}

	return done.Result.Generated
}

func TestImageRetouch_InpaintSendsTheMaskOfTheStrokesAfterApproval(t *testing.T) {
	t.Parallel()

	e := newEditEnv(t)
	before := e.layerOf(e.layer)

	job, err := e.retouch(provider.OperationInpaintFill, nil)
	if err != nil {
		t.Fatal(err)
	}

	if job.State != service.JobWaitingApproval || job.Estimate == nil ||
		*job.Estimate != (core.Money{Micros: 40_000, Currency: "USD"}) || e.api.edits.Load() != 0 {
		t.Fatalf("job = %+v, %d requests before the approval", job, e.api.edits.Load())
	}

	req, err := e.svc.ApprovalGet(e.as(token), service.ApprovalRef{ID: job.ApprovalID})
	if err != nil || !strings.Contains(req.Summary, "and a mask will be sent to OpenAI") ||
		!strings.Contains(req.Summary, "inpaint_fill") || !strings.Contains(req.Summary, "a red sofa") {
		t.Fatalf("the person is told what leaves: %+v, %v", req, err)
	}

	res := e.approveAndFinish(job)
	if res.Image == nil || !res.Image.Applied || len(res.Notes) != 0 ||
		res.Cost != (core.Money{Micros: 40_000, Currency: "USD"}) {
		t.Fatalf("result = %+v (image %+v)", res, res.Image)
	}

	sent := e.lastRequest()
	if sent.Prompt != "a red sofa" || sent.Mask == nil || len(sent.Images) != 1 {
		t.Fatalf("the provider received %+v", sent)
	}

	// the mask is the size of the picture: transparent along the stroke, opaque elsewhere
	mask := decodeDataURL(t, sent.Mask.URL)
	if b := mask.Bounds(); b.Dx() != 64 || b.Dy() != 48 {
		t.Fatalf("the mask is %v, the picture is 64 by 48", b)
	}

	if a := mask.NRGBAAt(16, 24).A; a != 0 {
		t.Errorf("the painted region is not transparent: alpha %d", a)
	}

	if a := mask.NRGBAAt(60, 5).A; a != 255 {
		t.Errorf("the rest is not opaque: alpha %d", a)
	}

	after := e.layerOf(e.layer)
	if after.Asset == before.Asset || after.Asset != res.Items[0].Hash {
		t.Fatalf("the layer was %+v and is %+v", before, after)
	}

	o := e.asset(res.Items[0].Hash).Origin
	if o.Kind != "generated" || o.Prompt != "a red sofa" || o.Source != "job "+job.JobID+" of "+e.photo {
		t.Fatalf("origin = %+v", o)
	}

	if _, err := e.svc.ImageUndo(e.as(token), service.ImageStepRequest{ImageID: e.image}); err != nil ||
		e.layerOf(e.layer).Asset != e.photo {
		t.Fatalf("one undo did not give the picture back: %v", err)
	}
}

func TestImageRetouch_MagicEraserAndUpscaleWriteTheirOwnPrompt(t *testing.T) {
	t.Parallel()

	e := newEditEnv(t)

	job, err := e.retouch(provider.OperationMagicEraser, nil)
	if err != nil {
		t.Fatal(err)
	}

	res := e.approveAndFinish(job)
	if sent := e.lastRequest(); sent.Mask == nil ||
		!strings.Contains(sent.Prompt, "Remove the objects inside the masked area") {
		t.Fatalf("the eraser sent %+v", sent)
	}

	if o := e.asset(res.Items[0].Hash).Origin; o.Prompt != "magic eraser" {
		t.Errorf("origin prompt %q", o.Prompt)
	}

	// the fake answers every edit with the same file, which the library keeps once, with the first origin: the
	// upscale runs on a document of its own
	e = newEditEnv(t)

	job, err = e.retouch(provider.OperationUpscale, nil)
	if err != nil {
		t.Fatal(err)
	}

	req, _ := e.svc.ApprovalGet(e.as(token), service.ApprovalRef{ID: job.ApprovalID})
	if strings.Contains(req.Summary, "mask") {
		t.Errorf("an upscale sends no mask: %s", req.Summary)
	}

	res = e.approveAndFinish(job)

	sent := e.lastRequest()
	if sent.Mask != nil || sent.Size != "1536x1024" || !strings.Contains(sent.Prompt, "higher resolution") {
		t.Fatalf("the upscale sent %+v", sent)
	}

	if o := e.asset(res.Items[0].Hash).Origin; o.Prompt != "upscale" {
		t.Errorf("origin prompt %q", o.Prompt)
	}
}

func boxOfLayer(l coreimage.Layer) [4]int { return [4]int{l.X, l.Y, l.W, l.H} }

func TestImageRetouch_OutpaintExtendsThePictureAndGrowsTheBoxAroundTheOldOne(t *testing.T) {
	t.Parallel()

	e := newEditEnv(t)
	before := e.layerOf(e.layer) // 600 by 450 at 100,50 over a picture of 64 by 48

	job, err := e.retouch(provider.OperationOutpaintExpand, func(a *service.ImageModelArgs) { a.Prompt = "more sky" })
	if err != nil {
		t.Fatal(err)
	}

	res := e.approveAndFinish(job)
	if res.Image == nil || !res.Image.Applied {
		t.Fatalf("result = %+v", res)
	}

	sent := e.lastRequest()
	pic, mask := decodeDataURL(t, sent.Images[0].URL), decodeDataURL(t, sent.Mask.URL)

	// 64 + 16 + 16 by 48 + 0 + 12; the old picture is in the middle and the mask is clear only on the new area
	if b := pic.Bounds(); b.Dx() != 96 || b.Dy() != 60 || mask.Bounds() != pic.Bounds() {
		t.Fatalf("the picture is %v and the mask %v", pic.Bounds(), mask.Bounds())
	}

	if pic.NRGBAAt(20, 5).A == 0 || pic.NRGBAAt(2, 5).A != 0 || pic.NRGBAAt(20, 55).A != 0 {
		t.Error("the old picture is not where it should be in the extended one")
	}

	if mask.NRGBAAt(20, 5).A != 255 || mask.NRGBAAt(2, 5).A != 0 || mask.NRGBAAt(20, 55).A != 0 {
		t.Error("the mask is not clear over the new area only")
	}

	if !strings.Contains(sent.Prompt, "What to add: more sky") {
		t.Errorf("prompt %q", sent.Prompt)
	}

	// the box grows by 16 and 12 pixels of the source, which are 150 and 112.5 pixels of the box: the old picture
	// stays where it was on the canvas
	after := e.layerOf(e.layer)
	if after.X != before.X-150 || after.Y != before.Y || after.W != before.W+300 || after.H != before.H+113 {
		t.Fatalf("the box was %v and is %v", boxOfLayer(before), boxOfLayer(after))
	}
}

func TestImageRetouch_ArgumentsAreChecked(t *testing.T) {
	t.Parallel()

	e := newEditEnv(t)

	stroke := []coreimage.Stroke{{Radius: 5}}

	for name, tc := range map[string]struct {
		op     string
		mutate func(a *service.ImageModelArgs)
		path   string
	}{
		"no strokes":              {provider.OperationMagicEraser, func(a *service.ImageModelArgs) { a.Strokes = nil }, "args.strokes"},
		"a stroke with no points": {provider.OperationMagicEraser, func(a *service.ImageModelArgs) { a.Strokes = stroke }, "args.strokes"},
		"a prompt for the eraser": {provider.OperationMagicEraser, func(a *service.ImageModelArgs) { a.Prompt = "x" }, "args.prompt"},
		"no prompt to inpaint":    {provider.OperationInpaintFill, func(a *service.ImageModelArgs) { a.Prompt = "" }, "args.prompt"},
		"strokes for an upscale":  {provider.OperationUpscale, func(a *service.ImageModelArgs) { a.Strokes = stroke }, "args.strokes"},
		"a size":                  {provider.OperationUpscale, func(a *service.ImageModelArgs) { a.Size = "1024x1024" }, "args.size"},
		"a scale for an eraser":   {provider.OperationMagicEraser, func(a *service.ImageModelArgs) { a.Scale = 2 }, "args.scale"},
		"a scale of three":        {provider.OperationUpscale, func(a *service.ImageModelArgs) { a.Scale = 3 }, "args.scale"},
		"no expand":               {provider.OperationOutpaintExpand, func(a *service.ImageModelArgs) { a.Expand = nil }, "args.expand"},
		"an expand of nothing": {
			provider.OperationOutpaintExpand, func(a *service.ImageModelArgs) { a.Expand = &service.ImageExpand{} }, "args.expand",
		},
		"an expand too far": {
			provider.OperationOutpaintExpand,
			func(a *service.ImageModelArgs) { a.Expand = &service.ImageExpand{Left: 2049} }, "args.expand.left",
		},
		"an expand for an eraser": {
			provider.OperationMagicEraser, func(a *service.ImageModelArgs) { a.Expand = &service.ImageExpand{Left: 1} }, "args.expand",
		},
		"no layer":             {provider.OperationMagicEraser, func(a *service.ImageModelArgs) { a.LayerID = "" }, "args.layer_id"},
		"a connection of text": {provider.OperationMagicEraser, func(a *service.ImageModelArgs) { a.ConnectionID = e.conn }, "args.connection_id"},
	} {
		_, err := e.retouch(tc.op, tc.mutate)

		se, ok := svcErr(err)
		if !ok || se.Path != tc.path {
			t.Errorf("%s: got %v", name, err)
		}
	}

	if e.api.edits.Load() != 0 {
		t.Fatal("a refused request reached the provider")
	}
}

// The raw arguments of job_start, as the MCP server passes them: the retouch members are read, and a member that
// is not one is refused with the list of those that are.
func TestImageRetouch_RawJobArgumentsCarryTheBrushAndNameTheMembers(t *testing.T) {
	t.Parallel()

	e := newEditEnv(t)

	args := `{"connection_id":"` + e.imageConn + `","image_id":"` + e.image + `","operation":"magic_eraser","model":"` +
		imageModel + `","layer_id":"` + e.layer + `","strokes":[{"points":[{"x":100,"y":500}],"radius":150}]}`

	job, err := e.svc.JobStart(e.as(token), service.JobStartRequest{
		ProjectID: e.prj, Kind: "image.edit", Args: json.RawMessage(args),
	})
	if err != nil || job.State != service.JobWaitingApproval {
		t.Fatalf("job_start of a magic eraser: %+v, %v", job, err)
	}

	bad := `{"image_id":"` + e.image + `","operation":"upscale","zoom":2}`

	_, err = e.svc.JobStart(e.as(token), service.JobStartRequest{
		ProjectID: e.prj, Kind: "image.edit", Args: json.RawMessage(bad),
	})

	se, ok := svcErr(err)
	if !ok || se.Path != "args" {
		t.Fatalf("an unknown member: %v", err)
	}

	for _, m := range []string{"strokes", "base", "expand", "scale"} {
		if !strings.Contains(se.Message, m) {
			t.Errorf("the refusal does not name %s: %s", m, se.Message)
		}
	}

	if e.api.edits.Load() != 0 {
		t.Fatal("a job waiting for approval reached the provider")
	}
}

func TestImageRetouch_ACroppedLayerIsRefusedAndTheLimitOfTheCanvasHolds(t *testing.T) {
	t.Parallel()

	e := newEditEnv(t)

	e.edit(e.describe().Revision, op("layer.crop", `{"layer_id":"`+e.layer+`","x":0,"y":0,"w":32,"h":24}`))

	// Every retouch works on the whole source (SDD-016 section 6.5), the upscale too: its crop would be in
	// pixels of a source that is no longer the one shown.
	for _, o := range []string{provider.OperationMagicEraser, provider.OperationUpscale} {
		_, err := e.retouch(o, nil)
		if se, ok := svcErr(err); !ok || se.Code != "E_INVALID_STATE" || se.Path != "args.layer_id" {
			t.Errorf("a cropped layer, %s: %v", o, err)
		}
	}

	e.edit(e.describe().Revision, op("layer.crop", `{"layer_id":"`+e.layer+`","reset":true}`))

	_, err := e.retouch(provider.OperationOutpaintExpand, func(a *service.ImageModelArgs) {
		a.Expand = &service.ImageExpand{Left: 2048, Right: 2048}
	})
	if se, ok := svcErr(err); !ok || se.Code != "E_VALIDATION" || se.Path != "args" {
		t.Errorf("an expand past the largest canvas: %v", err)
	}
}

func TestImageRetouch_DryRunSendsNothing(t *testing.T) {
	t.Parallel()

	e := newEditEnv(t)

	job, err := e.svc.ImageModelEdit(e.as(token), service.ImageModelEditRequest{
		ProjectID: e.prj, DryRun: true,
		ConnectionID: e.imageConn, ImageID: e.image, Operation: provider.OperationUpscale, Model: imageModel,
		LayerID: e.layer,
	})
	if err != nil || job.Estimate == nil || *job.Estimate != (core.Money{Micros: 40_000, Currency: "USD"}) {
		t.Fatalf("dry run: %+v, %v", job, err)
	}

	if e.api.edits.Load() != 0 || e.spentToday() != 0 {
		t.Fatal("a dry run sent a picture or spent money")
	}
}
