// Package fal is the adapter of fal.ai for images and video (SDD-016 section 2.5). Every generation goes through
// its queue: a request on the path of an app answers a request id, which is polled until it is completed and read
// for the result. The task id the job stores is "<request id>:<owner>/<app>", because the documentation says the
// status, result and cancel paths take the owner and the app only. The standard library through the gated client
// of a connection, no vendor SDK.
package fal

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
const ID = "fal"

// DefaultEndpoint is the base URL of the queue of fal.ai.
const DefaultEndpoint = "https://queue.fal.run"

// The two apps whose input and output the documentation spells out.
const (
	ImageModel = "fal-ai/flux/schnell"
	VideoModel = "fal-ai/kling-video/v2.5-turbo/pro/text-to-video"
)

// Adapter is the fal.ai provider.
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

// Descriptor implements providers.Provider. The media hosts are the two the documentation names ("such as
// v3.fal.media" and fal.media); a file on another host (an example of the documentation shows Google Cloud
// Storage) is listed by the person.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "fal.ai",
		Capabilities:    []string{provider.CapabilityImage, provider.CapabilityVideo},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://fal.ai/dashboard/keys",
		MediaHosts:      []string{"v3.fal.media", "fal.media"},
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Authorization": "Key " + string(c.Secret)}
}

// Models implements providers.Provider: the two documented apps. No endpoint that lists the models of fal.ai was
// confirmed, and no harmless authenticated read either, so it makes no request.
func (*Adapter) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{
		{ID: ImageModel, Name: "FLUX schnell", Capability: provider.CapabilityImage},
		{ID: VideoModel, Name: "Kling 2.5 Turbo Pro (text to video)", Capability: provider.CapabilityVideo},
	}, nil
}

// ImageLimits implements providers.ImageGenerator: one image of a size the person picks.
func (*Adapter) ImageLimits(model string) provider.ImageLimits {
	if model == ImageModel {
		return provider.ImageLimits{
			Sizes: []string{"1024x1024", "1280x720", "720x1280", "1024x768", "768x1024"}, MaxCount: 1,
		}
	}

	return provider.ImageLimits{MaxCount: 1}
}

// VideoLimits implements providers.VideoGenerator: Kling 2.5 Turbo Pro makes 5 or 10 seconds in 16:9, 9:16 or 1:1.
// Submit sends only those two lengths, whatever the model. No model takes a first frame (that is another app that
// takes the URL of an image).
func (*Adapter) VideoLimits(model string) provider.VideoLimits {
	if model == VideoModel {
		return provider.VideoLimits{
			MinSeconds: 5, MaxSeconds: 10, Lengths: []int{5, 10}, Aspects: []string{"16:9", "9:16", "1:1"},
			NoFirstFrame: true,
		}
	}

	return provider.VideoLimits{Lengths: []int{5, 10}, NoFirstFrame: true}
}

// app is the owner and the app of a model path, the first two segments.
func app(model string) (string, bool) {
	if _, ok := wire.ModelPath(model); !ok {
		return "", false
	}

	parts := strings.Split(model, "/")
	if len(parts) < 2 {
		return "", false
	}

	return parts[0] + "/" + parts[1], true
}

// taskID is "<request id>:<owner>/<app>", and split reads it back; both ends are checked.
func taskID(requestID, ownerApp string) (string, bool) {
	id := requestID + ":" + ownerApp

	return id, provider.ValidTaskID(requestID) && !strings.Contains(requestID, ":") && provider.ValidTaskID(id)
}

func split(id string) (requestID, ownerApp string, ok bool) {
	requestID, ownerApp, ok = strings.Cut(id, ":")
	if !ok || !provider.ValidTaskID(id) || strings.Contains(ownerApp, ":") {
		return "", "", false
	}

	if _, good := wire.ModelPath(ownerApp); !good || strings.Count(ownerApp, "/") != 1 {
		return "", "", false
	}

	return requestID, ownerApp, true
}

type submitAnswer struct {
	RequestID string `json:"request_id"`
}

type statusAnswer struct {
	Status string `json:"status"`
	// Error and ErrorType are present only on a COMPLETED request that failed; their text is never shown.
	Error     json.RawMessage `json:"error"`
	ErrorType string          `json:"error_type"`
}

func (a *statusAnswer) failed() bool {
	return a.Status == "COMPLETED" && (a.ErrorType != "" || len(a.Error) > 0 && string(a.Error) != "null")
}

type resultAnswer struct {
	Images []struct {
		URL string `json:"url"`
	} `json:"images"`
	Video struct {
		URL string `json:"url"`
	} `json:"video"`
}

