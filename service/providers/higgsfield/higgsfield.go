// Package higgsfield is the adapter of Higgsfield for images and video (SDD-016 section 2.5). Every
// generation is a request on the path of a model, answered with a request id that is polled until it ends;
// the key is a pair, "<key id>:<key secret>", sent as "Authorization: Key ...". The standard library through
// the gated client of a connection, no vendor SDK.
package higgsfield

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
const ID = "higgsfield"

// DefaultEndpoint is the base URL of the Higgsfield API.
const DefaultEndpoint = "https://api.higgsfield.ai"

// The two models whose request the documentation spells out. Any other model path the person names gets the
// prompt, the length and the aspect ratio of a video, or the prompt of an image, and the provider is the judge.
const (
	ImageModel = "higgsfield-ai/soul/v2/standard"
	VideoModel = "kling-video/v3.0/pro/text-to-video"
)

// soulSizes are the sizes of SOUL v2 by their aspect ratio (aspect_ratio: 9:16, 16:9, 4:3, 3:4, 1:1, 2:3, 3:2).
var soulSizes = []string{
	"1024x1024", "1280x720", "720x1280", "1024x768", "768x1024", "1536x1024", "1024x1536",
}

// Adapter is the Higgsfield provider.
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

// Descriptor implements providers.Provider. The documentation names no host for the files a generation makes,
// so MediaHosts is empty: the person lists the host the first result names.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "Higgsfield",
		Capabilities:    []string{provider.CapabilityImage, provider.CapabilityVideo},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://console.higgsfield.ai",
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Authorization": "Key " + string(c.Secret)}
}

// Models implements providers.Provider. Higgsfield has no endpoint that lists models (they are found in its
// console), so the list is the two the documentation spells out, and any other model path is typed by the person.
// It makes no request, so the test of a connection does not prove the key.
func (*Adapter) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{
		{ID: ImageModel, Name: "SOUL v2 (standard)", Capability: provider.CapabilityImage},
		{ID: VideoModel, Name: "Kling 3.0 Pro (text to video)", Capability: provider.CapabilityVideo},
	}, nil
}

// ImageLimits implements providers.ImageGenerator: SOUL v2 takes one of seven aspect ratios and a batch of 1 or 4,
// so the product asks for one.
func (*Adapter) ImageLimits(model string) provider.ImageLimits {
	if model == ImageModel {
		return provider.ImageLimits{Sizes: soulSizes, MaxCount: 1}
	}

	return provider.ImageLimits{MaxCount: 1}
}

// VideoLimits implements providers.VideoGenerator for the model the documentation spells out: 3 to 15 seconds, 16:9,
// 9:16 or 1:1, and a prompt of 2,500 characters, since a longer one is cut there and the person would pay for a
// clip of another prompt. No model takes a first frame: the image-to-video endpoints want the public URL of an
// image, and the product sends no file to a public address.
func (*Adapter) VideoLimits(model string) provider.VideoLimits {
	if model == VideoModel {
		return provider.VideoLimits{
			MinSeconds: 3, MaxSeconds: 15, Aspects: []string{"16:9", "9:16", "1:1"}, NoFirstFrame: true,
			MaxPrompt: 2500,
		}
	}

	return provider.VideoLimits{NoFirstFrame: true}
}

type submitAnswer struct {
	RequestID string `json:"request_id"`
}

type statusAnswer struct {
	Status string `json:"status"`
	Images []struct {
		URL string `json:"url"`
	} `json:"images"`
	Video struct {
		URL string `json:"url"`
	} `json:"video"`
}

// reserved are the first segments of the endpoints of the API that are not models: a model id is a path at
// Higgsfield, and one such as "requests/<id>/cancel" would be another operation.
var reserved = []string{"requests", "estimate", "files", "webhooks"}

// idempotencyKey is one key per submission, so a request the network repeats is the same request at the provider.
func idempotencyKey() string {
	var b [16]byte

	_, _ = rand.Read(b[:])

	return hex.EncodeToString(b[:])
}

