// Package replicate is the adapter of Replicate for images and video (SDD-016 section 2.5). A generation is a
// prediction of an official model, created on the path of the model, read by its id until it ends, and answered
// with the address of a file on replicate.delivery. The standard library through the gated client of a
// connection, no vendor SDK.
package replicate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// ID is the provider id and the kind of its connections.
const ID = "replicate"

// DefaultEndpoint is the base URL of the Replicate API.
const DefaultEndpoint = "https://api.replicate.com/v1"

// The two official models whose input and output the schema pages spell out.
const (
	ImageModel = "black-forest-labs/flux-schnell"
	VideoModel = "kwaivgi/kling-v2.5-turbo-pro"
)

// ratios are the aspect ratios of the input aspect_ratio of FLUX schnell.
var imageSizes = []string{"1024x1024", "1280x720", "720x1280", "1536x1024", "1024x1536", "1024x768", "768x1024"}

// Adapter is the Replicate provider.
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

// Descriptor implements providers.Provider. Files are served by replicate.delivery and its subdomains: the
// descriptor lists the apex, and the person lists the subdomain a result names.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "Replicate",
		Capabilities:    []string{provider.CapabilityImage, provider.CapabilityVideo},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://replicate.com/account/api-tokens",
		MediaHosts:      []string{"replicate.delivery"},
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Authorization": "Bearer " + string(c.Secret)}
}

// Models implements providers.Provider: the two documented official models. The shape of the listing of
// GET /models was not confirmed, so none is read, and no request is made.
func (*Adapter) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{
		{ID: ImageModel, Name: "FLUX schnell", Capability: provider.CapabilityImage},
		{ID: VideoModel, Name: "Kling v2.5 Turbo Pro", Capability: provider.CapabilityVideo},
	}, nil
}

// ImageLimits implements providers.ImageGenerator: FLUX schnell takes the aspect ratios of its enumeration; the
// product asks for one image.
func (*Adapter) ImageLimits(model string) provider.ImageLimits {
	if model == ImageModel {
		return provider.ImageLimits{Sizes: imageSizes, MaxCount: 1}
	}

	return provider.ImageLimits{MaxCount: 1}
}

// VideoLimits implements providers.VideoGenerator: Kling v2.5 Turbo Pro makes 5 or 10 seconds in 16:9, 9:16 or 1:1.
// Submit sends only those two lengths, whatever the model. No model takes a first frame.
func (*Adapter) VideoLimits(model string) provider.VideoLimits {
	if model == VideoModel {
		return provider.VideoLimits{
			MinSeconds: 5, MaxSeconds: 10, Lengths: []int{5, 10}, Aspects: []string{"16:9", "9:16", "1:1"},
			NoFirstFrame: true,
		}
	}

	return provider.VideoLimits{Lengths: []int{5, 10}, NoFirstFrame: true}
}

// modelPath is /models/{owner}/{name}/predictions, for a model of exactly two safe segments.
func modelPath(model string) (string, bool) {
	p, ok := wire.ModelPath(model)
	if !ok || strings.Count(model, "/") != 1 {
		return "", false
	}

	return "/models" + p + "/predictions", true
}

type prediction struct {
	ID     string          `json:"id"`
	Status string          `json:"status"`
	Output json.RawMessage `json:"output"`
}

// create is the one call that spends. For an image task it says what a failure may have cost (wire.Submission).
func create(
	ctx context.Context, c connections.Credential, model string, input map[string]any, image bool,
) (string, error) {
	path, ok := modelPath(model)
	if !ok {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	var ans prediction

	call := wire.Call{Method: http.MethodPost, Path: path, Header: headers(c), Body: map[string]any{"input": input}}
	if err := wire.Spender(image)(ctx, c, call, &ans); err != nil {
		return "", err
	}

	if !provider.ValidTaskID(ans.ID) {
		return "", wire.Unusable(image)
	}

	return ans.ID, nil
}

// read reads a prediction; its address is built from the id, and the one the answer names is never used.
func read(ctx context.Context, c connections.Credential, id string) (prediction, error) {
	var ans prediction

	if !provider.ValidTaskID(id) || strings.Contains(id, "/") {
		return ans, &providers.Error{Kind: providers.KindBadRequest}
	}

	call := wire.Call{Method: http.MethodGet, Path: "/predictions/" + url.PathEscape(id), Header: headers(c)}

	err := wire.JSON(ctx, c, call, &ans)

	return ans, err
}

// outputURL is the address of the first file of the output, which is a URI or a list of them.
func outputURL(raw json.RawMessage) string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one
	}

	var many []string
	if json.Unmarshal(raw, &many) == nil && len(many) > 0 {
		return many[0]
	}

	return ""
}

// Submit implements providers.VideoGenerator: POST /models/{owner}/{name}/predictions. The documented schema
// takes prompt, duration (an integer, 5 or 10) and aspect_ratio.
func (*Adapter) Submit(
	ctx context.Context, c connections.Credential, req provider.VideoRequest, _ *providers.VideoFrame,
) (string, error) {
	if req.Seconds != 5 && req.Seconds != 10 {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	return create(ctx, c, req.Model, map[string]any{
		"prompt": req.Prompt, "duration": req.Seconds, "aspect_ratio": req.Aspect,
	}, false)
}

// Poll implements providers.VideoGenerator: starting and processing are pending, succeeded is done. A failed or
// canceled prediction may have run, and the documentation does not say that a failed one is free and says a
// canceled one is billed for the time it ran, so both are charged; aborted ran no time and is not.
func (*Adapter) Poll(ctx context.Context, c connections.Credential, id string) (providers.VideoStatus, error) {
	ans, err := read(ctx, c, id)
	if err != nil {
		return providers.VideoStatus{}, err
	}

	switch ans.Status {
	case "starting", "processing":
		return providers.VideoStatus{State: providers.VideoPending}, nil
	case "succeeded":
		return providers.VideoStatus{State: providers.VideoDone}, nil
	case "failed", "canceled":
		return providers.VideoStatus{
			State: providers.VideoFailed, Charged: true,
			Err: &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK},
		}, nil
	case "aborted":
		return providers.VideoStatus{
			State: providers.VideoFailed, Err: &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK},
		}, nil
	}

	return providers.VideoStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