func submit(ctx context.Context, c connections.Credential, model string, body map[string]any) (string, error) {
	ownerApp, ok := app(model)
	if !ok {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	path, _ := wire.ModelPath(model)

	var ans submitAnswer

	if err := wire.JSON(
		ctx,
		c,
		wire.Call{Method: http.MethodPost, Path: path, Header: headers(c), Body: body},
		&ans,
	); err != nil {
		return "", err
	}

	id, ok := taskID(ans.RequestID, ownerApp)
	if !ok {
		return "", &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	return id, nil
}

// requestPath builds the address of a request from the task id; the one the answer names is never used.
func requestPath(id, tail string) (string, error) {
	requestID, ownerApp, ok := split(id)
	if !ok {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	return "/" + ownerApp + "/requests/" + url.PathEscape(requestID) + tail, nil
}

func status(ctx context.Context, c connections.Credential, id string) (statusAnswer, error) {
	var ans statusAnswer

	path, err := requestPath(id, "/status")
	if err != nil {
		return ans, err
	}

	err = wire.JSON(ctx, c, wire.Call{Method: http.MethodGet, Path: path, Header: headers(c)}, &ans)

	return ans, err
}

func result(ctx context.Context, c connections.Credential, id string) (resultAnswer, error) {
	var ans resultAnswer

	path, err := requestPath(id, "")
	if err != nil {
		return ans, err
	}

	err = wire.JSON(ctx, c, wire.Call{Method: http.MethodGet, Path: path, Header: headers(c)}, &ans)

	return ans, err
}

// Submit implements providers.VideoGenerator: the apps the documentation spells out take prompt, duration (a
// string, "5" or "10") and aspect_ratio.
func (*Adapter) Submit(
	ctx context.Context, c connections.Credential, req provider.VideoRequest, _ *providers.VideoFrame,
) (string, error) {
	if req.Seconds != 5 && req.Seconds != 10 {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	return submit(ctx, c, req.Model, map[string]any{
		"prompt": req.Prompt, "duration": itoa(req.Seconds), "aspect_ratio": req.Aspect,
	})
}

func itoa(n int) string {
	if n == 10 {
		return "10"
	}

	return "5"
}

// Poll implements providers.VideoGenerator: IN_QUEUE and IN_PROGRESS are pending, COMPLETED is done, or failed when
// it names an error. A failure the model reports instead is an error when its result is read. The documentation
// says only that a failure with a 5xx is free, so a failed request is charged.
func (*Adapter) Poll(ctx context.Context, c connections.Credential, id string) (providers.VideoStatus, error) {
	st, err := status(ctx, c, id)
	if err != nil {
		return providers.VideoStatus{}, err
	}

	switch {
	case st.Status == "IN_QUEUE" || st.Status == "IN_PROGRESS":
		return providers.VideoStatus{State: providers.VideoPending}, nil
	case st.failed():
		return providers.VideoStatus{
			State: providers.VideoFailed, Charged: true,
			Err: &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK},
		}, nil
	case st.Status == "COMPLETED":
		return providers.VideoStatus{State: providers.VideoDone}, nil
	}

	return providers.VideoStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

// Fetch implements providers.VideoGenerator: the result is read, and the clip it names is downloaded from a host
// the connection lists, with no key.
func (*Adapter) Fetch(
	ctx context.Context, c connections.Credential, id string, maxBytes int64,
) (providers.GeneratedFile, error) {
	ans, err := result(ctx, c, id)
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	if ans.Video.URL == "" {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Video.URL, maxBytes, "video/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// Cancel implements providers.VideoGenerator: PUT .../cancel. 200 says the request was removed from the queue
// before it ran, so nothing is charged; 202 asks to cancel a request in progress, which may still complete.
func (*Adapter) Cancel(ctx context.Context, c connections.Credential, id string) (bool, error) {
	path, err := requestPath(id, "/cancel")
	if err != nil {
		return false, err
	}

	var raw json.RawMessage

	res := wire.JSON(ctx, c, wire.Call{Method: http.MethodPut, Path: path, Header: headers(c)}, &raw)
	if res != nil {
		if pe, ok := providers.AsError(
			res,
		); ok &&
			(pe.Status == http.StatusBadRequest || pe.Status == http.StatusNotFound) {
			return false, nil
		}

		return false, res
	}

	var ans statusAnswer

	_ = json.Unmarshal(raw, &ans)

	return ans.Status == "OK", nil
}

// GenerateImages implements providers.ImageGenerator: it submits, polls until COMPLETED, reads the result and
// downloads the first image. A job that a restart interrupts here submits again (SDD-016 section 2.5, rule 5).
func (a *Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	body := map[string]any{"prompt": req.Prompt, "num_images": 1, "output_format": "png"}

	if w, h, ok := strings.Cut(req.Size, "x"); ok {
		body["image_size"] = map[string]any{"width": atoi(w), "height": atoi(h)}
	}

	id, err := submit(ctx, c, req.Model, body)
	if err != nil {
		return providers.ImageResult{}, err
	}

	var st statusAnswer

	// Once submitted, a request that ends with no file may have been charged: only some failures are said to be free.
	owed := providers.ImageResult{Billed: 1}

	err = wire.Every(ctx, a.interval(), func(ctx context.Context) (rerr error) {
		st, rerr = status(ctx, c, id)

		return rerr
	}, func() (bool, error) {
		switch {
		case st.Status == "IN_QUEUE" || st.Status == "IN_PROGRESS":
			return false, nil
		case st.failed():
			return false, &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK}
		case st.Status == "COMPLETED":
			return true, nil
		}

		return false, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	})
	if err != nil {
		return owed, err
	}

	ans, err := result(ctx, c, id)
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

func atoi(s string) int {
	n := 0

	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}

		n = n*10 + int(r-'0')
	}

	return n
}
