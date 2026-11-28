package elevenlabs_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/connections/connectionstest"
	"github.com/AlexGalhardo/stuarty/service/providers"
	"github.com/AlexGalhardo/stuarty/service/providers/elevenlabs"
	"github.com/AlexGalhardo/stuarty/service/providers/providertest"
)

// The answers below are written by hand from the documentation of the ElevenLabs API (SDD-016 section 2.5, read on
// 2026-11-28): no key and no call to the real service was available, so nothing here was recorded from it.

const secret = "xi-SECRET-0123456789"

var (
	auth = map[string]string{"xi-api-key": secret}
	mp3  = append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), bytes.Repeat([]byte{1}, 64)...)
	req  = provider.VoiceRequest{
		Model:    "eleven_multilingual_v2",
		Text:     "Hello there",
		Voice:    "21m00Tcm4TlvDq8ikWAM",
		Language: "en",
		Format:   "mp3",
	}
)

func run(
	t *testing.T,
	fn func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter),
	xs ...providertest.Exchange,
) *providertest.Recorder {
	t.Helper()

	rec := providertest.Serve(t, "testdata", xs...)

	connectionstest.New(t, elevenlabs.ID, rec.Endpoint(""), secret).
		Do(t, func(ctx context.Context, c connections.Credential) {
			fn(ctx, c, elevenlabs.New())
		})

	return rec
}

func TestGenerateVoiceReturnsTheBytesAndSendsTheModelAndNoLanguage(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter) {
		res, err := a.GenerateVoice(ctx, c, req, 1<<20)
		if err != nil || !bytes.Equal(res.File.Data, mp3) {
			t.Fatalf("result = %d bytes, %v", len(res.File.Data), err)
		}
	}, providertest.Exchange{
		Method: "POST", Path: "/v1/text-to-speech/21m00Tcm4TlvDq8ikWAM?output_format=mp3_44100_128", Header: auth,
		AnyBody: true, Status: 200, Body: mp3, ContentType: "audio/mpeg",
	})

	if b := rec.Body(
		0,
	); !strings.Contains(b, `"text":"Hello there"`) ||
		!strings.Contains(b, `"model_id":"eleven_multilingual_v2"`) ||
		strings.Contains(b, "language") {
		t.Errorf("body = %s", b)
	}
}

func TestWavMapsToAFormatThatNeedsNoHigherPlan(t *testing.T) {
	r := req
	r.Format = "wav"

	run(t, func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter) {
		if _, err := a.GenerateVoice(ctx, c, r, 1<<20); err != nil {
			t.Fatal(err)
		}
	}, providertest.Exchange{
		Method: "POST", Path: "/v1/text-to-speech/21m00Tcm4TlvDq8ikWAM?output_format=wav_24000", AnyBody: true,
		Status: 200, Body: []byte("RIFF....WAVE"), ContentType: "audio/wav",
	})
}

func TestAnAnswerOverTheLimitIsRefused(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter) {
		if _, err := a.GenerateVoice(ctx, c, req, 8); err == nil {
			t.Fatal("an answer over the limit was taken")
		}
	}, providertest.Exchange{
		Method: "POST", Path: "/v1/text-to-speech/21m00Tcm4TlvDq8ikWAM?output_format=mp3_44100_128", AnyBody: true,
		Status: 200, Body: mp3, ContentType: "audio/mpeg",
	})
}

func TestAVoiceOrFormatThatIsNotAPathOrAKnownFormatIsRefusedBeforeARequest(t *testing.T) {
	rec := run(t, func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter) {
		for _, v := range []string{"../models", "a/b", "a?b=c", "a b"} {
			r := req
			r.Voice = v

			if _, err := a.GenerateVoice(ctx, c, r, 1<<20); err == nil {
				t.Errorf("voice %q was sent", v)
			}
		}

		r := req
		r.Format = "opus"

		if _, err := a.GenerateVoice(ctx, c, r, 1<<20); err == nil {
			t.Error("opus was sent")
		}
	})

	if len(rec.Requests) != 0 {
		t.Fatalf("%d requests were made", len(rec.Requests))
	}
}

func TestVoicesAreReadPageByPage(t *testing.T) {
	run(
		t,
		func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter) {
			vs, err := a.Voices(ctx, c)
			if err != nil || len(vs) != 2 || vs[0].ID != "v1" || vs[1].Language != "pt" ||
				vs[0].Source != providers.SourceProvider {
				t.Fatalf("voices = %+v, %v", vs, err)
			}
		},
		providertest.JSON(
			"GET",
			"/v2/voices?include_total_count=false&page_size=100",
			auth,
			200,
			`{"voices":[{"voice_id":"v1","name":"Rachel","verified_languages":[]}],"has_more":true,"next_page_token":"tok en&x"}`,
		),
		providertest.JSON(
			"GET",
			"/v2/voices?include_total_count=false&next_page_token=tok+en%26x&page_size=100",
			auth,
			200,
			`{"voices":[{"voice_id":"v2","name":"Ana","verified_languages":[{"language":"pt"}]}],"has_more":false,"next_page_token":null}`,
		),
	)
}

func TestModelsKeepTheOnesThatDoTextToSpeech(t *testing.T) {
	run(t, func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter) {
		ms, err := a.Models(ctx, c)
		if err != nil || len(ms) != 1 || ms[0].ID != "eleven_multilingual_v2" {
			t.Fatalf("models = %+v, %v", ms, err)
		}
	}, providertest.JSON(
		"GET",
		"/v1/models",
		auth,
		200,
		`[{"model_id":"eleven_multilingual_v2","name":"Multilingual v2","can_do_text_to_speech":true},{"model_id":"scribe_v1","name":"Scribe","can_do_text_to_speech":false}]`,
	))
}

func TestErrorsNeverCarryTheKeyOrTheBody(t *testing.T) {
	for status, kind := range map[int]string{401: providers.KindAuth, 429: providers.KindRateLimited, 500: providers.KindUnavailable, 422: providers.KindBadRequest} {
		run(t, func(ctx context.Context, c connections.Credential, a *elevenlabs.Adapter) {
			_, err := a.GenerateVoice(ctx, c, req, 1<<20)

			pe, ok := providers.AsError(err)
			if !ok || pe.Kind != kind {
				t.Fatalf("status %d: err = %v, want %s", status, err, kind)
			}

			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "ECHO") {
				t.Fatalf("the error holds the key or the body: %v", err)
			}
		}, providertest.JSON("POST", "/v1/text-to-speech/21m00Tcm4TlvDq8ikWAM?output_format=mp3_44100_128", auth, status, `{"detail":"ECHO `+secret+`"}`))
	}
}