// Fetch implements providers.VideoGenerator: the prediction is read for the address of the clip, which is
// downloaded from a host the connection lists, with no key.
func (*Adapter) Fetch(
	ctx context.Context, c connections.Credential, id string, maxBytes int64,
) (providers.GeneratedFile, error) {
	ans, err := read(ctx, c, id)
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	u := outputURL(ans.Output)
	if ans.Status != "succeeded" || u == "" {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, u, maxBytes, "video/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// Cancel implements providers.VideoGenerator: POST /predictions/{id}/cancel. The documentation says a canceled
// prediction is billed for the time it ran, so the answer is never a confirmation.
func (*Adapter) Cancel(ctx context.Context, c connections.Credential, id string) (bool, error) {
	if !provider.ValidTaskID(id) || strings.Contains(id, "/") {
		return false, &providers.Error{Kind: providers.KindBadRequest}
	}

	var ans prediction

	call := wire.Call{
		Method: http.MethodPost,
		Path:   "/predictions/" + url.PathEscape(id) + "/cancel",
		Header: headers(c),
	}

	return false, wire.JSON(ctx, c, call, &ans)
}

var _ providers.ImageTaskGenerator = (*Adapter)(nil)

// imageInput is the input of a prediction of an image: the prompt, one output and the ratio of the size.
func imageInput(req provider.ImageRequest) map[string]any {
	input := map[string]any{"prompt": req.Prompt, "num_outputs": 1, "output_format": "png"}

	if r, ok := wire.Ratio(req.Size); ok {
		input["aspect_ratio"] = r
	}

	return input
}

// imageTask checks a task read back from a job: the id of a prediction, and no address, since the address of a
// prediction is built from the id and the one an answer names is never used.
func imageTask(task providers.ImageTask) error {
	if task.Address != "" || !provider.ValidTaskID(task.ID) || strings.Contains(task.ID, "/") {
		return &providers.Error{Kind: providers.KindBadRequest}
	}

	return nil
}

// imageStatus maps a prediction to the state of an image task. Once created, a prediction that ends with no file
// may have been charged; only an aborted one never ran.
func (a *Adapter) imageStatus(ans *prediction) (providers.ImageStatus, error) {
	failed := &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK}

	switch ans.Status {
	case "starting", "processing":
		return providers.ImageStatus{State: providers.ImagePending, PollAfter: a.interval()}, nil
	case "succeeded":
		return providers.ImageStatus{State: providers.ImageDone}, nil
	case "failed", "canceled":
		return providers.ImageStatus{State: providers.ImageFailed, Charged: true, Err: failed}, nil
	case "aborted":
		return providers.ImageStatus{State: providers.ImageFailed, Err: failed}, nil
	}

	return providers.ImageStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

// CheckImageTask implements providers.ImageTaskGenerator.
func (*Adapter) CheckImageTask(_ connections.Credential, task providers.ImageTask) error {
	return imageTask(task)
}

// SubmitImage implements providers.ImageTaskGenerator: POST /models/{owner}/{name}/predictions.
func (*Adapter) SubmitImage(
	ctx context.Context, c connections.Credential, req provider.ImageRequest,
) (providers.ImageTask, error) {
	id, err := create(ctx, c, req.Model, imageInput(req), true)
	if err != nil {
		return providers.ImageTask{}, err
	}

	// A task that could not be read again is no task: it may have been charged and is lost.
	if task := (providers.ImageTask{ID: id}); imageTask(task) == nil {
		return task, nil
	}

	return providers.ImageTask{}, wire.Unusable(true)
}

// PollImage implements providers.ImageTaskGenerator: GET /predictions/{id}.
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

// FetchImage implements providers.ImageTaskGenerator: the prediction is read for the address of the file, which is
// downloaded from a host the connection lists, with no key.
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

	u := outputURL(ans.Output)
	if ans.Status != "succeeded" || u == "" {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, u, maxBytes, "image/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// CancelImage implements providers.ImageTaskGenerator: as Cancel, which never confirms.
func (a *Adapter) CancelImage(ctx context.Context, c connections.Credential, task providers.ImageTask) (bool, error) {
	if err := imageTask(task); err != nil {
		return false, err
	}

	return a.Cancel(ctx, c, task.ID)
}

// GenerateImages implements providers.ImageGenerator: it creates a prediction, polls it until it ends and
// downloads the first file, in one call. It is the one-call form of the four members above: a job that has to
// survive a restart uses those (SDD-016 section 6.7), since a restart in here would submit again.
func (a *Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	task, err := a.SubmitImage(ctx, c, req)
	if err != nil {
		return providers.FailedSubmission(err), err
	}

	id := task.ID

	var ans prediction

	// Once created, a prediction that ends with no file may have been charged; only an aborted one never ran.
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

	u := outputURL(ans.Output)
	if u == "" {
		return owed, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, u, maxBytes, "image/")
	if err != nil {
		return owed, err
	}

	return providers.ImageResult{Files: []providers.GeneratedFile{{Data: data}}}, nil
}
