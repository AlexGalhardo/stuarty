// Package luma is the adapter of Luma for images and video, through the Luma Agents API, the one its
// documentation points to now (SDD-016 section 2.5): a generation started on POST /v1/generations and read by its
// id until it is completed or failed, whose output is a presigned link. The standard library through the gated
// client of a connection, no vendor SDK.
package luma

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// ID is the provider id and the kind of its connections.
const ID = "luma"

// DefaultEndpoint is the base URL of the Luma Agents API; the paths carry the /v1.
const DefaultEndpoint = "https://agents.lumalabs.ai"

// The models of the documentation.
const (
	VideoModel      = "ray-3.2"
	ImageModel      = "uni-1"
	ImageMaxModel   = "uni-1-max"
	videoResolution = "720p"
)

// imageRatios are the aspect ratios of the documentation that the sizes below make.
var (
	imageRatios = []string{"3:1", "2:1", "16:9", "3:2", "1:1", "2:3", "9:16", "1:2", "1:3"}
	imageSizes  = []string{"1024x1024", "1280x720", "720x1280", "1536x1024", "1024x1536"}
	// refunded are the failure codes the pricing page says are refunded; any other failure may have been charged.
	refunded = []string{"content_moderated", "generation_failed", "output_not_found"}
)

// Adapter is the Luma provider.
type Adapter struct {
	// Interval is the wait between two polls of an image; zero is two seconds.
	Interval time.Duration
}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

func (a *Adapter) interval() time.Duration {
	if a.Interval > 0 {
		return a.Interval
	}

	return 2 * time.Second
}

// Descriptor implements providers.Provider. The output is a presigned storage link whose host the documentation
// does not name, so MediaHosts is empty and the person lists the one a result names.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "Luma",
		Capabilities:    []string{provider.CapabilityImage, provider.CapabilityVideo},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://docs.agents.lumalabs.ai/guides/quickstart/",
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Authorization": "Bearer " + string(c.Secret)}
}

// Models implements providers.Provider: the documented models, with no request.
func (*Adapter) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{
		{ID: VideoModel, Name: "Ray 3.2", Capability: provider.CapabilityVideo},
		{ID: ImageModel, Name: "Uni-1", Capability: provider.CapabilityImage},
		{ID: ImageMaxModel, Name: "Uni-1 Max", Capability: provider.CapabilityImage},
	}, nil
}

// ImageLimits implements providers.ImageGenerator: one image, of a size whose ratio the documentation lists.
func (*Adapter) ImageLimits(string) provider.ImageLimits {
	return provider.ImageLimits{Sizes: imageSizes, MaxCount: 1}
}

// VideoLimits implements providers.VideoGenerator: 5 or 10 seconds (10 takes no first frame), five of the
// aspect ratios. Submit refuses any other length, and a first frame with 10 seconds, before anything is sent.
func (*Adapter) VideoLimits(string) provider.VideoLimits {
	return provider.VideoLimits{
		MinSeconds: 5, MaxSeconds: 10, Lengths: []int{5, 10}, FirstFrameSeconds: 5,
		Aspects: []string{"9:16", "3:4", "1:1", "4:3", "16:9"},
	}
}

type generation struct {
	ID          string `json:"id"`
	State       string `json:"state"`
	FailureCode string `json:"failure_code"`
	Output      []struct {
		URL string `json:"url"`
	} `json:"output"`
}

// create is the one call that spends. For an image task it says what a failure may have cost (wire.Submission), and
// an answer of 5xx counts as possibly charged too: the documentation says that a generation may have started when
// the submission answers 500, and that it must not be sent again.
func create(ctx context.Context, c connections.Credential, body map[string]any, image bool) (string, error) {
	var ans generation

	call := wire.Call{Method: http.MethodPost, Path: "/v1/generations", Header: headers(c), Body: body}
	if err := wire.Spender(image)(ctx, c, call, &ans); err != nil {
		if pe, ok := providers.AsError(err); ok && image && pe.Status >= http.StatusInternalServerError {
			return "", &providers.SubmittedError{Err: err}
		}

		return "", err
	}

	if !provider.ValidTaskID(ans.ID) {
		return "", wire.Unusable(image)
	}

	return ans.ID, nil
}

