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
		return providers.ImageResult{}, err
	}

	var out providers.ImageResult

	for _, d := range ans.Data {
		if d.URL == "" || d.IsImageSafe != nil && !*d.IsImageSafe {
			out.Failed++

			if out.Err == nil {
				out.Err = &providers.Error{Kind: providers.KindRefused, Status: http.StatusOK}
			}

			continue
		}

		data, err := wire.Media(ctx, c, d.URL, maxBytes, "image/")
		if err != nil {
			if len(out.Files) == 0 && len(ans.Data) == 1 {
				return providers.ImageResult{}, err
			}

			out.Failed++

			if out.Err == nil {
				out.Err = err
			}

			continue
		}

		out.Files = append(out.Files, providers.GeneratedFile{Data: data})
	}

	return out, nil
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Api-Key": string(c.Secret)}
}
