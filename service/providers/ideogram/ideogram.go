// Package ideogram is the adapter of Ideogram for images (SDD-016 section 2.5): one multipart request on the
// endpoint of a model, which waits for the images and answers the addresses of the files. The standard library
// through the gated client of a connection, no vendor SDK.
package ideogram

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// ID is the provider id and the kind of its connections.
const ID = "ideogram"

// DefaultEndpoint is the base URL of the Ideogram API; the paths carry the /v2.
const DefaultEndpoint = "https://api.ideogram.ai"

// Model is the model whose page was read.
const Model = "ideogram-4-5"

// maxImages is the most images one request takes.
const maxImages = 8

// Adapter is the Ideogram provider.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// Descriptor implements providers.Provider. ideogram.ai is the host the (legacy) page of the v1 endpoint names for
// the files; the pages of v2 name none, so the person lists another one a result names.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "Ideogram",
		Capabilities:    []string{provider.CapabilityImage},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://developer.ideogram.ai/ideogram-api/api-setup",
		MediaHosts:      []string{"ideogram.ai"},
	}
}

// Models implements providers.Provider: the documented model, with no request (no harmless authenticated read
// was confirmed).
func (*Adapter) Models(context.Context, connections.Credential) ([]providers.Model, error) {
	return []providers.Model{{ID: Model, Name: "Ideogram 4.5", Capability: provider.CapabilityImage}}, nil
}

// ImageLimits implements providers.ImageGenerator: 1 to 8 images, in a preset size the page shows.
func (*Adapter) ImageLimits(string) provider.ImageLimits {
	return provider.ImageLimits{Sizes: []string{"1024x1024", "2048x2048", "1440x2880"}, MaxCount: maxImages}
}

type answer struct {
	Data []struct {
		URL         string `json:"url"`
		IsImageSafe *bool  `json:"is_image_safe"`
	} `json:"data"`
}

// GenerateImages implements providers.ImageGenerator: POST /v2/image/generate/{model}, a multipart form of prompt,
// num_images and size, which answers when the images are ready. An image the provider marks as not safe has no
// address and counts as one that did not arrive. Each address is downloaded from a host the connection lists,
// with no key. The request is synchronous, so a restart cuts it and the job runs it again (SDD-016 section 2.5).
func (*Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	path, ok := wire.ModelPath(req.Model)
	if !ok || strings.Contains(req.Model, "/") {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindBadRequest}
	}

	form := map[string]string{"prompt": req.Prompt, "num_images": strconv.Itoa(max(req.Count, 1))}
	if req.Size != "" {
		form["size"] = req.Size
	}

	var ans answer

	call := wire.Call{Method: http.MethodPost, Path: "/v2/image/generate" + path, Header: headers(c), Form: form}
	if err := wire.JSON(ctx, c, call, &ans); err != nil {
		if pe, ok := providers.AsError(err); ok && pe.Status == http.StatusUnprocessableEntity {
			// The page documents a 422 as a prompt that did not pass the safety checks.
			pe.Kind = providers.KindRefused
		}

		return providers.ImageResult{}, err
	}

	if len(ans.Data) == 0 {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	var out providers.ImageResult

	// Only the images asked for are fetched and held, whatever the answer lists. One that does not arrive was made,
	// and the documentation does not say that it is free.
	for _, d := range ans.Data[:min(len(ans.Data), max(req.Count, 1))] {
		var (
			data []byte
			err  error = &providers.Error{Kind: providers.KindRefused, Status: http.StatusOK}
		)

		if d.URL != "" && (d.IsImageSafe == nil || *d.IsImageSafe) {
			data, err = wire.Media(ctx, c, d.URL, maxBytes, "image/")
		}

		if err != nil {
			out.Failed++
			out.Billed++

			if out.Err == nil {
				out.Err = err
			}

			continue
		}

		out.Files = append(out.Files, providers.GeneratedFile{Data: data})
	}

	// A cancelled or expired context ends the whole request; a batch that delivers none fails with its first error.
	switch {
	case ctx.Err() != nil:
		return providers.ImageResult{Billed: len(out.Files) + out.Billed}, ctx.Err()
	case len(out.Files) == 0:
		return providers.ImageResult{Billed: out.Billed}, out.Err
	}

	return out, nil
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Api-Key": string(c.Secret)}
}