// read reads a generation; its address is built from the id.
func read(ctx context.Context, c connections.Credential, id string) (generation, error) {
	var ans generation

	if !provider.ValidTaskID(id) {
		return ans, &providers.Error{Kind: providers.KindBadRequest}
	}

	call := wire.Call{Method: http.MethodGet, Path: "/v1/generations/" + url.PathEscape(id), Header: headers(c)}

	err := wire.JSON(ctx, c, call, &ans)

	return ans, err
}

// Submit implements providers.VideoGenerator. A first frame is sent inline as base64 with its media type, and the
// documentation does not take it with a 10 second clip. A 500 is never resubmitted: the documentation says the
// generation may have started.
func (*Adapter) Submit(
	ctx context.Context, c connections.Credential, req provider.VideoRequest, frame *providers.VideoFrame,
) (string, error) {
	if req.Seconds != 5 && req.Seconds != 10 || frame != nil && req.Seconds != 5 {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	video := map[string]any{"resolution": videoResolution, "duration": map[int]string{5: "5s", 10: "10s"}[req.Seconds]}

	if frame != nil {
		video["start_frame"] = map[string]string{
			"data": base64.StdEncoding.EncodeToString(frame.Data), "media_type": "image/" + frame.Format,
		}
	}

	return create(ctx, c, map[string]any{
		"model": req.Model, "type": "video", "prompt": req.Prompt, "aspect_ratio": req.Aspect, "video": video,
	}, false)
}

// Poll implements providers.VideoGenerator: queued and processing are pending, completed is done. A failed one is
// a refusal for content_moderated, and charged unless its code is one the pricing page says is refunded.
func (*Adapter) Poll(ctx context.Context, c connections.Credential, id string) (providers.VideoStatus, error) {
	ans, err := read(ctx, c, id)
	if err != nil {
		return providers.VideoStatus{}, err
	}

	switch ans.State {
	case "queued", "processing":
		return providers.VideoStatus{State: providers.VideoPending}, nil
	case "completed":
		return providers.VideoStatus{State: providers.VideoDone}, nil
	case "failed":
		return providers.VideoStatus{
			State:   providers.VideoFailed,
			Err:     failure(ans.FailureCode),
			Charged: !slices.Contains(refunded, ans.FailureCode),
		}, nil
	}

	return providers.VideoStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

func failure(code string) error {
	if code == "content_moderated" {
		return &providers.Error{Kind: providers.KindRefused, Status: http.StatusOK}
	}

	return &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK}
}

// Fetch implements providers.VideoGenerator: the generation is read again (the presigned link lasts an hour, so a
// fresh one is taken) and downloaded from a host the connection lists, with no key.
func (*Adapter) Fetch(
	ctx context.Context, c connections.Credential, id string, maxBytes int64,
) (providers.GeneratedFile, error) {
	ans, err := read(ctx, c, id)
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	if ans.State != "completed" || len(ans.Output) == 0 || ans.Output[0].URL == "" {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Output[0].URL, maxBytes, "video/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// Cancel implements providers.VideoGenerator. The API has no way to cancel a generation (a delete of one that is
// running is a 409), so no request is made and nothing is confirmed: the cost already incurred stays the estimate.
func (*Adapter) Cancel(context.Context, connections.Credential, string) (bool, error) {
	return false, nil
}

var _ providers.ImageTaskGenerator = (*Adapter)(nil)

// imageBody is the body of a generation of type image.
func imageBody(req provider.ImageRequest) map[string]any {
	body := map[string]any{"model": req.Model, "type": "image", "prompt": req.Prompt, "output_format": "png"}

	if r, ok := wire.Ratio(req.Size); ok && slices.Contains(imageRatios, r) {
		body["aspect_ratio"] = r
	}

	return body
}

// imageTask checks a task read back from a job: the id of a generation, and no address, since the address of a
// generation is built from the id.
func imageTask(task providers.ImageTask) error {
	if task.Address != "" || !provider.ValidTaskID(task.ID) || strings.Contains(task.ID, "/") {
		return &providers.Error{Kind: providers.KindBadRequest}
	}

	return nil
}

// imageStatus maps a generation to the state of an image task. Once started, a generation that ends with no file
// may have been charged, unless its failure is refunded.
func (a *Adapter) imageStatus(ans *generation) (providers.ImageStatus, error) {
	switch ans.State {
	case "queued", "processing":
		return providers.ImageStatus{State: providers.ImagePending, PollAfter: a.interval()}, nil
	case "completed":
		return providers.ImageStatus{State: providers.ImageDone}, nil
	case "failed":
		return providers.ImageStatus{
			State:   providers.ImageFailed,
			Err:     failure(ans.FailureCode),
			Charged: !slices.Contains(refunded, ans.FailureCode),
		}, nil
	}

	return providers.ImageStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

// SubmitImage implements providers.ImageTaskGenerator: POST /v1/generations with type image.
func (*Adapter) SubmitImage(
	ctx context.Context, c connections.Credential, req provider.ImageRequest,
) (providers.ImageTask, error) {
	id, err := create(ctx, c, imageBody(req), true)
	if err != nil {
		return providers.ImageTask{}, err
	}

	// A task that could not be read again is no task: it may have been charged and is lost.
	if task := (providers.ImageTask{ID: id}); imageTask(task) == nil {
		return task, nil
	}

	return providers.ImageTask{}, wire.Unusable(true)
}

// PollImage implements providers.ImageTaskGenerator: GET /v1/generations/{id}.
func (a *Adapter) PollImage(
	ctx context.Context, c connections.Credential, task providers.ImageTask,
) (providers.ImageStatus, error) {
	if err := imageTask(task); err != nil {
		return providers.ImageStatus{}, err
	}

	ans, err := read(ctx, c, task.ID)
	if err != nil {
		return providers.ImageStatus{}, err
	}

	return a.imageStatus(&ans)
}

// FetchImage implements providers.ImageTaskGenerator: the generation is read again (the presigned link lasts an
// hour, so a fresh one is taken) and downloaded from a host the connection lists, with no key.
func (*Adapter) FetchImage(
	ctx context.Context, c connections.Credential, task providers.ImageTask, maxBytes int64,
) (providers.GeneratedFile, error) {
	if err := imageTask(task); err != nil {
		return providers.GeneratedFile{}, err
	}

	ans, err := read(ctx, c, task.ID)
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	if ans.State != "completed" || len(ans.Output) == 0 || ans.Output[0].URL == "" {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Output[0].URL, maxBytes, "image/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// CancelImage implements providers.ImageTaskGenerator: as Cancel, the API cannot cancel a generation, so nothing
// is asked and nothing is confirmed.
func (a *Adapter) CancelImage(ctx context.Context, c connections.Credential, task providers.ImageTask) (bool, error) {
	if err := imageTask(task); err != nil {
		return false, err
	}

	return a.Cancel(ctx, c, task.ID)
}

// GenerateImages implements providers.ImageGenerator: it starts a generation of type image, polls it until it
// ends and downloads the first output, in one call. It is the one-call form of the four members above: a job that
// has to survive a restart uses those (SDD-016 section 6.7), since a restart in here would submit again.
func (a *Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	task, err := a.SubmitImage(ctx, c, req)
	if err != nil {
		return providers.FailedSubmission(err), err
	}

	id := task.ID

	var ans generation

	// Once started, a generation that ends with no file may have been charged, unless its failure is refunded.
	owed := providers.ImageResult{Billed: 1}

	err = wire.Every(ctx, a.interval(), func(ctx context.Context) (rerr error) {
		ans, rerr = read(ctx, c, id)

		return rerr
	}, func() (bool, error) {
		st, serr := a.imageStatus(&ans)
		if serr != nil {
			return false, serr
		}

		return wire.JudgeImage(&st, &owed)
	})
	if err != nil {
		return owed, err
	}

	if len(ans.Output) == 0 || ans.Output[0].URL == "" {
		return owed, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Output[0].URL, maxBytes, "image/")
	if err != nil {
		return owed, err
	}

	return providers.ImageResult{Files: []providers.GeneratedFile{{Data: data}}}, nil
}
