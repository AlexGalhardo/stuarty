// Package elevenlabs is the adapter of ElevenLabs for speech (SDD-016 section 2.5): one JSON request on the path of a
// voice that answers the bytes of the audio, a list of models and a list of voices. The standard library through
// the gated client of a connection, no vendor SDK.
package elevenlabs

import (
	"context"
	"net/http"
	"net/url"
	"regexp"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/wire"
)

// ID is the provider id and the kind of its connections.
const ID = "elevenlabs"

// DefaultEndpoint is the base URL of the ElevenLabs API; the paths carry /v1 and /v2.
const DefaultEndpoint = "https://api.elevenlabs.io"

const (
	// pageSize is the most voices a page holds, and pages is how many are read.
	pageSize = 100
	pages    = 5
)

// formats are the output formats of the documentation that the product can name: the others need a higher plan
// (PCM and WAV at 44.1 kHz) or are not the container the product checks (opus_*).
var formats = map[string]string{"mp3": "mp3_44100_128", "wav": "wav_24000"}

var voiceRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Adapter is the ElevenLabs provider.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

// Descriptor implements providers.Provider. No media host: the audio is the body of the answer.
func (*Adapter) Descriptor() providers.Descriptor {
	return providers.Descriptor{
		ID: ID, Name: "ElevenLabs",
		Capabilities:    []string{provider.CapabilityVoice},
		CredentialKinds: []string{provider.CredentialAPIKey},
		DefaultEndpoint: DefaultEndpoint,
		DocsURL:         "https://elevenlabs.io/app/settings/api-keys",
	}
}

func headers(c connections.Credential) map[string]string {
	return map[string]string{"xi-api-key": string(c.Secret)}
}

// Models implements providers.Provider: GET /v1/models, a list of objects with model_id and name; the ones that
// say they cannot do text to speech are dropped.
func (*Adapter) Models(ctx context.Context, c connections.Credential) ([]providers.Model, error) {
	var ans []struct {
		ID    string `json:"model_id"`
		Name  string `json:"name"`
		CanTT *bool  `json:"can_do_text_to_speech"`
	}

	if err := wire.JSON(
		ctx,
		c,
		wire.Call{Method: http.MethodGet, Path: "/v1/models", Header: headers(c)},
		&ans,
	); err != nil {
		return nil, err
	}

	out := make([]providers.Model, 0, len(ans))

	for _, m := range ans {
		if m.CanTT != nil && !*m.CanTT {
			continue
		}

		out = append(out, providers.Model{ID: m.ID, Name: m.Name, Capability: provider.CapabilityVoice})
	}

	return out, nil
}

// VoiceLimits implements providers.VoiceGenerator: mp3 and wav. The longest text of a model is only in the live list
// of models, which is not read here, so the default of SDD-016 section 5.2 applies and the provider is the judge.
func (*Adapter) VoiceLimits(string) provider.VoiceLimits {
	return provider.VoiceLimits{Formats: []string{"mp3", "wav"}}
}

type voicesAnswer struct {
	Voices []struct {
		ID       string `json:"voice_id"`
		Name     string `json:"name"`
		Verified []struct {
			Language string `json:"language"`
		} `json:"verified_languages"`
	} `json:"voices"`
	HasMore       bool   `json:"has_more"`
	NextPageToken string `json:"next_page_token"`
}

// Voices implements providers.VoiceGenerator: GET /v2/voices, up to five pages of a hundred.
func (*Adapter) Voices(ctx context.Context, c connections.Credential) ([]providers.Voice, error) {
	var out []providers.Voice

	token := ""

	for range pages {
		q := url.Values{"page_size": {"100"}, "include_total_count": {"false"}}
		if token != "" {
			q.Set("next_page_token", token)
		}

		var ans voicesAnswer

		call := wire.Call{Method: http.MethodGet, Path: "/v2/voices?" + q.Encode(), Header: headers(c)}
		if err := wire.JSON(ctx, c, call, &ans); err != nil {
			return nil, err
		}

		for _, v := range ans.Voices {
			lang := ""
			if len(v.Verified) > 0 {
				lang = v.Verified[0].Language
			}

			out = append(out, providers.Voice{ID: v.ID, Name: v.Name, Language: lang, Source: providers.SourceProvider})
		}

		if !ans.HasMore || ans.NextPageToken == "" {
			break
		}

		token = ans.NextPageToken
	}

	return out, nil
}

// GenerateVoice implements providers.VoiceGenerator: POST /v1/text-to-speech/{voice_id}?output_format=... with the
// text and the model; the answer is the audio. The language is not sent (eleven_multilingual_v2 does not take it).
func (*Adapter) GenerateVoice(
	ctx context.Context, c connections.Credential, req provider.VoiceRequest, maxBytes int64,
) (providers.VoiceResult, error) {
	format, ok := formats[req.Format]
	if !ok || !voiceRe.MatchString(req.Voice) {
		return providers.VoiceResult{}, &providers.Error{Kind: providers.KindBadRequest}
	}

	h := headers(c)
	h["Accept"] = "*/*"

	data, err := wire.Bytes(ctx, c, wire.Call{
		Method: http.MethodPost,
		Path:   "/v1/text-to-speech/" + url.PathEscape(req.Voice) + "?output_format=" + url.QueryEscape(format),
		Header: h, Body: map[string]any{"text": req.Text, "model_id": req.Model},
	}, maxBytes)
	if err != nil {
		return providers.VoiceResult{}, err
	}

	return providers.VoiceResult{File: providers.GeneratedFile{Data: data}}, nil
}
