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

func create(ctx context.Context, c connections.Credential, model string, input map[string]any) (string, error) {
	path, ok := modelPath(model)
	if !ok {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	var ans prediction

	call := wire.Call{Method: http.MethodPost, Path: path, Header: headers(c), Body: map[string]any{"input": input}}
	if err := wire.JSON(ctx, c, call, &ans); err != nil {
		return "", err
	}

	if !provider.ValidTaskID(ans.ID) {
		return "", &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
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
	})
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

// GenerateImages implements providers.ImageGenerator: it creates a prediction, polls it until it ends and
// downloads the first file. A job that a restart interrupts here submits again (SDD-016 section 2.5, rule 5).
func (a *Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	input := map[string]any{"prompt": req.Prompt, "num_outputs": 1, "output_format": "png"}

	if r, ok := wire.Ratio(req.Size); ok {
		input["aspect_ratio"] = r
	}

	id, err := create(ctx, c, req.Model, input)
	if err != nil {
		return providers.ImageResult{}, err
	}

	var ans prediction

	// Once created, a prediction that ends with no file may have been charged; only an aborted one never ran.
	owed := providers.ImageResult{Billed: 1}

	err = wire.Every(ctx, a.interval(), func(ctx context.Context) (rerr error) {
		ans, rerr = read(ctx, c, id)

		return rerr
	}, func() (bool, error) {
		switch ans.Status {
		case "starting", "processing":
			return false, nil
		case "succeeded":
			return true, nil
		case "failed", "canceled":
			return false, &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK}
		case "aborted":
			owed.Billed = 0

			return false, &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK}
		}

		return false, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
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
