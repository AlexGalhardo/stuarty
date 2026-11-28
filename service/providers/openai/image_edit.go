package openai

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

// removeBackgroundPrompt is what the adapter asks of the model. OpenAI has no operation of this name: the edit
// of a picture with a prompt and a transparent background is the documented way (SDD-016 section 2.4).
const removeBackgroundPrompt = "Remove the background of this picture. Keep the subject exactly as it is, with clean " +
	"edges and unchanged colours, and make everything behind it transparent."

// EditLimits implements providers.ImageEditor with what the documentation of OpenAI gives for the models of the
// GPT Image family, which do the edit with a transparent background; another model has no documented limit and
// the provider is the judge.
func (*Adapter) EditLimits(model string) provider.EditLimits {
	if strings.HasPrefix(model, "gpt-image") || strings.HasPrefix(model, "chatgpt-image") {
		return provider.EditLimits{
			Operations: provider.EditOperations,
			Sizes:      []string{"1024x1024", "1536x1024", "1024x1536"},
		}
	}

	return provider.EditLimits{}
}

type imageSource struct {
	ImageURL string `json:"image_url"`
}

type editRequest struct {
	Model        string        `json:"model"`
	Prompt       string        `json:"prompt"`
	Images       []imageSource `json:"images"`
	Mask         *imageSource  `json:"mask,omitempty"`
	Background   string        `json:"background"`
	OutputFormat string        `json:"output_format"`
	N            int           `json:"n"`
	Size         string        `json:"size,omitempty"`
}

// RemoveBackground implements providers.ImageEditor: POST /images/edits with the picture as a base64 data URL,
// a prompt that asks for the background to go and background transparent. The answer is read as that of
// GenerateImages: base64, or a URL fetched with the gated client.
func (*Adapter) RemoveBackground(
	ctx context.Context,
	c connections.Credential,
	req provider.EditRequest,
	src providers.SourceImage,
	maxBytes int64,
) (providers.ImageResult, error) {
	if len(src.Data) == 0 || src.Format == "" {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindBadRequest}
	}

	return edit(ctx, c, editRequest{
		Model:      req.Model,
		Prompt:     removeBackgroundPrompt,
		Images:     []imageSource{dataURL(src)},
		Background: "transparent", OutputFormat: "png", N: 1, Size: req.Size,
	}, maxBytes)
}

func dataURL(src providers.SourceImage) imageSource {
	return imageSource{ImageURL: "data:image/" + src.Format + ";base64," + base64.StdEncoding.EncodeToString(src.Data)}
}

// edit sends one request to POST /images/edits and reads the answer as that of GenerateImages.
func edit(
	ctx context.Context,
	c connections.Credential,
	body editRequest,
	maxBytes int64,
) (providers.ImageResult, error) {
	var ans imageAnswer

	call := wire.Call{
		Method: http.MethodPost, Path: "/images/edits", Header: headers(c), Body: body,
		MaxAnswer: maxBytes/3*4 + 8 + answerSlack,
	}

	if err := wire.JSON(ctx, c, call, &ans); err != nil {
		return providers.ImageResult{}, err
	}

	if len(ans.Data) == 0 {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindUnreadable, Status: http.StatusOK}
	}

	d := &ans.Data[0]

	data, err := imageBytes(ctx, c, d.B64, d.URL, maxBytes)
	if err != nil {
		return providers.ImageResult{}, err
	}

	return providers.ImageResult{Files: []providers.GeneratedFile{{Data: data, RevisedPrompt: d.RevisedPrompt}}}, nil
}

// The prompts of the operations of epic 114, which OpenAI has no operation for: the edit of a picture with a
// prompt (and a mask) is the documented way (SDD-016 section 2.4).
const (
	magicEraserPrompt = "Remove the objects inside the masked area and fill it with what is naturally around it: " +
		"the same background, texture, light and perspective. Leave everything outside the masked area exactly as it is."
	outpaintPrompt = "Extend this picture into the transparent area around it, continuing the scene naturally in " +
		"the same style, light and perspective. Leave the existing picture exactly as it is."
	upscalePrompt = "Reproduce this picture at a higher resolution: the same content, composition and colours, " +
		"sharper, with fine detail restored and nothing added or removed."
)

// Retouch implements providers.ImageRetoucher: the same POST /images/edits as RemoveBackground, with a mask for the
// operations that change a region and the prompt of the person or of the adapter.
func (*Adapter) Retouch(
	ctx context.Context,
	c connections.Credential,
	req provider.EditRequest,
	src providers.SourceImage,
	mask *providers.SourceImage,
	maxBytes int64,
) (providers.ImageResult, error) {
	if len(src.Data) == 0 || src.Format == "" {
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindBadRequest}
	}

	body := editRequest{
		Model:        req.Model,
		Images:       []imageSource{dataURL(src)},
		Background:   "auto",
		OutputFormat: "png",
		N:            1,
		Size:         req.Size,
	}

	needsMask := false

	switch req.Operation {
	case provider.OperationInpaintFill:
		body.Prompt, needsMask = req.Prompt, true
	case provider.OperationMagicEraser:
		body.Prompt, needsMask = magicEraserPrompt, true
	case provider.OperationOutpaintExpand:
		body.Prompt, needsMask = outpaintPrompt, true

		if req.Prompt != "" {
			body.Prompt += " What to add: " + req.Prompt
		}
	case provider.OperationUpscale:
		body.Prompt = upscalePrompt
	default:
		return providers.ImageResult{}, &providers.Error{Kind: providers.KindBadRequest}
	}

	if needsMask {
		if mask == nil || len(mask.Data) == 0 {
			return providers.ImageResult{}, &providers.Error{Kind: providers.KindBadRequest}
		}

		m := dataURL(*mask)
		body.Mask = &m
	}

	return edit(ctx, c, body, maxBytes)
}