// submit is the one call that spends. For an image task it says what a failure may have cost (wire.Submission).
func submit(
	ctx context.Context, c connections.Credential, model string, body map[string]any, image bool,
) (string, error) {
	path, ok := wire.ModelPath(model)
	if first, _, _ := strings.Cut(model, "/"); !ok || slices.Contains(reserved, strings.ToLower(first)) {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	h := headers(c)
	h["Idempotency-Key"] = idempotencyKey()

	var ans submitAnswer

	call := wire.Call{Method: http.MethodPost, Path: path, Header: h, Body: body}
	if err := wire.Spender(image)(ctx, c, call, &ans); err != nil {
		return "", err
	}

	if !provider.ValidTaskID(ans.RequestID) {
		return "", wire.Unusable(image)
	}

	return ans.RequestID, nil
}

// status reads a request. The status URL is built from the endpoint of the connection and the id: the one the
// answer names is never used.
func status(ctx context.Context, c connections.Credential, id string) (statusAnswer, error) {
	var ans statusAnswer

	if !provider.ValidTaskID(id) {
		return ans, &providers.Error{Kind: providers.KindBadRequest}
	}

	path := "/requests/" + url.PathEscape(id) + "/status"

	err := wire.JSON(ctx, c, wire.Call{Method: http.MethodGet, Path: path, Header: headers(c)}, &ans)

	return ans, err
}

// Submit implements providers.VideoGenerator.
func (*Adapter) Submit(
	ctx context.Context, c connections.Credential, req provider.VideoRequest, _ *providers.VideoFrame,
) (string, error) {
	return submit(ctx, c, req.Model, map[string]any{
		"prompt": req.Prompt, "duration": req.Seconds, "aspect_ratio": req.Aspect,
	}, false)
}

// Poll implements providers.VideoGenerator. queued and in_progress are pending; completed is done; nsfw is a
// refusal and failed a failure, and the billing page says neither is charged; canceled is a failure.
func (*Adapter) Poll(ctx context.Context, c connections.Credential, id string) (providers.VideoStatus, error) {
	ans, err := status(ctx, c, id)
	if err != nil {
		return providers.VideoStatus{}, err
	}

	switch ans.Status {
	case "queued", "in_progress":
		return providers.VideoStatus{State: providers.VideoPending}, nil
	case "completed":
		return providers.VideoStatus{State: providers.VideoDone}, nil
	case "nsfw":
		return providers.VideoStatus{
			State: providers.VideoFailed, Err: &providers.Error{Kind: providers.KindRefused, Status: http.StatusOK},
		}, nil
	case "failed", "canceled":
		return providers.VideoStatus{
			State: providers.VideoFailed, Err: &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK},
		}, nil
	}

	return providers.VideoStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

// Fetch implements providers.VideoGenerator: the status is read again for the address of the clip, which is
// downloaded from a host the connection lists, with no key.
func (*Adapter) Fetch(
	ctx context.Context, c connections.Credential, id string, maxBytes int64,
) (providers.GeneratedFile, error) {
	ans, err := status(ctx, c, id)
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	if ans.Status != "completed" || ans.Video.URL == "" {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Video.URL, maxBytes, "video/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// Cancel implements providers.VideoGenerator: POST /requests/{id}/cancel. 202 is a request canceled while queued,
// which the billing page says is refunded; 400 is a request that already started, which cannot be canceled and
// goes on: that is no confirmation, and it is not an error.
func (*Adapter) Cancel(ctx context.Context, c connections.Credential, id string) (bool, error) {
	if !provider.ValidTaskID(id) {
		return false, &providers.Error{Kind: providers.KindBadRequest}
	}

	_, err := wire.Bytes(ctx, c, wire.Call{
		Method: http.MethodPost, Path: "/requests/" + url.PathEscape(id) + "/cancel", Header: headers(c),
	}, 4<<10)
	if err == nil {
		return true, nil
	}

	if pe, ok := providers.AsError(err); ok && pe.Status == http.StatusBadRequest {
		return false, nil
	}

	return false, err
}

var _ providers.ImageTaskGenerator = (*Adapter)(nil)

// imageBody is the body of a request of an image. SOUL v2 is sent the aspect ratio of the size; any other model,
// the prompt only.
func imageBody(req provider.ImageRequest) map[string]any {
	body := map[string]any{"prompt": req.Prompt}

	if req.Model == ImageModel {
		if r, ok := wire.Ratio(req.Size); ok {
			body["aspect_ratio"] = r
		}

		body["batch_size"] = 1
	}

	return body
}

// imageTask checks a task read back from a job: the id of a request, and no address, since the address of a
// request is built from the id and the one an answer names is never used.
func imageTask(task providers.ImageTask) error {
	if task.Address != "" || !provider.ValidTaskID(task.ID) || strings.Contains(task.ID, "/") {
		return &providers.Error{Kind: providers.KindBadRequest}
	}

	return nil
}

// imageStatus maps a request to the state of an image task. Once submitted, a request that ends with no file is
// not charged when it failed or was refused: the billing page says so.
func (a *Adapter) imageStatus(ans *statusAnswer) (providers.ImageStatus, error) {
	switch ans.Status {
	case "queued", "in_progress":
		return providers.ImageStatus{State: providers.ImagePending, PollAfter: a.interval()}, nil
	case "completed":
		return providers.ImageStatus{State: providers.ImageDone}, nil
	case "nsfw":
		return providers.ImageStatus{
			State: providers.ImageFailed, Err: &providers.Error{Kind: providers.KindRefused, Status: http.StatusOK},
		}, nil
	case "failed", "canceled":
		return providers.ImageStatus{
			State: providers.ImageFailed, Err: &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK},
		}, nil
	}

	return providers.ImageStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

// CheckImageTask implements providers.ImageTaskGenerator.
func (*Adapter) CheckImageTask(_ connections.Credential, task providers.ImageTask) error {
	return imageTask(task)
}

// SubmitImage implements providers.ImageTaskGenerator: POST /{model path}, with one idempotency key for the call.
func (*Adapter) SubmitImage(
	ctx context.Context, c connections.Credential, req provider.ImageRequest,
) (providers.ImageTask, error) {
	id, err := submit(ctx, c, req.Model, imageBody(req), true)
	if err != nil {
		return providers.ImageTask{}, err
	}

	// A task that could not be read again is no task: it may have been charged and is lost.
	if task := (providers.ImageTask{ID: id}); imageTask(task) == nil {
		return task, nil
	}

	return providers.ImageTask{}, wire.Unusable(true)
}

// PollImage implements providers.ImageTaskGenerator: GET /requests/{id}/status.
func (a *Adapter) PollImage(
	ctx context.Context, c connections.Credential, task providers.ImageTask,
) (providers.ImageStatus, error) {
	if err := imageTask(task); err != nil {
		return providers.ImageStatus{}, err
	}

	ans, err := status(ctx, c, task.ID)
	if err != nil {
		return providers.ImageStatus{}, err
	}

	return a.imageStatus(&ans)
}

// FetchImage implements providers.ImageTaskGenerator: the status is read again for the address of the file, which
// is downloaded from a host the connection lists, with no key.
func (*Adapter) FetchImage(
	ctx context.Context, c connections.Credential, task providers.ImageTask, maxBytes int64,
) (providers.GeneratedFile, error) {
	if err := imageTask(task); err != nil {
		return providers.GeneratedFile{}, err
	}

	ans, err := status(ctx, c, task.ID)
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	if ans.Status != "completed" || len(ans.Images) == 0 || ans.Images[0].URL == "" {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Images[0].URL, maxBytes, "image/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// CancelImage implements providers.ImageTaskGenerator: as Cancel, which confirms a request cancelled while queued.
func (a *Adapter) CancelImage(ctx context.Context, c connections.Credential, task providers.ImageTask) (bool, error) {
	if err := imageTask(task); err != nil {
		return false, err
	}

	return a.Cancel(ctx, c, task.ID)
}

// GenerateImages implements providers.ImageGenerator: it submits, polls the request every interval until it ends
// and downloads the file, in one call. It is the one-call form of the four members above: a job that has to
// survive a restart uses those (SDD-016 section 6.7), since a restart in here would submit again; the idempotency
// key covers a request the network repeats, not a new run of the job.
func (a *Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	task, err := a.SubmitImage(ctx, c, req)
	if err != nil {
		return providers.FailedSubmission(err), err
	}

	id := task.ID

	var ans statusAnswer

	// Once submitted, a request that ends with no file may have been charged, unless the billing page says not.
	owed := providers.ImageResult{Billed: 1}

	err = wire.Every(ctx, a.interval(), func(ctx context.Context) (rerr error) {
		ans, rerr = status(ctx, c, id)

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

	if len(ans.Images) == 0 || ans.Images[0].URL == "" {
		return owed, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Images[0].URL, maxBytes, "image/")
	if err != nil {
		return owed, err
	}

	return providers.ImageResult{Files: []providers.GeneratedFile{{Data: data}}}, nil
}
