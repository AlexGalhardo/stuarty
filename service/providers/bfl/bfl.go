// Package bfl is the adapter of Black Forest Labs (FLUX) for images (SDD-016 section 2.5): a task started on the
// endpoint of a model, answered with an id and a polling address, read until it is Ready, whose result is a signed
// link. The key is sent in x-key. The standard library through the gated client of a connection, no vendor SDK.
package bfl

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// ID is the provider id and the kind of its connections.
const ID = "bfl"

// DefaultEndpoint is the base URL of the global API; the paths carry the /v1.
const DefaultEndpoint = "https://api.bfl.ai"

const flux11 = "flux-pro-1.1"

// Regional are the regional API hosts the documentation names; a polling address may name one of them.
var Regional = []string{"api.eu.bfl.ai", "api.us.bfl.ai"}

// models are the endpoints of the official OpenAPI document that take a prompt, a width and a height.
var models = []providers.Model{
	{ID: "flux-2-pro", Name: "FLUX.2 [pro]", Capability: provider.CapabilityImage},
	{ID: "flux-2-max", Name: "FLUX.2 [max]", Capability: provider.CapabilityImage},
	{ID: "flux-2-klein-4b", Name: "FLUX.2 [klein] 4B", Capability: provider.CapabilityImage},
	{ID: flux11, Name: "FLUX1.1 [pro]", Capability: provider.CapabilityImage},
}

// Adapter is the Black Forest Labs provider.
type Adapter struct {
	// Interval is the wait between two polls; zero is two seconds.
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

// Descriptor implements providers.Provider. The files are on delivery.*.bfl.ai, a pattern, so the person lists the
// exact host a result names; the regional API hosts are listed because a polling address may name one.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "Black Forest Labs (FLUX)",
		Capabilities:    []string{provider.CapabilityImage},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://docs.bfl.ai/quick_start/generating_images",
		MediaHosts:      Regional,
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"x-key": string(c.Secret)}
}

// Models implements providers.Provider: GET /v1/credits (a read that spends nothing and needs the key) proves the
// key, and the list is the documented one: the API has no endpoint for it.
func (*Adapter) Models(ctx context.Context, c connections.Credential) ([]providers.Model, error) {
	_, err := wire.Bytes(ctx, c, wire.Call{Method: http.MethodGet, Path: "/v1/credits", Header: headers(c)}, 4<<10)
	if err != nil {
		return nil, err
	}

	return slices.Clone(models), nil
}

// ImageLimits implements providers.ImageGenerator: one image of one of five sizes. Every FLUX.2 model takes a width
// and a height of at least 64; FLUX1.1 [pro] takes multiples of 32 from 256 to 1440, so not 720.
func (*Adapter) ImageLimits(model string) provider.ImageLimits {
	if model == flux11 {
		return provider.ImageLimits{
			Sizes:    []string{"1024x1024", "1344x768", "768x1344", "1024x768", "768x1024"},
			MaxCount: 1,
		}
	}

	return provider.ImageLimits{
		Sizes:    []string{"1024x1024", "1280x720", "720x1280", "1024x768", "768x1024"},
		MaxCount: 1,
	}
}

type submitAnswer struct {
	ID         string `json:"id"`
	PollingURL string `json:"polling_url"`
}

type resultAnswer struct {
	Status string `json:"status"`
	Result struct {
		Sample string `json:"sample"`
	} `json:"result"`
}

// pollURL accepts the polling address of an answer only when it is on the endpoint of the connection (same scheme
// and host) or on one of the two regional hosts of the documentation over https, has no user information, and its
// path is under /v1/, with no dot segment and nothing escaped that could become one. The answer is untrusted text
// and the key goes with the request, so nothing else is followed.
func pollURL(c connections.Credential, raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" || u.Fragment != "" || !strings.HasPrefix(u.Path, "/v1/") ||
		u.EscapedPath() != path.Clean(u.Path) {
		return "", false
	}

	ep, err := url.Parse(c.Connection.Endpoint)
	if err != nil {
		return "", false
	}

	sameEndpoint := u.Scheme == ep.Scheme && u.Host == ep.Host
	regional := u.Scheme == "https" && u.Port() == "" && slices.Contains(Regional, strings.ToLower(u.Hostname()))

	if !sameEndpoint && !regional {
		return "", false
	}

	if ip := net.ParseIP(u.Hostname()); ip != nil && !ip.IsLoopback() {
		return "", false
	}

	return u.String(), true
}

// GenerateImages implements providers.ImageGenerator: it starts the task, polls the address the answer names (once
// checked, see pollURL) until it is Ready, and downloads the signed link with no key. Request Moderated and
// Content Moderated are refusals. A job that a restart interrupts here submits again (SDD-016 section 2.5).
func (a *Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	modelPath, ok := wire.ModelPath(req.Model)
	if !ok || strings.Contains(req.Model, "/") {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindBadRequest}
	}

	body := map[string]any{"prompt": req.Prompt, "output_format": "png"}

	if w, h, found := strings.Cut(req.Size, "x"); found {
		body["width"], body["height"] = atoi(w), atoi(h)
	}

	var sub submitAnswer

	call := wire.Call{Method: http.MethodPost, Path: "/v1" + modelPath, Header: headers(c), Body: body}
	if err := wire.JSON(ctx, c, call, &sub); err != nil {
		return providers.ImageResult{}, err
	}

	// The task started: the documentation does not say that one with no file is free, so it counts as charged.
	owed := providers.ImageResult{Billed: 1}

	target, ok := pollURL(c, sub.PollingURL)
	if !ok || !provider.ValidTaskID(sub.ID) {
		return owed, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	var ans resultAnswer

	err := wire.Every(ctx, a.interval(), func(ctx context.Context) error {
		ans = resultAnswer{}

		return wire.JSON(ctx, c, wire.Call{Method: http.MethodGet, URL: target, Header: headers(c)}, &ans)
	}, func() (bool, error) {
		switch ans.Status {
		case "Pending", "Reasoning", "Generating":
			return false, nil
		case "Ready":
			return true, nil
		case "Request Moderated", "Content Moderated":
			return false, &providers.Error{Kind: providers.KindRefused, Status: http.StatusOK}
		case "Error", "Failed", "Task not found", "No Card Generated":
			return false, &providers.Error{Kind: providers.KindUnavailable, Status: http.StatusOK}
		}

		return false, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	})
	if err != nil {
		return owed, err
	}

	if ans.Result.Sample == "" {
		return owed, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	data, err := wire.Media(ctx, c, ans.Result.Sample, maxBytes, "image/")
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
