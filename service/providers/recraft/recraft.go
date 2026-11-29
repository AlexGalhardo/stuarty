// Package recraft is the adapter of Recraft for raster images (SDD-016 section 2.5): one JSON request that waits
// for the images and answers them as base64, so no file is fetched from a host. The vector (SVG) models are not
// offered. The standard library through the gated client of a connection, no vendor SDK.
package recraft

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// ID is the provider id and the kind of its connections.
const ID = "recraft"

// DefaultEndpoint is the base URL of the Recraft API.
const DefaultEndpoint = "https://external.api.recraft.ai/v1"

// The raster models of the documentation.
const (
	ModelV4 = "recraftv4_1"
	ModelV3 = "recraftv3"
)

// maxImages is the most images one request takes (n is 1 to 6).
const maxImages = 6

var (
	sizesV4 = []string{
		"1024x1024", "1536x768", "768x1536", "1280x832", "832x1280", "1216x896", "896x1216", "1152x896",
		"896x1152", "832x1344", "1280x896", "896x1280", "1344x768", "768x1344",
	}
	sizesV3 = []string{
		"1024x1024", "2048x1024", "1024x2048", "1536x1024", "1024x1536", "1365x1024", "1024x1365", "1280x1024",
		"1024x1280", "1024x1707", "1434x1024", "1024x1434", "1820x1024", "1024x1820",
	}
)

// Adapter is the Recraft provider.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// Descriptor implements providers.Provider. No media host: the images are asked for as base64.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "Recraft",
		Capabilities:    []string{provider.CapabilityImage},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://www.recraft.ai/docs/api-reference/endpoints",
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"Authorization": "Bearer " + string(c.Secret)}
}

// Models implements providers.Provider: GET /users/me (documented to report the credits balance, a read that
// spends nothing and needs the key) proves the key, and the list is the documented raster models.
func (*Adapter) Models(ctx context.Context, c connections.Credential) ([]providers.Model, error) {
	_, err := wire.Bytes(ctx, c, wire.Call{Method: http.MethodGet, Path: "/users/me", Header: headers(c)}, 64<<10)
	if err != nil {
		return nil, err
	}

	return []providers.Model{
		{ID: ModelV4, Name: "Recraft V4.1", Capability: provider.CapabilityImage},
		{ID: ModelV3, Name: "Recraft V3", Capability: provider.CapabilityImage},
	}, nil
}

// ImageLimits implements providers.ImageGenerator: 1 to 6 images, in the sizes of the appendix of the model, with a
// prompt of 1,000 characters for V3 (V4.1 takes 10,000, more than the product sends).
func (*Adapter) ImageLimits(model string) provider.ImageLimits {
	if model == ModelV3 {
		return provider.ImageLimits{Sizes: sizesV3, MaxCount: maxImages, MaxPrompt: 1000}
	}

	return provider.ImageLimits{Sizes: sizesV4, MaxCount: maxImages}
}

type answer struct {
	Data []struct {
		B64 string `json:"b64_json"`
	} `json:"data"`
}

// GenerateImages implements providers.ImageGenerator: POST /images/generations with response_format b64_json and
// image_format png, so each image is bytes in the answer and nothing is fetched. The request is synchronous, so a
// restart cuts it and the job runs it again (SDD-016 section 2.5).
func (*Adapter) GenerateImages(
	ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64,
) (providers.ImageResult, error) {
	if strings.HasSuffix(req.Model, "_vector") || strings.Contains(req.Model, "vector") {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindBadRequest}
	}

	n := max(req.Count, 1)

	var ans answer

	call := wire.Call{
		Method: http.MethodPost, Path: "/images/generations", Header: headers(c),
		Body: map[string]any{
			"prompt": req.Prompt, "model": req.Model, "size": req.Size, "n": n,
			"response_format": "b64_json", "image_format": "png",
		},
		MaxAnswer: int64(n)*(maxBytes/3*4+8) + 256<<10,
	}
	if err := wire.JSON(ctx, c, call, &ans); err != nil {
		return providers.ImageResult{}, err
	}

	if len(ans.Data) == 0 {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	var out providers.ImageResult

	// Only the images asked for are kept, whatever the answer lists. One that cannot be read was made and charged.
	for _, d := range ans.Data[:min(len(ans.Data), n)] {
		data, err := base64.StdEncoding.DecodeString(d.B64)
		if err != nil || len(data) == 0 || int64(len(data)) > maxBytes {
			out.Failed++
			out.Billed++

			if out.Err == nil {
				out.Err = &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
			}

			continue
		}

		out.Files = append(out.Files, providers.GeneratedFile{Data: data})
	}

	if len(out.Files) == 0 {
		return providers.ImageResult{Billed: out.Billed}, out.Err
	}

	return out, nil
}
