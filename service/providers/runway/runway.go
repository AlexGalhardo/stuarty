// Package runway is the adapter of Runway for video (SDD-016 section 2.5): a task started on the text-to-video
// endpoint, read by its id until it ends, whose output is a list of addresses of files. The standard library
// through the gated client of a connection, no vendor SDK.
package runway

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf16"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// ID is the provider id and the kind of its connections.
const ID = "runway"

// DefaultEndpoint is the base URL of the Runway API; the paths carry the /v1.
const DefaultEndpoint = "https://api.dev.runwayml.com"

// Version is the X-Runway-Version of the documentation.
const Version = "2024-11-06"

// Model is the one model whose request shape was confirmed.
const Model = "gen4.5"

// maxPrompt is the longest promptText of gen4.5, in UTF-16 code units.
const maxPrompt = 1000

// Adapter is the Runway provider.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// Descriptor implements providers.Provider. The documentation names no host for the files (the output is a list
// of addresses that expire in 24 to 48 hours), so MediaHosts is empty and the person lists the one a result names.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "Runway",
		Capabilities:    []string{provider.CapabilityVideo},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://dev.runwayml.com",
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Authorization": "Bearer " + string(c.Secret), "X-Runway-Version": Version}
}

// Models implements providers.Provider: the documented model, with no request (no harmless authenticated read
// was confirmed).
func (*Adapter) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{{ID: Model, Name: "Gen-4.5", Capability: provider.CapabilityVideo}}, nil
}

// VideoLimits implements providers.VideoGenerator: gen4.5 makes 2 to 10 seconds in the two ratios the adapter
// maps. The first frame is not offered (SDD-016 section 2.5).
func (*Adapter) VideoLimits(string) provider.VideoLimits {
	return provider.VideoLimits{
		MinSeconds: 2, MaxSeconds: 10, Aspects: []string{"16:9", "9:16"}, NoFirstFrame: true,
		MaxPrompt: maxPrompt, PromptUTF16: true,
	}
}

var ratios = map[string]string{"16:9": "1280:720", "9:16": "720:1280"}

type taskAnswer struct {
	ID     string   `json:"id"`
	Status string   `json:"status"`
	Output []string `json:"output"`
	// FailureCode is why a task failed, and Cost what a task that ended cost ("fully refunded tasks report 0").
	FailureCode string `json:"failureCode"`
	Cost        *struct {
		Credits *float64 `json:"credits"`
	} `json:"cost"`
}

// Submit implements providers.VideoGenerator: POST /v1/text_to_video.
func (*Adapter) Submit(
	ctx context.Context, c connections.Credential, req provider.VideoRequest, _ *providers.VideoFrame,
) (string, error) {
	ratio, ok := ratios[req.Aspect]
	if !ok || req.Model != Model || len(utf16.Encode([]rune(req.Prompt))) > maxPrompt {
		return "", &providers.Error{Kind: providers.KindBadRequest}
	}

	var ans taskAnswer

	call := wire.Call{
		Method: http.MethodPost, Path: "/v1/text_to_video", Header: headers(c),
		Body: map[string]any{"model": req.Model, "promptText": req.Prompt, "ratio": ratio, "duration": req.Seconds},
	}
	if err := wire.JSON(ctx, c, call, &ans); err != nil {
		return "", err
	}

	if !provider.ValidTaskID(ans.ID) {
		return "", &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	return ans.ID, nil
}

// read reads a task; its address is built from the id.
func read(ctx context.Context, c connections.Credential, id string) (taskAnswer, error) {
	var ans taskAnswer

	if !provider.ValidTaskID(id) {
		return ans, &providers.Error{Kind: providers.KindBadRequest}
	}

	call := wire.Call{Method: http.MethodGet, Path: "/v1/tasks/" + url.PathEscape(id), Header: headers(c)}

	err := wire.JSON(ctx, c, call, &ans)

	return ans, err
}

// Poll implements providers.VideoGenerator: PENDING, THROTTLED and RUNNING are pending, SUCCEEDED is done, FAILED
// and CANCELLED are failures, and a failure of content moderation is a refusal. A task that ended says what it
// cost: it is free only when that is zero (a SAFETY.INPUT failure and a task canceled while running are charged).
func (*Adapter) Poll(ctx context.Context, c connections.Credential, id string) (providers.VideoStatus, error) {
	ans, err := read(ctx, c, id)
	if err != nil {
		return providers.VideoStatus{}, err
	}

	switch ans.Status {
	case "PENDING", "THROTTLED", "RUNNING":
		return providers.VideoStatus{State: providers.VideoPending}, nil
	case "SUCCEEDED":
		return providers.VideoStatus{State: providers.VideoDone}, nil
	case "FAILED", "CANCELLED":
		kind := providers.KindUnavailable
		if strings.HasPrefix(ans.FailureCode, "SAFETY.") ||
			strings.HasPrefix(ans.FailureCode, "INPUT_PREPROCESSING.SAFETY.") {
			kind = providers.KindRefused
		}

		return providers.VideoStatus{
			State:   providers.VideoFailed,
			Charged: ans.Cost == nil || ans.Cost.Credits == nil || *ans.Cost.Credits != 0,
			Err:     &providers.Error{Kind: kind, Status: http.StatusOK},
		}, nil
	}

	return providers.VideoStatus{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
}

// Fetch implements providers.VideoGenerator: the task is read again (the addresses of the output expire, so a
// fresh one is taken) and the first is downloaded from a host the connection lists, with no key.
func (*Adapter) Fetch(
	ctx context.Context, c connections.Credential, id string, maxBytes int64,
) (providers.GeneratedFile, error) {
	ans, err := read(ctx, c, id)
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	if ans.Status != "SUCCEEDED" || len(ans.Output) == 0 {
		return providers.GeneratedFile{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Output[0], maxBytes, "video/")
	if err != nil {
		return providers.GeneratedFile{}, err
	}

	return providers.GeneratedFile{Data: data}, nil
}

// Cancel implements providers.VideoGenerator: DELETE /v1/tasks/{id}, which cancels a task that is pending,
// throttled or running. The documentation says that neither a refund nor a successful cancellation guarantees that
// the generation stops, so it is never a confirmation.
func (*Adapter) Cancel(ctx context.Context, c connections.Credential, id string) (bool, error) {
	if !provider.ValidTaskID(id) {
		return false, &providers.Error{Kind: providers.KindBadRequest}
	}

	_, err := wire.Bytes(ctx, c, wire.Call{
		Method: http.MethodDelete, Path: "/v1/tasks/" + url.PathEscape(id), Header: headers(c),
	}, 4<<10)

	return false, err
}
