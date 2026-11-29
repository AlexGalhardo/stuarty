# SDD-016: The AI provider layer (API key, text generation, cost)

- Status: Draft (2026-11-19). Written by epic 09, extended by epic 10 (image and voice, sections 2.2, 4.5, 5.1, 5.2, 6.1 to 6.3 and the lines marked epic 10), by epic 11 (video, sections 2.3, 4.5, 5.4, 6.4 and the lines marked epic 11) by epic 30 (editing an image with a model, sections 2.4, 5.5 and 6.5 and the lines marked epic 30) and by epic 109 (the native providers of image, video and voice, section 2.5); and by epic 119 (the image of an asynchronous provider is resumable, sections 2.5 rule 5 and 6.7); the code follows in the same epics.
- Depends on: ADR-0036 (one provider layer), ADR-0032 (outbound only to connected destinations; costly generation waits for a person), ADR-0033 (the vault), ADR-0018 (jobs), SDD-000 (names), SDD-007 (threat model, untrusted text), SDD-014 (connections and vault), SDD-015 (approval and cost)
- Implements: PRD-004 RF-360, RF-361, RF-362, RF-363, RF-364, RF-365; PRD-002 RF-133; NFR-063, NFR-064
- Owner area: `core/provider/`, `service/providers/` and `service/providers/<name>/`, the provider operations and the job kinds in `service/`, the controllers, commands and the job arguments in `web/app/`, the provider cards of the Connections page
- Implemented by epic 107: section 13 (a chat turn on a provider) under ADR-0054 (accepted 2026-11-28, D-164), for OpenRouter, Anthropic and OpenAI; Google has no chat capability yet (section 13.5).

## Contents

1. Overview
2. Providers and connections
3. The model catalogue
4. Prices and the cost model (`core/provider`)
5. The text request
6. The job `text.generate`
7. Service operations and who may call them
8. Errors
9. Safety
10. Surfaces
11. Tests
12. Sign-in connections (epic 12)
13. A chat turn on a provider (ADR-0054, implemented)

## 1. Overview

A creator connects the AI services they already pay for with an API key, once, and every part of Stuarty can use them. This document specifies the provider layer, its first capability, text, and (epic 10) image and voice generation, and (epic 11) video generation. The sign-ins (epic 12) and the local agent (epic 14) add adapters and credential kinds to the same layer; none of them changes what is written here.

Four rules carry the design:

1. **A provider is reached only through a connection.** The kind of a connection (SDD-014 section 2) is the id of a provider. Every request goes through `connections.Manager.With`, so it passes the gate of `internal/outbound`: only the hosts of that connection, over https (or http on a loopback host, for the tests), and the key is read from the vault inside the closure and never leaves it. No adapter opens a socket.
2. **The price is shown before and recorded after.** A generation is a job of a kind that needs approval (SDD-015 section 5). Its estimate is computed in `core/provider` before the job exists, the ceilings of epic 05 can refuse it, and the real cost is recorded in the ledger when it ends.
3. **Nothing about a model is fixed in code.** The list of models is read from the provider at run time. A price is read from the catalogue of the provider when it publishes one, or from a table the person edits; a model with no price is refused, never estimated at zero.
4. **A provider answers with untrusted text.** The text a model wrote is untrusted (SDD-007 section 8); the error body of a provider is never shown.

What this document does not specify: no chat and no agent loop (one request, one answer, ADR-0037); no streaming (an adapter may offer it later behind the same interface, and the sign-in path of section 12 reads a stream only to join it into one answer); no editing of a video with a model, no extending or restyling of a clip, no avatar and no talking head (epic 11 leaves them out); no editing of an image with a model and no cloning of a voice from a recording of a person (epic 10 leaves both out). Transcription (`engine/transcribe`, SDD-011 section 10) keeps working as it is, with its own provider settings; moving it onto this layer is left for the epic that adds the transcription capability. The sign-in to a provider is section 12 (epic 12).

## 2. Providers and connections

```go
// service/providers

type Descriptor struct {
	ID              string   // the connection kind: lower-case letters, digits and dash, 2 to 32 characters
	Name            string   // shown to a person
	Capabilities    []string // "text", "image" and "voice" (epic 10) and "video" (epic 11)
	CredentialKinds []string // "api_key"; "oauth" for a provider with a sign-in (section 12)
	DefaultEndpoint string   // the base URL a new connection starts from
	DocsURL         string   // where the person finds the key; shown, never called
	MediaHosts      []string // epic 109: the hosts the documentation names for the files; a new connection lists them (section 2.5)
}

type Provider interface {
	Descriptor() Descriptor
	// Models reads the catalogue of the provider with the credential of one connection.
	Models(ctx context.Context, c connections.Credential) ([]Model, error)
}

type TextGenerator interface {
	Provider
	// Estimate is the number of input tokens the provider will count for the request, as an
	// upper bound that needs no network (it adds the framing of the provider to core/provider's count).
	Estimate(req provider.TextRequest) provider.TokenEstimate
	// GenerateText makes one request and returns the text and the usage. It does not stream.
	GenerateText(ctx context.Context, c connections.Credential, req provider.TextRequest) (TextResult, error)
}

type ImageGenerator interface { // epic 10
	Provider
	// ImageLimits are the sizes and the count the provider documents for a model; needs no network.
	ImageLimits(model string) provider.ImageLimits
	// GenerateImages makes one request and returns the files, fetched through the gated client when the
	// provider answers with a URL. No file is larger than maxBytes.
	GenerateImages(ctx context.Context, c connections.Credential, req provider.ImageRequest, maxBytes int64) (ImageResult, error)
}

type VoiceGenerator interface { // epic 10
	Provider
	VoiceLimits(model string) provider.VoiceLimits
	// Voices lists the voices of the provider; a provider with no endpoint for them says what its documentation lists.
	Voices(ctx context.Context, c connections.Credential) ([]Voice, error)
	GenerateVoice(ctx context.Context, c connections.Credential, req provider.VoiceRequest, maxBytes int64) (VoiceResult, error)
}

type VideoGenerator interface { // epic 11
	Provider
	// VideoLimits are the durations, the aspect ratios and the first frame the provider documents for a model; needs no network.
	VideoLimits(model string) provider.VideoLimits
	// Submit starts one generation and returns the task id of the provider. It is the only call that spends:
	// the caller stores the id before it polls. frame is the first frame, or nil.
	Submit(ctx context.Context, c connections.Credential, req provider.VideoRequest, frame *VideoFrame) (taskID string, err error)
	// Poll reads the state of a task: pending (with a progress when the provider says one), done, or failed
	// (with the error that explains it, such as a refusal, and Charged when the provider may have billed it).
	// It costs nothing and may be repeated.
	Poll(ctx context.Context, c connections.Credential, taskID string) (VideoStatus, error)
	// Fetch downloads the clip of a done task through the gated client. The file is no larger than maxBytes.
	Fetch(ctx context.Context, c connections.Credential, taskID string, maxBytes int64) (GeneratedFile, error)
	// Cancel asks the provider to stop a task and reports whether it confirmed that nothing will be charged.
	Cancel(ctx context.Context, c connections.Credential, taskID string) (confirmed bool, err error)
}
```

- **The registry** (`providers.Registry`) is built at start-up from the adapters: each adapter is registered by one line in the owner (`web/app/owner`). `Register` also registers the provider as the connector of its kind in `connections.Manager`, so a connection of kind `openai` can be created, listed and tested through the five operations of SDD-014. The connector's `Test` reads the model list (a harmless request) and reports the number of models in text the product wrote, or the kind of failure in a fixed sentence (section 8); it never forwards a body.
- **A provider is usable** when a connection of its kind exists and holds a credential. `ProviderList` says, for each provider, which connections it has.
- **A connection of a provider** has `kind` equal to the provider id, `endpoint` equal to the base URL (the descriptor's default, or another one for a server that speaks the same protocol), `hosts` defaulting to the host of the endpoint and `accepts` containing `text`. The credential is the API key (`api_key`, the only credential kind of this epic).
- **Adding a provider** is a new package `service/providers/<name>/` and one registration line. Nothing else lists the providers (`TestAddingAProviderNeedsOnePackageAndOneLine`).
- **Never** (RF-365, ADR-0036 item 3): an adapter that needs a subscription login a provider forbids, or a service with no official API. There is no Midjourney adapter and no adapter for a Claude.ai login; Anthropic is reached with an API key only.

### 2.1 The first adapters

Chosen in task 2 of the epic, proposed to the author for approval (the question is in the questions file of the author):

| Id | Provider | API | Models | Price in the catalogue |
| --- | --- | --- | --- | --- |
| `openai` | OpenAI | Chat Completions: `POST {endpoint}/chat/completions` with `Authorization: Bearer <key>`; request `model`, `messages`, `max_completion_tokens`, optional `temperature`; answer `choices[0].message.content`, `choices[0].finish_reason`, `usage.prompt_tokens`, `usage.completion_tokens` | `GET {endpoint}/models` | no |
| `anthropic` | Anthropic | Messages: `POST {endpoint}/messages` with `x-api-key: <key>` and `anthropic-version: 2023-06-01`; request `model`, `max_tokens`, optional `system`, `messages`, optional `temperature`; answer `content[]` blocks of type `text`, `stop_reason`, `usage.input_tokens`, `usage.output_tokens` | `GET {endpoint}/models?limit=1000` | no |

Neither catalogue publishes prices, so both use the table of section 4.2. The adapters use the standard library HTTP types and no vendor SDK. A provider that publishes prices (the catalogue of OpenRouter does) fills `Model.Price` and needs no entry in the table.

### 2.2 The providers of image and voice (epic 10)

Chosen with D-093 (the pair of providers is OpenAI and Anthropic) and the ones the epic asked the author to approve in its task 1. The adapter of OpenAI gains the two capabilities, in its own package, with no new registration line; Anthropic offers no image and no voice API, so its adapter stays a text provider and no capability is declared for it that it does not have.

| Capability | Endpoint of OpenAI | Request | Answer |
| --- | --- | --- | --- |
| `image` | `POST {endpoint}/images/generations` | `model`, `prompt`, `n`, `size`; no `response_format` (a model that needs one rejects it, and the adapter reads either answer) | `data[]` with `b64_json` or `url`, and `revised_prompt` for a model that rewrites the prompt |
| `voice` | `POST {endpoint}/audio/speech` | `model`, `input` (the text, at most 4,096 characters), `voice`, `response_format` (`mp3`, `wav`, `flac`, `opus` or `aac`) | the bytes of the audio |

- **Pricing.** Neither endpoint publishes a price, so both use the table of section 4.2, with a unit of its own (section 4.5). An image is paid per image and speech per million characters; the product knows no price.
- **Terms of use of the outputs.** Under the API terms of OpenAI the person who sends the request owns the output, as between the person and OpenAI, subject to the law and to the usage policies. The usage policies ask that a voice an API reads out be disclosed as AI-generated to the people who hear it, and forbid generating a voice or an image in the likeness of a real person without their consent. The product records provider and model in the origin of every file so a person can check the terms later, never treats the rights note as a licence (SDD-011 section 14.1), and shows the disclosure line in the Generate dialog of a voice. A person who connects another server that speaks the same protocol (the connection names its own base address) is bound by the terms of that service, which the product cannot read.
- **Voices.** OpenAI has no endpoint that lists voices; `Voices` returns the ones its documentation lists (alloy, ash, ballad, coral, echo, fable, nova, onyx, sage, shimmer, verse, marin, cedar), marked `source: documented`. A voice id the provider does not know is refused by the provider with `bad_request`. The voice cloning of a recording of a person is not offered.
- **A language** is accepted on a voice request and validated, and is not sent: the speech endpoint reads the language from the text. A provider that takes one sends it.
- **Models by capability.** The catalogue of OpenAI names models and nothing else, so the adapter gives each model a `capability` hint from its documented naming (`dall-e-*` and `gpt-image-*` for image, `tts-*` and `*-tts` for voice, the `gpt-*` and `o*` families for text; anything else has no hint). The hint only orders what a picker shows: a request names the model it wants and the provider is the judge.
- **A reference image** (an optional asset the model starts from) is not offered by `image.generate`: the endpoint takes none. An image sent to a model to be edited is the capability of section 2.4.

### 2.3 The provider of video (epic 11)

Neither provider of D-093 can serve: Anthropic has no video API, and the Videos API of OpenAI (the Sora 2 models) was shut down on 24 September 2026 with no replacement. The author chose (D-105) **Google through the Gemini API with the user's own API key** (ADR-0036: the user brings their own access, no central Stuarty service). The adapter is `service/providers/google/`, provider id `google`, capability `video`, credential kind `api_key`, default endpoint `https://generativelanguage.googleapis.com/v1beta`, key sent in the header `x-goog-api-key` and never in the query string.

**The model is not the one D-105 names.** D-105 said Veo 3.1. The documentation of the Gemini API (read on 2026-11-20) says that the Veo 3.1 preview models (`veo-3.1-generate-preview`, `veo-3.1-fast-generate-preview`, `veo-3.1-lite-generate-preview`) were shut down on 22 October 2026, that the Veo 3.0 and 2.0 models are deprecated, and that the replacement in the same API is `gemini-omni-1.2-flash`; the GA Veo models are on the Gemini Enterprise Agent Platform, which asks for a Google Cloud credential and not an API key, so it is another credential kind and another decision. The adapter therefore speaks to `gemini-omni-1.2-flash`, which the author confirmed (D-114, superseding the model of D-105); confirming the one assumption below with a real call is a manual action of the author once a key exists.

| Step | Request | What the adapter reads |
| --- | --- | --- |
| `Submit` | `POST {endpoint}/interactions` with `model`, `input` (the prompt as a string; with a first frame an array of an `image` part with `mime_type` and base64 `data` and then a `text` part), `response_format` (`type` `video`, `aspect_ratio`, `resolution` `720p`, `duration` as `"<n>s"`), `background: true`, `store: true` | `id`, the task id (it must match `provider.ValidTaskID`, or the answer is unreadable) |
| `Poll` | `GET {endpoint}/interactions/{id}` | `status`: `in_progress` is pending; `completed` and `incomplete` (the documentation calls it a completed interaction with incomplete results) are done, so `Fetch` takes the clip if there is one and the generation is paid for either way; `failed` and `cancelled` are failed (a refusal, `E_PROVIDER` with `details.kind` `refused`, when an entry of `errors[].code` names a safety, policy, filter or blocked reason) and marked charged, because the documentation of the Omni models does not say that a generation that ends with no clip is free (the page of Veo said so of Veo); anything else is unreadable |
| `Fetch` | `GET {endpoint}/interactions/{id}` | the `model_output` step, `content` of `type` `video`, `data` (base64 of an MP4); a finished interaction with no such clip is a refusal of the output |
| `Cancel` | `POST {endpoint}/interactions/{id}/cancel` | nothing: the documentation does not say that a cancelled generation is not charged, so the answer is never a confirmation and the cost already incurred stays the estimate (section 6.4) |
| `Models` | `GET {endpoint}/models?pageSize=1000` | `models[].name` (without the `models/` prefix), `displayName`, `inputTokenLimit`, `outputTokenLimit`; the models named `gemini-omni*` carry the capability hint `video` |

- **Limits** (documented for the Omni models, so `VideoLimits` says them): 3 to 15 whole seconds (default 10 in the API, 5 in the product, SDD-016 section 5.4), aspect ratios `16:9` and `9:16`, one image as the first frame. The product asks for 720p, the default, so the price of the table below is the one of that resolution.
- **Pricing.** The catalogue lists no price, so the price comes from the table of section 4.2 in the unit `second`. The official page <https://aistudio.google.com/docs/pricing.md> lists `gemini-omni-1.2-flash` at 12.00 US dollars per million output tokens, at 5,792 tokens per second of 720p video, about 0.07 US dollars per second (0.023 at 360p, 0.104 at 1080p, 0.209 at 4K). The product ships no price: the person enters the one they read there, and the estimate and the approval show it.
- **The outputs.** Every clip carries SynthID watermarking, the safety filters apply to the prompt and to the clip and vary by region, and a prompt that violates the usage policies is blocked (the page of the model). The terms of use of the Gemini API (<https://ai.google.dev/gemini-api/terms>) govern the outputs; the product records provider and model in the origin of the file so a person can check them later and never treats the rights note as a licence (SDD-011 section 14.1).
- **Retention.** An interaction is stored at the provider (55 days on the paid tier, 1 day on the free one, <https://aistudio.google.com/docs/background-execution.md>); `background` requires `store`. The clip is downloaded at the end and the product keeps its own copy.
- **Sources read for this section** (official, 2026-11-20): <https://aistudio.google.com/docs/omni>, <https://aistudio.google.com/docs/veo.md>, <https://aistudio.google.com/docs/deprecations>, <https://aistudio.google.com/docs/background-execution.md>, <https://aistudio.google.com/api-reference/interactions-api.md>, <https://aistudio.google.com/docs/pricing.md>.
- **What is assumed and not confirmed.** The documentation of the Omni model describes a synchronous request and does not say that `background` applies to it, although the Interactions API has the field, the read by id and the cancel for the other models. No key was used: the contract fixtures of the adapter are written from the documentation, not recorded from the service, and the first real call (one 3 second clip at 360p, a few cents) must confirm that `background: true` answers at once with an `id`. If it does not, the adapter changes, not the layer: the job already stores the task id before it polls, so a request that blocks until the clip is ready would be split in `Submit` (the id comes from the answer) without touching the job. The error body of the API is not forwarded: a failure is the kind of its HTTP status (section 8).

### 2.4 Editing an image with a model (epic 30)

Chosen with D-093 (OpenAI by API key) and confirmed against the reference of OpenAI for `POST /images/edits` (read on 2026-11-20): the endpoint takes `images` (1 to 16, each an `image_url` that is a URL or a base64 data URL of at most 20,971,520 characters), a `prompt`, a `model`, `background` (`transparent`, `opaque` or `auto`; `transparent` needs the output format `png` or `webp`), `output_format` (`png` by default), `size` (`auto`, `1024x1024`, `1536x1024`, `1024x1536`, or a custom size for the newest family), `n` (1 to 10) and `quality`, and answers `data[]` with `b64_json`, and `size` and `background`. **OpenAI has no operation named "remove background"**: removing a background is the edit of the picture with a prompt that asks for it and `background: transparent`, and the provider is the judge of how well it does it. No new provider and no new dependency is needed, so the epic is not stopped.

A new capability, `image_edit`, is declared by a provider that implements `providers.ImageEditor`:

```go
type ImageEditor interface {
	Provider
	// EditLimits are what the provider documents for a model: the operations it can do, the sizes it makes and
	// the largest source file it takes. It needs no network.
	EditLimits(model string) provider.EditLimits
	// RemoveBackground sends one image and returns the same picture with a transparent background. The file
	// that comes back is no larger than maxBytes.
	RemoveBackground(ctx context.Context, c connections.Credential, req provider.EditRequest,
		src providers.SourceImage, maxBytes int64) (providers.ImageResult, error)
}
```

- `provider.EditRequest` is `Model`, `Operation` (`remove_background`, the one operation of this epic; `EditLimits.Operations` lists the operations a model can do, so a provider can declare more later with no change of the job) and `Size` (`<width>x<height>`, empty for the provider's own choice). `providers.SourceImage` is the bytes and the format (`png`, `jpeg` or `webp`, by `provider.CheckImage`) of the picture to edit.
- The estimate needs no method on the adapter: it is `EstimateImage` of one image at the price per image the person set for the model (section 4.5), with the same table, `E_PRICE_UNKNOWN` and ceilings as `image.generate`. The price per token that OpenAI states for an edit is not used, for the reasons of section 4.5.
- Wire of OpenAI: `POST {endpoint}/images/edits` with a JSON body of `model`, `prompt` (written by the adapter: keep the subject exactly as it is and remove the background), `images` (one `image_url`, the base64 data URL of the source), `background` `transparent`, `output_format` `png`, `n` 1 and `size` when the model documents sizes. The answer is read as that of section 2.2: `b64_json`, or a `url` fetched with the gated client only.
- A connection that removes a background must accept `image` (SDD-014 section 2), because the picture leaves the machine: a connection that accepts text only is refused with `E_VALIDATION` on `connection_id`. Generating into a document sends a prompt only, so it needs the capability `image` and `accepts` `text`, as `image.generate` does. A connection made by a sign-in (section 12) is refused for both operations with `E_VALIDATION` on `connection_id` and the hint to connect with an API key: a sign-in grants text only, so its token never carries a picture or reaches the image endpoints (section 12.2).
- **Terms.** The usage policies of section 2.2 apply to the output and also to the input: the person must have the right to send the picture. The dialog and the approval summary say that the image will be sent to the provider, and to which one (section 6.5).

**Retouching (epic 114, author decision D-160).** The same capability does four more operations of `provider.EditOperations`, and a model lists in `EditLimits.Operations` the ones it can do: `inpaint_fill` (replace a region the person painted with what a prompt describes), `magic_eraser` (remove what is painted and fill it with what is around it), `outpaint_expand` (extend the picture past its borders and fill the new area) and `upscale` (the same picture with more pixels). An adapter that does them implements a second interface, `providers.ImageRetoucher`, which embeds `ImageEditor`, so an adapter that only removes backgrounds is unchanged:

```go
type ImageRetoucher interface {
	ImageEditor
	// Retouch sends one picture and, for the operations that have a region, a mask of the same size: a PNG whose
	// fully transparent pixels are the region to change. The file that comes back is no larger than maxBytes.
	Retouch(ctx context.Context, c connections.Credential, req provider.EditRequest,
		src providers.SourceImage, mask *providers.SourceImage, maxBytes int64) (providers.ImageResult, error)
}
```

- The mask is made by the service from the strokes the person or the agent gave (the `strokes` of SDD-021 section 3.3, in the box of the layer), drawn by the one renderer (SDD-013 section 4.2.1, kind 3) at the size of the source and turned into the alpha of a PNG (`255 - coverage`). The prompt, when the operation takes one, is the person's; for `magic_eraser` and `upscale` the adapter writes it, as for `remove_background`.
- Wire of OpenAI: the same `POST {endpoint}/images/edits` as `remove_background`, with `mask` (`{image_url}`, a PNG data URL) for `inpaint_fill`, `magic_eraser` and `outpaint_expand`, the prompt of the person or of the adapter, `background` `auto` and the documented `size` nearest to the source (`ClosestSize`); for `upscale` the documented size nearest to the proportions of the source among those with the most pixels (a portrait picture asks for the portrait size), with the prompt that asks for the same picture, sharper, with nothing added. The provider is the judge of how well it does each; an operation that is not in the list of the model is `E_VALIDATION` on `operation`.
- The estimate is one image at the price per image of the model, as for `remove_background`, and every operation goes through the approval and the ceilings (SDD-015 section 5). A picture and a mask leave the machine, and the summary says so (section 6.5).

### 2.5 The native providers of image, video and voice (epic 109, author decision D-160)

Nine more adapters, each in its own package and registered by one line in the owner: `higgsfield`, `fal`, `replicate`, `runway`, `luma`, `bfl` (Black Forest Labs, FLUX), `ideogram`, `recraft` and `elevenlabs`. All of them use the standard library through the gated client of a connection (section 2, rule 1), a key in the vault (the credential kind is `api_key`), and the interfaces of section 2 as they are; none needs a vendor SDK or a new dependency. **Kling is not among them** (see "Left out" below). The facts below were read from the official documentation of each provider on **2026-11-28**; where it differs from the research note of the epic, the documentation won and the epic was corrected in the same change. The review read them again on **2026-11-29**, except Replicate's Kling model page, Luma's deletion page, the Ideogram v1 page that names the host, Recraft's usage page, Higgsfield's upload page, the prices and the terms.

**The rules every adapter follows** (each has a test per adapter):

1. **Every request goes through `connections.Manager.With`.** The adapter never builds a client. The key is in one header (the one the table names), never in a URL, a query, an error, a log, a job input or a result; an error is built from the status and a safe short code (section 9).
2. **The server decides the hosts.** The address of a status, a result, a poll or a cancel that an answer names is untrusted text and is never followed: the adapter builds those addresses from the endpoint of the connection and the task id (which `provider.ValidTaskID` checks, and which is path-escaped). The one exception is Black Forest Labs, whose documentation says the `polling_url` of the answer must be used: it is used only when it is `https` (`http` on a loopback host, for the tests alone), has no user information, its path is under `/v1/` with no dot segment and nothing escaped, and its host is the host of the endpoint of the connection or one of the two regional hosts its documentation names, and the key is sent to no other host. A model id typed by a person that becomes a path (Higgsfield, fal.ai) must be segments of letters, digits and `. _ -` with no empty or dot segment (`wire.ModelPath`); at Higgsfield, where it is the whole path, its first segment may not be one of the other endpoints of the API (`requests`, `estimate`, `files`, `webhooks`).
3. **A generated file is fetched by `wire.Media`**: the address must be `https` (`http` on a loopback host, tests only), must name a host the connection lists (any other is `E_CONNECTION_DESTINATION` before a request is built, and the gate would refuse it too; at dial time the gate also refuses a link-local or metadata address whatever the list says, and reaches a loopback or private one only when a person listed its host: SDD-014 section 6), is fetched **with no header of the adapter, so no key**, follows **no redirect** (the client of a connection returns the 3xx, which is an error), is read to the limit of the job (`STUARTY_MAX_IMPORT_BYTES` through `maxBytes`; the product has no separate media limit) and must answer with the content type of the kind of file (`image/`, `video/`, `audio/`) or `application/octet-stream`; the bytes are then checked by signature (section 5.3). A response of another type is `E_PROVIDER` `unreadable`, and a 401 or a 403 (an expired link, since no key is sent) is `unavailable`, not a refused key.
4. **The hosts of the files.** A new connection lists the host of its endpoint and the `media_hosts` of the descriptor, which are the hosts the documentation of the provider names for its files: `ConnectionCreate` adds them on every surface when the request leaves `hosts` out, and takes a list, even an empty one, as it is. A provider whose documentation names none (Higgsfield, Runway, Luma, Ideogram's v2 pages, Recraft) or names a pattern (`delivery.*.bfl.ai`, `*.replicate.delivery`) leaves the exact host to the person (author decision D-166: exact hosts, no wildcard, none learned from an answer). The first result that names a host the connection does not list fails with `E_CONNECTION_DESTINATION`, nothing is stored and the cost is recorded (rule 6). The error names the host in its message and in `details` (`reason` `media_host` and `host`), only when it is a plain DNS name that repeats no part of the key. The person checks that it belongs to the provider and adds it in the form of the card. The hosts of a connection that exists cannot be changed (SDD-014 has no operation for it), so the person connects again, with the key and that host, and removes the old connection; that first file is lost. An operation that changes the hosts of a connection is a question for the author. Recraft is asked for `b64_json` and needs none.
5. **No double charge.** Video follows section 6.4: the task id is stored before the first poll and a restart resumes at `Poll`. Every `Submit` is the one call that spends; it is never retried by an adapter. Higgsfield is also sent an `Idempotency-Key` (one random key per submission, so a request the network repeats is the same request); fal.ai, Replicate, Runway and Luma document none (Luma says a 500 on submission must not be resubmitted, and the adapter does not). **An image of an asynchronous provider is resumable** (epic 119, section 6.7): Higgsfield, fal.ai, Replicate, Luma and Black Forest Labs implement `ImageTaskGenerator`, so the job submits once, saves the task before the first poll, and a restart resumes at the poll, as a video does. A provider that answers in the same request (OpenAI, Ideogram, Recraft) has no task to resume and keeps `GenerateImages`: a restart runs its job from the start, which sends the request again (an OpenAI request cut by a crash is charged too), and a person who cares about that window uses a provider of the first kind. The wait lasts at most 10 minutes from the submission, and then it is a `timeout`; since the task is paid for, a read that fails for a reason that may pass (a rate limit, an unavailable provider, a timeout) is tried again, and the fifth in a row ends it.
6. **Cost.** A request that the provider accepted and that ends with no file (a failed task, a refusal, a cancelled job, a timeout, a file that cannot be fetched) was or may have been charged, unless the provider says it is free: the adapter says how many images in `ImageResult.Billed`, also next to an error, and `image.generate` and `image.edit` record them at the price the person saw. A request refused at the start costs nothing. The price is never built in: it comes from the table of the person (section 4.2). Higgsfield, fal.ai, Replicate, Runway, Luma, Black Forest Labs, Ideogram, Recraft and ElevenLabs publish no price in a catalogue the adapter reads, and the prices some of them publish in documentation are in credits whose value depends on the account (Luma, Runway, Black Forest Labs) or on the compute used (Replicate), so none is shipped: a model with no price is refused with `E_PRICE_UNKNOWN`. `Estimate` never calls the provider (Higgsfield documents `POST /estimate/{model}` and Ideogram a `dry_run`; both would be an outbound call in `Prepare`, which section 6.1 forbids, so the person reads the price there and enters it). Approval, ceilings and the ledger are those of sections 4.4 and 6: nothing is submitted before a person approves or a rule the person wrote covers it, and an agent cannot approve its own request (SDD-015).
7. **Text from a provider is untrusted**: the revised prompt, a model name, a voice name, an error. The error body is never forwarded.

| Id | Capabilities | Default endpoint | Key header | Models | Media hosts of a new connection |
| --- | --- | --- | --- | --- | --- |
| `higgsfield` | image, video | `https://api.higgsfield.ai` | `Authorization: Key <key id>:<key secret>` (the credential is that pair) | documented list, no endpoint: `higgsfield-ai/soul/v2/standard` (image), `kling-video/v3.0/pro/text-to-video` (video); any other path the person types | none documented |
| `fal` | image, video | `https://queue.fal.run` | `Authorization: Key <key>` | documented list: `fal-ai/flux/schnell` (image), `fal-ai/kling-video/v2.5-turbo/pro/text-to-video` (video); any other app id the person types | `v3.fal.media`, `fal.media` |
| `replicate` | image, video | `https://api.replicate.com/v1` | `Authorization: Bearer <token>` | documented list: `black-forest-labs/flux-schnell` (image), `kwaivgi/kling-v2.5-turbo-pro` (video); any other `owner/name` the person types | `replicate.delivery` |
| `runway` | video | `https://api.dev.runwayml.com` | `Authorization: Bearer <key>`, `X-Runway-Version: 2024-11-06` | `gen4.5` | none documented |
| `luma` | image, video | `https://agents.lumalabs.ai` | `Authorization: Bearer <key>` | `uni-1`, `uni-1-max` (image), `ray-3.2` (video) | none documented (presigned storage links) |
| `bfl` | image | `https://api.bfl.ai` | `x-key: <key>` | `flux-2-pro`, `flux-2-max`, `flux-2-klein-4b`, `flux-pro-1.1` | `api.eu.bfl.ai`, `api.us.bfl.ai` (the regional API hosts a `polling_url` may name); the `delivery.*.bfl.ai` hosts of the files are a pattern, so the person lists the exact one |
| `ideogram` | image | `https://api.ideogram.ai` | `Api-Key: <key>` | `ideogram-4-5` | `ideogram.ai` |
| `recraft` | image | `https://external.api.recraft.ai/v1` | `Authorization: Bearer <key>` | `recraftv4_1`, `recraftv3` (raster only) | none needed: `b64_json` is requested |
| `elevenlabs` | voice | `https://api.elevenlabs.io` | `xi-api-key: <key>` | `GET /v1/models`; voices `GET /v2/voices` | none: the audio is the body of the answer |

**Per provider** (what the adapter sends and reads; every address is relative to the endpoint):

- **Higgsfield** (<https://docs.higgsfield.ai/docs/concepts/requests.md>, `/docs/api-reference/headers.md`, `/docs/concepts/billing-and-retention.md`, `/docs/models/soul-2/generate.md`, `/docs/models/kling-3/pro-text-to-video.md`, `/docs/concepts/file-uploads.md`). The epic said `Authorization: Bearer hf_api_...`: the documentation says `Authorization: Key <key id>:<key secret>`. `POST /{model path}` answers `request_id` (the task id); `GET /requests/{id}/status` answers `status` `queued`, `in_progress`, `completed` (an `images[].url` or a `video.url`), `failed`, `nsfw` (a refusal) or `canceled`; `POST /requests/{id}/cancel` answers 202 while the request is queued (refunded) and 400 once it started (no confirmation, no error). `failed` and `nsfw` are not charged (the billing page). SOUL v2 takes `prompt`, `aspect_ratio` (the ratio of the size: 1:1, 16:9, 9:16, 4:3, 3:4, 3:2, 2:3) and `batch_size` (1); the Kling 3.0 Pro video takes `prompt`, `duration` (3 to 15) and `aspect_ratio` (16:9, 9:16, 1:1). **No first frame**: the image-to-video endpoints take the public URL of an image, and the product uploads nothing to a public address. Not confirmed: the host of the files (the pages show `cdn.example.com`), the price (the page sends the person to `POST /estimate/{model}`), and whether other models take `duration` and `aspect_ratio`. The epic named `higgsfield-ai/soul/v2`; the documented path is `higgsfield-ai/soul/v2/standard`.
- **fal.ai** (<https://fal.ai/docs/model-apis/model-endpoints/queue>, the pages of `fal-ai/flux/schnell` and `fal-ai/kling-video/v2.5-turbo/pro/text-to-video`). `POST {queue}/{model}` answers `request_id`; the task id is `<request_id>:<owner>/<app>` because the documentation says status, result and cancel use **the owner and the app only** (`/fal-ai/kling-video/requests/{id}/status`: with the whole model path they answer 405). `GET .../status` answers `IN_QUEUE`, `IN_PROGRESS` or `COMPLETED`, with `error` and `error_type` only when the request failed (a failure, and its text is never shown); `GET .../requests/{id}` answers the result (`images[].url`, `video.url`), or the error of the model as `detail[].type`, where `content_policy_violation` (a 422) is a refusal; `PUT .../cancel` answers 200 `OK` (removed from the queue: confirmed), 202 `CANCELLATION_REQUESTED` (it may still complete: not confirmed), 400 `ALREADY_COMPLETED` or 404. The synchronous `fal.run` endpoint the epic named is not documented on the pages read, so images also use the queue. FLUX schnell takes `prompt`, `image_size` (`{width, height}`) and `num_images` (the product asks for 1); Kling 2.5 Turbo Pro takes `prompt`, `duration` (`"5"` or `"10"`, a string) and `aspect_ratio`. The epic called the catalogue live: no catalogue endpoint was confirmed, so the list is the documented one. No first frame (a separate image-to-video app that takes an `image_url`). Only a failure that answers a 5xx is said to be free (`/docs/documentation/model-apis/inference/reliability`), and a status does not say which one it was, so a failed request is marked charged.
- **Replicate** (<https://replicate.com/docs/reference/http>, `/docs/topics/predictions/lifecycle`, the schema pages `black-forest-labs/flux-schnell` and `kwaivgi/kling-v2.5-turbo-pro`). `POST /models/{owner}/{name}/predictions` with `{"input": {...}}` answers `id`; `GET /predictions/{id}` answers `status` `starting`, `processing` (pending), `succeeded`, `failed`, `canceled` or `aborted`, and `output` (a URI, or a list of them); `POST /predictions/{id}/cancel`. The documentation says a canceled prediction **is billed for the time it ran** (so `Cancel` never confirms and the estimate stays) and that an `aborted` one, which never ran, is not; it does not say whether a failed one is billed (marked charged); it documents no idempotency key. FLUX schnell takes `prompt`, `aspect_ratio` (the ratio of the size) and `num_outputs` (1); Kling 2.5 Turbo Pro takes `prompt`, `duration` (5 or 10) and `aspect_ratio`. Files are served by `replicate.delivery` **and its subdomains**: the person lists the exact subdomain a result names. The page also says that a file is requested with the `Authorization` header; the adapter sends none, because the key never goes to a media host (rule 3), so the first real call must confirm that a file is served without it. No first frame. The epic called the catalogue dynamic: the model list reads no listing (its shape was not confirmed), so it is the documented one.
- **Runway** (<https://docs.dev.runwayml.com/api/>, `/guides/pricing`). Video only: `POST /v1/text_to_video` with `model` `gen4.5`, `promptText`, `ratio` (`1280:720` for 16:9, `720:1280` for 9:16) and `duration` (2 to 10) answers the task `id`; `GET /v1/tasks/{id}` answers `PENDING`, `THROTTLED` or `RUNNING` (pending), `SUCCEEDED` (`output`, a list of URLs that expire in 24 to 48 hours; the example of `/assets/outputs` shows `dnznrvs05pmza.cloudfront.net`, which the page does not promise, so it is not listed), `FAILED` or `CANCELLED`. A task that ended says its `cost.credits`, and "fully refunded tasks report 0", so a failed or canceled one is free only when that is 0 (a `SAFETY.INPUT.*` failure and a task canceled while running are charged). A `failureCode` that starts with `SAFETY.` or `INPUT_PREPROCESSING.SAFETY.` is a refusal (`/errors/task-failures`). `promptText` holds at most 1000 UTF-16 code units. `DELETE /v1/tasks/{id}` cancels a pending, throttled or running task, and the page says that neither a refund nor a successful cancellation guarantees that the generation stops, so it is no confirmation. The epic's `/v1` base is the prefix of each path, not of the endpoint. The text-to-image shapes (`gen4_image`, which needs reference images for `gen4_image_turbo`) and the first frame (`promptImage`, whose accepted forms for a local file were not confirmed) are **left out**. One credit costs 0.01 US dollars and `gen4.5` 12 credits a second on the pricing page, which the person reads and enters.
- **Luma** (<https://docs.agents.lumalabs.ai/guides/>, `/guides/videos/generation/`, `/guides/images/generation/`, `/guides/pricing/`, `/guides/error-handling/`, `/guides/generation-deletion/`). **The Dream Machine API of the epic (`api.lumalabs.ai/dream-machine/v1`) is not the current one**: its documentation sends the reader to the Luma Agents API, which this adapter speaks. `POST /v1/generations` (201) with `model`, `type` (`video` or `image`), `prompt`, `aspect_ratio` and, for video, `video: {resolution: "720p", duration: "5s" | "10s", start_frame: {data, media_type}}` answers `id`; `GET /v1/generations/{id}` answers `state` `queued`, `processing`, `completed` (`output[].url`, a presigned link valid for one hour) or `failed` (`failure_code`: `content_moderated` is a refusal and is refunded, `generation_failed` and `output_not_found` are refunded, and `budget_exhausted` may be partly charged, so only that and an unknown code are marked charged). **A generation cannot be cancelled** (a delete of a running one is a 409), so `Cancel` makes no request and never confirms. Video: 5 or 10 seconds (10 takes no first frame), aspect ratios 9:16, 3:4, 1:1, 4:3 and 16:9; a length of 6 to 9 is refused before anything is sent. Image: `uni-1` and `uni-1-max`, aspect ratios 1:1, 16:9, 9:16, 3:2 and 2:3 of the nine documented, `output_format` `png`, one image. A credit has no fixed dollar value (it depends on the plan), so the person enters the price. The files are presigned storage links with no documented host.
- **Black Forest Labs** (<https://docs.bfl.ai/quick_start/generating_images> and the official OpenAPI document <https://api.bfl.ai/openapi.json>, both read on the date). `POST /v1/{model}` with `prompt`, `width`, `height` and `output_format` `png` answers `id` and `polling_url`; the poll is a `GET` of that URL (rule 2) with the key, and answers `status` `Pending`, `Reasoning`, `Generating` (pending), `Ready` (`result.sample`, a signed link valid for 10 minutes), `Request Moderated` or `Content Moderated` (a refusal), `Error`, `Failed` (only in the guide), `Task not found` and `No Card Generated` (failures). No page read says that a task with no file is free, so it is marked charged. FLUX1.1 [pro] takes only multiples of 32 from 256 to 1440, so its wide sizes are 1344x768 and 768x1344, not 1280x720. A submission answers 402 with no credits and 429 above 24 active tasks. Retouching with `flux-pro-1.0-fill`, `flux-pro-1.0-expand` and `flux-tools/erase-v1` exists, and **is left out**: the semantics of the mask of each (the documentation of the fill says the mask may be the alpha channel or a separate image) were not confirmed against the one of `ImageRetoucher`.
- **Ideogram** (<https://developer.ideogram.ai/v2/api-reference/images/generate.md> and `/generate/ideogram-4-5.md`). The v1 endpoint the epic named (`/generate`, JSON) is legacy: the documentation sends the reader to `POST /v2/image/generate/{model}`, a `multipart/form-data` request with `prompt`, `num_images` (1 to 8) and `size` (`1024x1024`, `2048x2048` and `1440x2880` are the presets it shows), which waits for the images and answers `data[].url` (and `is_image_safe`, false with an empty `url`: an image that did not arrive, marked charged). A 422 is a prompt that did not pass the safety checks: a refusal. Only the images asked for are fetched, whatever the answer lists (Recraft too). The links expire in 24 hours. The `ideogram.ai` host comes from the legacy page; the v2 pages name none. A price is by tier of pixels (1K or 2K) and the person enters it. The edit with a mask is left out (the sentence of the mask polarity, black marks the area to edit, is documented but retouching is not offered).
- **Recraft** (<https://www.recraft.ai/docs/api-reference/endpoints>, `/appendix`, `/usage`). `POST /images/generations` with `prompt`, `model`, `size`, `n` (1 to 6), `response_format` `b64_json` and `image_format` `png` answers `data[].b64_json`. The sizes of `recraftv4_1` and `recraftv3` are the lists of the appendix. **Vector output (SVG) is not offered** (author decision D-166): ingesting an SVG safely would need a sanitiser the product does not have, and no library is added for it. A raster is requested and a `_vector` model is refused before a request.
- **ElevenLabs** (<https://elevenlabs.io/docs/api-reference/text-to-speech/convert>, `/voices/search`). `POST /v1/text-to-speech/{voice_id}?output_format=...` with `text` and `model_id` answers the bytes of the audio; `GET /v2/voices?page_size=100` answers `voices[]` (`voice_id`, `name`, `verified_languages`) with `has_more` and `next_page_token` (at most five pages are read); `GET /v1/models` lists the models. Formats: `mp3` is `mp3_44100_128` and `wav` is `wav_24000`; PCM and WAV at 44.1 kHz need a higher plan, and the `opus` the product knows (an Ogg page) is not what `opus_48000_*` is documented to be, so only those two formats are offered. `language_code` is not sent (it is not supported by `eleven_multilingual_v2`). The longest text of a model is only in the live list (`maximum_text_length_per_request` of `GET /v1/models`), which is not read for it (section 5.6), so the default of section 5.2 applies; the provider is the judge. A voice is the voice of a person only with that person's consent, and a clone is not offered (section 2.2). The audio is paid by the character, unit `mchar`.

**Left out, and why.**

- **Kling AI.** The documentation of the Kling open platform (`app.klingai.com/global/dev/document-api`, now `kling.ai/document-api`) is a page drawn in the browser and answered, to every reader that does not run its scripts, with a title and nothing else, so no endpoint, header, model, limit, status or host could be confirmed on 2026-11-28; its key is also a pair signed into a token for each request, which is not the credential of this layer. No adapter is written and none is guessed: it stays out until the author brings the documentation and decides how the pair of keys is kept (author decision D-166).
- **The retouching operations of Black Forest Labs and Ideogram**, the **first frame** of every provider above but Luma, **image generation by Runway** and **SVG by Recraft**, for the reasons given.
- **A check of the key without a spend** for Higgsfield, fal.ai, Replicate, Runway, Luma and Ideogram, for which no harmless authenticated read was confirmed: their `Models` is a documented list and makes no request, so `ConnectionTest` answers `ok` with the status 0 and a message that says the key was not checked, the pages say the same, and the first generation checks it. Black Forest Labs (`GET /v1/credits`), Recraft (`GET /users/me`) and ElevenLabs (`GET /v1/models`) read an endpoint, so their test does check the key.

**Terms.** Each service has its own terms for the files it makes; the product records `provider` and `model` in the origin and treats nothing as a licence (SDD-011 section 14.1). The pages read do not forbid use through the API with the person's own key; the terms of Higgsfield, Luma and Ideogram were not read in full and are the person's to read before commercial use. A voice that reads out a text is to be disclosed as AI-generated where the provider asks (section 2.2). No file is taken from a service with no official API (RF-365), and Midjourney remains excluded.

**Nothing here was run against a real service.** The fixtures of the contract tests are written by hand from the formats above and labelled so in each test file; the first real call of each provider (a cheap one) is the manual check of the author and confirms the assumptions listed per provider.

## 3. The model catalogue

```go
type Model struct {
	ID            string          // 1 to 200 characters of [A-Za-z0-9._:/@+-], first one a letter or a digit
	Name          string          // a display name; untrusted text, cleaned and cut to 80 characters
	ContextTokens int             // the largest input plus output, 0 when the provider does not say
	OutputTokens  int             // the largest output, 0 when the provider does not say
	Price         *provider.Price // set when the catalogue publishes a price
	Capability    string          // epic 10: "text", "image", "voice", "video" or empty; a hint from the adapter, never a rule
}
```

- The catalogue is read from the provider with `Models` on every `ProviderModels` call that has no fresh copy. A copy is kept in memory per connection for 10 minutes (`CatalogueTTL`); `refresh: true` asks for a new read. A copy is never served for a connection that no longer exists: the connection is checked first. Nothing is written to disk.
- A model whose id does not match the pattern above is dropped, so an id can be used in a command line and in a prompt without carrying text. At most 2,000 models are kept, sorted by id.
- **The estimate of a job never calls the provider** (SDD-015 section 5: `Prepare` makes no outbound call). It uses the copy in memory when there is one (limits and a published price) and otherwise the table of section 4.2 alone.

## 4. Prices and the cost model (`core/provider`)

All of it is pure: no I/O, no clock, no network.

### 4.1 Money and tokens

A price is `provider.Price{Currency, InputMicrosPerMTok, OutputMicrosPerMTok}`: the cost, in millionths of the currency unit, of one million input tokens and of one million output tokens. `Currency` is three upper-case letters. Both amounts are non-negative and at most 10^12 (a million units per million tokens).

- `TextCost(usage, price)` is `ceil(input_tokens * InputMicrosPerMTok / 10^6) + ceil(output_tokens * OutputMicrosPerMTok / 10^6)`: each side is rounded up, so a cost is never rounded to nothing. It uses 128-bit-safe integer arithmetic (`math/bits`), so an absurd token count cannot overflow into a small number.
- `EstimateText(req, price, framing)` is the upper bound of a request: the input tokens are `ceil(bytes(system) + bytes(prompt)) / 3` plus `framing` (the adapter's constant for the message framing), and the output tokens are `req.MaxTokens`, the most the provider may produce. The estimate is a bound, not a promise: tokenizers differ, and the ledger records the real cost, which may be above the estimate by the error of the input count (SDD-015 section 6). Three bytes per token is deliberately pessimistic for English and about right for Chinese and Japanese.

### 4.2 Where a price comes from

In this order, per provider and model:

1. **The table the person edits.** `<workspace>/providers/prices.json` (section 4.3). An entry is the person's word: it wins over the catalogue.
2. **The catalogue of the provider**, from the copy in memory (section 3), when the provider publishes a price.
3. **None.** The request is refused with `E_PRICE_UNKNOWN` (section 8), whose hint says which model has no price and how to set one. No price is built into the code, and a missing price is never taken as zero, because a zero estimate would pass every ceiling.

`ProviderModels` shows, for each model, the price that would be used and where it comes from (`price_source`: `user`, `catalogue` or `none`).

### 4.3 The price table

One file, `<workspace>/providers/prices.json`, mode 0600, written through a temporary file and a rename:

```json
{
  "format": "stuarty-prices",
  "version": 1,
  "prices": [
    { "provider": "openai", "model": "a-model-id", "currency": "USD",
      "input_micros_per_mtok": 2500000, "output_micros_per_mtok": 10000000 }
  ]
}
```

At most 500 entries, one per provider and model: a file edited by hand with two entries for one model is refused as a whole, like any entry that does not pass the rules, since the estimate would otherwise use whichever came first. The file has no secret. A person sets or removes an entry with `ProviderPriceSet` (section 7): because a lower price lowers every estimate, it is an operation of a privileged browser session, like the ceilings of SDD-015 section 4, so an agent cannot talk its way under a ceiling by editing a price.

### 4.4 Ceilings and approval

The estimate goes to `core/approval` `Decide` as the `Cost` of the action (kind `text.generate`, the connection, the project), so the workspace and project ceilings of epic 05 apply as they do to every costly action: a request above a ceiling is refused with `E_COST_CEILING` and nothing is written; any other request waits for a person unless a rule the person wrote covers it (a rule needs a per-item limit to approve a costly action). This epic adds no rule of its own to the decision.

### 4.5 Prices of an image and of speech (epic 10)

A price has a `unit`. The default (empty) is the price of tokens of sections 4.1 and 4.3, and an old table has no other. Three units are added (the third by epic 11); an entry of any has `input_micros_per_mtok` and `output_micros_per_mtok` at zero and sets `unit_micros`:

| `unit` | `unit_micros` is | Used by |
| --- | --- | --- |
| `image` | the cost of one image | `image.generate` and `image.edit` (epic 30: the edit of one picture, or the one image generated into a document) |
| `mchar` | the cost of a million characters of the text of a speech | `voice.generate` |
| `second` | the cost of one second of video | `video.generate` |

```json
{ "provider": "openai", "model": "an-image-model", "currency": "USD", "unit": "image", "unit_micros": 40000 }
```

- `ImageCost(count, price)` is `count * unit_micros`; `VoiceCost(characters, price)` is `ceil(characters * unit_micros / 10^6)`, in 128-bit arithmetic as `TextCost` is, so a speech of one character at a nonzero price is never rounded to nothing (`ImageCost` saturates at the largest int64). `VideoCost(seconds, price)` is `seconds * unit_micros`, saturating the same way. A price whose unit does not fit the capability of the job (a token price for an image) is the same as none: the request is refused with `E_PRICE_UNKNOWN`, whose hint says which unit is wanted.
- The rules of sections 4.2 to 4.4 apply unchanged: the table of the person wins over a catalogue, a missing price is never zero, only a privileged browser session sets a price, and the estimate goes to `Decide` as the `Cost` of the action.
- An estimate of an image is exact for the images the provider returns, and an upper bound when the provider returns fewer (a partial batch costs what arrived, section 6.2). The estimate of speech counts the characters of the text, so it is exact for a provider that bills by character; a provider that bills by the second of audio is priced by the person in the table at the rate the person finds fair, since the real cost is recorded from the price the person saw (section 6.1).

## 5. The text request

```go
type TextRequest struct {
	Model       string   // required
	System      string   // optional instructions
	Prompt      string   // required
	MaxTokens   int      // the most the provider may produce; default 1024
	Temperature *float64 // optional, 0 to 2
}
```

`ValidateText(req, limits)` checks, with `E_VALIDATION` and the path of the member:

| Member | Rule |
| --- | --- |
| `model` | the pattern of section 3 |
| `prompt` | 1 to 100,000 characters of valid UTF-8, no NUL |
| `system` | at most 20,000 characters of valid UTF-8, no NUL |
| `max_tokens` | 1 to 32,768, and not above `OutputTokens` of the model when the catalogue copy says |
| `temperature` | 0 to 2 |
| the whole | the estimated input plus `max_tokens` not above `ContextTokens` of the model when the catalogue copy says |

The prompt and the system text are text a person or an agent wrote, and may hold untrusted text (a transcript, a note): they are sent as they are to the provider the user chose and to no other destination, and they are never put in a log. What is shown to a person is in section 6.

### 5.1 The image request (epic 10)

```go
type ImageRequest struct {
	Model  string // required
	Prompt string // required
	Size   string // "<width>x<height>"; default "1024x1024"
	Count  int    // images wanted; default 1
}
```

`ValidateImage(req, limits)` checks, with `E_VALIDATION` and the path of the member: `model` (the pattern of section 3); `prompt` (1 to 4,000 characters of valid UTF-8, no NUL); `size` (two whole numbers from 64 to 4,096 joined by `x`, and one of `limits.Sizes` when the provider documents the sizes of the model); `count` (1 to 10, and not above `limits.MaxCount` when documented). `ImageLimits` (`Sizes`, `MaxCount`) is what the adapter documents for the model; zero means not documented. Limits are read with no network, so `Prepare` stays free of outbound calls.

### 5.2 The voice request (epic 10)

```go
type VoiceRequest struct {
	Model    string // required
	Text     string // required: what is read out
	Voice    string // required: a voice id of the provider
	Language string // optional: a BCP 47 tag such as pt-BR
	Format   string // mp3 (the default), wav, flac, opus or aac
}
```

`ValidateVoice(req, limits)` checks: `model` as above; `text` (1 to `limits.MaxChars` characters, 4,096 when the provider documents none, valid UTF-8, no NUL); `voice` (1 to 100 characters of letters, digits and `. _ : / @ + -`, the first a letter or a digit); `language` (empty, or a tag of letters, digits and dashes starting with two or three letters, at most 35 characters); `format` (one of the five, and one of `limits.Formats` when documented).

### 5.3 What a result must be (epic 10)

A file a provider returns is checked before it becomes an asset, by `provider.CheckImage` and `provider.CheckAudio` (pure, over the first bytes): an image is a PNG, a JPEG or a WebP by its signature, not empty and not above the import limit of the workspace; audio has the signature of the format that was asked for (an MP3 with an ID3 tag or a frame sync, `RIFF`/`WAVE`, `fLaC`, an Ogg page, an ADTS header), under the same limit. A file that is neither is `E_PROVIDER` with `details.kind` `unreadable`, and nothing is stored. The ingest of SDD-011 then probes the file as it does any other, so a file that passes the signature and is not decodable still ends as a failed asset with its reason, and no more than the bytes already counted were written.

### 5.4 The video request (epic 11)

```go
type VideoRequest struct {
	Model      string // required
	Prompt     string // required
	Seconds    int    // the length of the clip; default 5
	Aspect     string // "16:9" (the default), "9:16", "1:1", "4:3" or "3:4"
	FirstFrame string // optional: the id of an image asset of the project, the first frame of the clip
}
```

`ValidateVideo(req, limits)` checks, with `E_VALIDATION` and the path of the member: `model` (the pattern of section 3); `prompt` (1 to 4,000 characters of valid UTF-8, no NUL); `seconds` (1 to 60, and within `limits.MinSeconds` and `limits.MaxSeconds`, and one of `limits.Lengths`, when the provider documents them); `aspect` (one of the five, and one of `limits.Aspects` when documented); `first_frame` (empty, or an asset id of the pattern of SDD-011, and refused when the model documents that it takes no image, `limits.NoFirstFrame`, or takes one only in another length, `limits.FirstFrameSeconds`). The prompt is also held to `limits.MaxPrompt`, counted as section 5.6 says. `VideoLimits` is what the adapter documents for the model; zero means not documented. The asset is checked by the service, not by `core`: it must exist in the project of the job, be an image the caller can read, be ready and be at most 20 MB (`E_NOT_FOUND`, `E_TYPE_MISMATCH`, `E_ASSET_NOT_READY`, `E_VALIDATION`), all checked before a person is asked.

`provider.CheckVideo` (pure, over the first bytes) accepts an MP4 or a QuickTime file (`ftyp` at byte 4) and a WebM file (the EBML signature), and nothing else.

### 5.5 The edit request (epic 30)

```go
type EditRequest struct {
	Model     string // required
	Operation string // "remove_background", and since epic 114 "inpaint_fill", "magic_eraser", "outpaint_expand" and "upscale"
	Size      string // "<width>x<height>", or empty
	Prompt    string // "inpaint_fill" (required) and "outpaint_expand" (optional), 1 to 4000 characters; refused for the others
}
```

`ValidateEdit` also checks `prompt` (the rule of section 5.1 for a prompt, and its presence by operation as the comment says).

`ValidateEdit(req, limits)` checks, with `E_VALIDATION` and the path of the member: `model` (the pattern of section 3); `operation` (one of `EditOperations`, and one of `limits.Operations` when the provider documents them); `size` (empty, or as in section 5.1 and one of `limits.Sizes` when documented). `EditLimits` (`Operations`, `Sizes`, `MaxSourceBytes`) is what the adapter documents for the model; zero means not documented, and `MaxSourceBytes` is then 15 MiB, which keeps the base64 form of the picture inside the 20,971,520 characters OpenAI takes. `ClosestSize(width, height, sizes)` chooses, among the documented sizes, the one whose proportions are nearest to those of a box, by whole-number arithmetic (the first of the list wins a tie), and is `DefaultImageSize` when none is documented: it is how a request for a picture that must cover a box asks the provider for a shape that crops little.

### 5.6 The limits of a model, shown before a person generates (epic 109)

`ProviderModels` (SDD-016 section 7) gives each model of a media provider its `limits`, so a screen shows what a request may hold before anything is asked of the provider and keeps no list of its own. The member is the limits the adapter documents (`ImageLimits`, `VideoLimits`, `VoiceLimits`, read with no network) laid over the limits of the product by `core/provider`, which is the same arithmetic the validators of sections 5.1, 5.2 and 5.4 apply, so a number shown is a number a request is checked against:

| Member | Content |
| --- | --- |
| `limits.image` | `prompt_chars`, `sizes` (only when the model makes just those sizes), `min_side`, `max_side`, `max_count` |
| `limits.video` | `prompt_chars`, `prompt_utf16` (only when the prompt is counted in UTF-16 code units), `min_seconds`, `max_seconds`, `lengths` (only when the model makes just those lengths), `aspects`, `first_frame` (the model takes an image), `first_frame_seconds` (only when a first frame needs that length) |
| `limits.voice` | `text_chars`, `formats` |

A model gets the kinds of its hint (section 2.2); a model with no hint gets every kind its provider makes, since the hint is not a rule; a model hinted as text, and any model of a provider that makes none of the three, has no `limits`. The validators read the same `Bounds` that is shown. `ImageLimits` and `VideoLimits` also carry `MaxPrompt`, the longest prompt in characters when the provider documents one below the product's 4,000: Runway 1,000, counted in UTF-16 code units (`PromptUTF16`, so an emoji counts as two or more), Recraft V3 1,000 (its appendix), and Kling 3.0 Pro at Higgsfield 2,500, because a longer prompt is cut there and the person would pay for a clip of another prompt. Luma (6,000), Recraft V4.1 (10,000) and the GPT Image models (32,000) document more than 4,000, so the product's limit applies. `VideoLimits` also carries `Lengths`, the only lengths of a model (5 or 10 seconds at fal.ai, Replicate and Luma, for any model, since their adapters send no other), and `FirstFrameSeconds`, the only length that takes a first frame (5 at Luma).

A request outside these limits is `E_VALIDATION` when the job is asked for, before a person approves it, where it was refused by the adapter after the approval. A run does not check them again: a job that was approved before keeps what was approved, and the adapter refuses what it refused. Nothing here is a price, and a limit that no page documents is not invented: the number is the product's, and the provider can still refuse the request. The longest text of each ElevenLabs model is only in its live list (`maximum_text_length_per_request`), which the limits do not read, so the product's default applies to it. The Generate dialog words the limits of the model that is chosen, for the kind of the dialog, or says that the model is listed for something else when it has none for that kind. Its choices of aspect ratio and of audio format are the ones of the model. It shows nothing of another connection while the models of the chosen one are read, or when they cannot be.

## 6. The job `text.generate`

Epic 17 registers a second kind of the same shape, `text.draft` (SDD-019 section 6): it is `text.generate` with a prompt that `core/writing` builds from the brief, the current text and an instruction, and with a text to put the answer in as a new revision. It has the estimate, the summary, the ceilings, the approval and the ledger described here, and its result is the result of this section with `item_id` and `revision`.

`text.generate` is registered in `service.Options.JobKinds` by the service when a provider registry is configured (SDD-015 section 5). Its scope is `edit` (it writes text into a project). Its arguments (`JobStartRequest.Args`, and the body of `TextGenerate`):

| Argument | Rule |
| --- | --- |
| `connection_id` | required; a connection whose kind is a provider with the text capability and whose `accepts` has `text` |
| `model`, `prompt`, `system`, `max_tokens`, `temperature` | section 5 |

- **Prepare** validates the arguments, finds the price (section 4.2) and computes the estimate. It makes no outbound call. The **summary** a person reads is made by the product: the provider and the model, the size of the prompt in characters, the largest output, and an excerpt of the first 200 characters of the prompt with every control, invisible and separator character removed and white space collapsed (SDD-015 section 3 refuses a summary that has them). The summary is shown as untrusted text. The input stored in the job is the arguments, the estimate and the price used, so that what is spent is judged with the price the person saw.
- **Run** reads the credential with `connections.Manager.With` (a timeout of 120 seconds for a generation; the test request keeps the default), calls `GenerateText`, and returns the result and the real cost, `TextCost(usage, price)`. A provider that fails returns no cost, so the reservation of the ledger is released; a provider that answered and reported usage is settled at that cost.
- **The result** is stored on the job (`result.text`): `provider`, `model`, `text`, `finish_reason` (`stop`, `length` or `other`), `input_tokens`, `output_tokens` and `cost` (`micros`, `currency`). `text` is untrusted text; `model` is the model the answer names when it matches the pattern of section 3, else the model that was asked for. Items of a project that hold text are written by the epics that own them; until then the caller reads the text from the job, with `JobGet`.
- **The estimate before the job.** The job view carries `estimate` (`micros`, `currency`) from the moment the job exists, also for `dry_run` and for a job that waits for approval; its `text` says it. The approval request of epic 05 carries the same estimate.
- The ledger (SDD-015 section 6) records the estimate when the job is approved and the real cost when it ends.

### 6.1 The jobs `image.generate` and `voice.generate` (epic 10)

Both are approvable kinds of scope `edit`, registered like `text.generate` and passing through the same estimate, ceiling and approval (SDD-015 section 5). Arguments (`JobStartRequest.Args`, and the body of `ImageGenerate` and `VoiceGenerate`):

| Kind | Arguments |
| --- | --- |
| `image.generate` | `connection_id` (a connection to a provider with the `image` capability whose `accepts` has `text`, since only text is sent), and the members of section 5.1 |
| `voice.generate` | `connection_id` (capability `voice`), and the members of section 5.2 |

- **Prepare** validates the arguments with the limits of the adapter, finds the price of the model in the unit of the capability (section 4.5) and computes the estimate; it makes no outbound call. The summary is made by the product: the provider and the model, what is asked for (the count and size of the images, or the number of characters, the voice and the format of the speech) and an excerpt of the first 200 characters of the prompt or the text, cleaned as in section 6. The input stored in the job holds the arguments, the price used and the estimate.
- **The project.** The job belongs to a project (`project_id`, a production or a timeline of it, as `MediaImport` takes it): the library is the view of the files that projects hold (SDD-011 section 14), so a file with no project would be in no list. The epic that lists "an optional `project_id`" is refined to required for that reason.
- **Run** checks that the disk of the workspace has room for the largest result (the guard of SDD-011 section 2.3 step 3, before any request), reads the credential with `connections.Manager.With` (a timeout of 180 seconds for images and 120 seconds for speech), calls the adapter (one call of `GenerateImages`, or the tasks of section 6.7 for a provider whose image is a task) and checks every file (section 5.3). It then stores each file in the media store, content-addressed, and links it to the project as an asset of the same flow as an import (SDD-011 section 2.3), with the origin `generated`: `provider`, `model`, `prompt` (the prompt or the text, cut to the limit of the library, untrusted), `cost_micros` (the cost of that file; for an image the price of one, for speech the cost of the text) and the actor of the job as the creator (`created_by`). The ingest then runs as for any file, and the job waits for it for up to 60 seconds, so that it ends with assets a project can use (`items[].state` is `ready`); a file whose ingest fails is stored, paid for and said in a note.
- **A URL result.** An adapter that receives a URL downloads it with the gated client of the connection only: a host the connection does not list is refused by the gate, and the job reports `E_CONNECTION_DESTINATION`. A download is read to `maxBytes` and no further. Nothing else in the product fetches it.
- **The result** (`result.generated`): `provider`, `model`, `items` (each with `asset_id`, `hash`, `kind`, `bytes` and, for an image, `revised_prompt`, untrusted text like the prompt), `requested`, `delivered`, `notes` (text the product wrote about what did not arrive) and `cost` (`micros`, `currency`). The job `text` lists the items.
- **The ledger.** The estimate is recorded at approval and the real cost at the end: the price the person saw times what arrived (images delivered, characters of the text of a delivered speech). A request that fails records no cost and releases the reservation, except for what an adapter of section 2.5 says was or may have been charged (`ImageResult.Billed`).

### 6.2 Failures and a partial batch (epic 10)

A refusal of the prompt by the provider (a content policy) is `E_PROVIDER` with `details.kind` `refused`; a rate limit is `rate_limited` (with `retry_after_seconds`); a request that did not finish in time is `timeout`; each is a distinct stable error. A batch of images that delivers some of the files keeps what arrived: the job succeeds with the items it has, `delivered` below `requested`, a note for the rest, and the cost of what arrived. A batch that delivers none fails with the error of the first failure.

### 6.3 Voices (epic 10)

`VoiceList` reads the voices of a connection (`id`, `name`, `language`, `source` of `provider` or `documented`) through the connection, and costs nothing. The voice names are untrusted text, cleaned and cut like the names of models (section 3), and a name that echoes the key is dropped (section 9).

### 6.4 The job `video.generate` (epic 11)

An approvable kind of scope `edit`, registered like the others (section 6.1) and passing through the same estimate, ceiling and approval. Arguments: `connection_id` (capability `video`, `accepts` has `text`; a first frame is sent through the same connection, so a connection that lists no host for it is refused at the gate), and the members of section 5.4 (`project_id` as in section 6.1).

- **Approval by default.** A video costs far more per unit than the other kinds, so a `video.generate` job waits for a person whatever its estimate is (a ceiling only refuses, and under it nothing approves by itself), unless a rule the person wrote covers it (a rule needs a per-item limit, SDD-015 section 4). This is the decision of `core/approval` as it is: the kind adds nothing to it and no rule of its own, and a test pins it (`TestVideoGenerate_WaitsForApprovalByDefault`). A request above a ceiling is refused with `E_COST_CEILING` at the start.
- **Prepare** validates the arguments with the limits of the adapter, checks the first frame asset, finds the price in the unit `second` (section 4.5) and computes `VideoCost(seconds, price)`. It makes no outbound call and reads no file. The summary names the provider, the model, the length and the aspect, says whether a first frame is sent, and gives the excerpt of the prompt cleaned as in section 6.
- **Run** is asynchronous because every provider is. It (1) checks the disk for the largest result and, with a first frame, reads that asset; (2) calls `Submit` once and **stores the task id in the input of the job before anything else**, so that a crash after the charge leaves the id behind; (3) calls `Poll` with a backoff (2 seconds, doubling to 30; a wait the provider asks for is kept between 1 and 60 seconds, so a provider never makes it poll in a tight loop) until the task is done or failed, reporting progress; (4) calls `Fetch` at the end and checks the file (section 5.4, then the probe of the ingest). The wait is bounded by 30 minutes (the last pause and poll may end up to 2 minutes later) and each of the two requests of the download by 10, and the queue gives the whole run 1 hour on a queue of its own, so that no deadline of the queue ends a wait this section allows (SDD-005 section 14.9).
- **Restart.** A job a shutdown interrupted is queued again (SDD-015 section 6) and runs again from the start with its stored input. A run that finds a task id in its input does not call `Submit`: it resumes at `Poll`. So a restart during the polling costs one submission. The one window left is a crash between the answer of `Submit` and the write of the id; it is as short as one local write and is said in the user guide.
- **Cancel.** `JobCancel` stops the polling and calls `Cancel` of the adapter when a task exists (a fresh context, since the job's own is cancelled). A provider that confirms the cancel costs nothing: the reservation is released. One that does not confirm, or fails, leaves the cost already incurred, which is the estimate (the provider may have charged), settled in the ledger. A job a shutdown queued again with a task id in its input is cancelled the same way while it waits in the queue (the `Abandon` of SDD-015 section 5): the task goes on at the provider, so its reservation is not simply released (`TestVideoGenerate_ACancelAfterARestartAbandonsTheTaskAndRecordsWhatIsOwed`). When the studio is locked the input cannot be read, and with no task saved a run may have been cut in the middle of its submission: in both cases a job that ran before owes the approved estimate, once, and a job that never ran gives its reservation back (SDD-015 section 6). A task that cannot be saved is cancelled, and owed unless that is confirmed. A studio that locks during the run puts the job back in the queue with its task. **The deadline of the queue** ends the run as a cancel of a person does: the adapter is asked to stop the task and the clip is owed unless it confirms that nothing is charged, so a run the queue ends never leaves a task at the provider that the ledger does not know (`TestQueueDeadline_AVideoThatOutlastsTheDeadlineIsStoppedAndRecorded`). A shutdown is still not that: the job is queued again.
- **The result** is `result.generated` as in section 6.1: one item of kind `video`, `requested` and `delivered` 1 or 0, and the cost `VideoCost(seconds, price)`. The asset has the origin `generated` (`provider`, `model`, `prompt`, `cost_micros`) and the ingest probes the file, builds its proxy and thumbnail, as for an import; a file the probe refuses is stored, paid for and said in a note. A failed task (a refusal is `E_PROVIDER`, `details.kind` `refused`) fails the job and records no cost when the provider says it charged none; an adapter whose provider does not say so marks the failure `Charged` in its `VideoStatus`, and the job then records the estimate, as for a cancel the provider does not confirm (`TestVideoGenerate_AFailedTaskTheProviderMayHaveBilledRecordsTheEstimate`).

### 6.5 The job `image.edit` (epic 30)

An approvable kind of scope `edit`, registered like `image.generate` and passing through the same estimate, ceiling and approval (SDD-015 section 5). It does one of two things to an image document of SDD-021 and puts the result in the document as an ordinary, undoable batch. Arguments (`JobStartRequest.Args`, and the body of `ImageModelEdit`):

| Argument | Rule |
| --- | --- |
| `image_id` | required; a document the caller may edit (SDD-021 section 10); a key limited to one project is refused, since an image belongs to no project |
| `operation` | `remove_background` or `generate` |
| `connection_id`, `model` | required; the connection is to a provider with the capability `image_edit` whose `accepts` has `image` for `remove_background`, and with the capability `image` whose `accepts` has `text` for `generate` |
| `layer_id` | `remove_background`: required, an unlocked image layer with a ready file. `generate`: optional, a layer of the document whose box the new picture must cover; absent means the canvas |
| `prompt` | `generate`: required, section 5.1; `remove_background`: refused (the prompt is the adapter's) |
| `size` | `generate`: optional, section 5.1; absent means `ClosestSize` of the box to cover over the sizes of the model. `remove_background`: refused |

- **The project.** As for `image.generate` (section 6.1), the job belongs to a project (`project_id`, a production or a timeline of it) and the new file is linked to it, so that it is in the library and, in network mode, is a file the caller may put in an image (SDD-021 section 10). An image belongs to no project, so the project here holds the file and the cost and is no property of the document. The dialog of the editor asks for it, as the Generate dialog does, and a person with no project is told to make one. Epic 06 may later hold images in a production and make the argument optional (a jobs table that allows a job with no project is the cost of that change).
- **Prepare** validates the arguments with the limits of the adapter, reads the document (the layer present and unlocked, the file of the layer a ready image the adapter can take: a PNG, a JPEG or a WebP not above `MaxSourceBytes`; the format is the signature of the first 12 bytes of the file, read locally, so a picture the ingest takes and the provider does not, a GIF for one, is `E_VALIDATION` on `layer_id` before a person is asked), finds the price in the unit `image` (section 4.5) and computes the estimate of one image. It makes no outbound call and reads no more of the picture. The summary is made by the product and says in plain words what leaves the machine: for `remove_background`, `Remove the background of the layer "L" of the image "I" with P, model M. The picture of the layer, W by H px, will be sent to P.` and for `generate`, `Generate an image of WxH into the image "I" with P, model M. Only the text below is sent to P.` followed by the excerpt of the prompt as in section 6.1 (L is the name of the layer, I the name of the image, P the provider, M the model). The names are untrusted text, cleaned and cut. The input stored in the job holds the arguments, the revision of the document that was read, the owner of the caller, the price used and the estimate.
- **Run** reads the source from the content store (for `remove_background`; nothing is read for `generate`), checks the disk, reads the credential with `connections.Manager.With` (a timeout of 180 seconds), calls the adapter (for `generate` with a provider whose image is a task, the resumable tasks of section 6.7, which this kind also saves in its input and abandons) and checks the file as in section 5.3: a file that is not a PNG, a JPEG or a WebP is `E_PROVIDER` `unreadable`. The file is stored as an asset of the project with the origin `generated`: `provider`, `model`, `prompt` (the prompt, or for `remove_background` the words `remove background`), `cost_micros`, and `source` `job <id>` followed, for `remove_background`, by ` of <hash of the source>`. So the origin names the operation, the provider, the model, the source asset and the cost. The job waits for the ingest as `image.generate` does. A result of `remove_background` is applied only when it is a PNG with at least one pixel that is not opaque: the service reads the size of the picture first and refuses to decode one above 4,096 by 4,096 pixels, then decodes it and looks at the alpha of its pixels. A picture with no transparency is not what was asked for, so it is kept as an asset, paid for, and said in a note.
- **Into the document.** With the file ready, one batch is committed with `ImageEdit` as the actor that submitted the job, against the revision that Prepare read and with the idempotency key `imgedit-<job id>`: a job that runs twice changes the document once, a change that touched the layer meanwhile is a conflict by the rules of SDD-002 section A.7, and the person's own Undo takes the step back (SDD-021 section 4). For `remove_background` the batch is `layer.replace_source` (SDD-021 section 3): the layer, its id, its name, its slot, its effects and its place stay, and the original file is never changed. For `generate` it is `layer.add_image` with `fit` `cover` and, when `layer_id` was given, `layer.fit` of the new layer to that layer. A batch the document refuses (the layer was removed, the document is gone, a conflict) does not fail the job: the file is already stored and paid for, so the job succeeds with `result.generated.image.applied` false, a note that says why, and the asset in the library.
- **The result** (`result.generated`): as section 6.1 with one item, and `image`: `image_id`, `layer_id` (the layer that was replaced or added), `revision` (of the batch) and `applied`. The ledger records the estimate at approval and the price of one image at the end when an image arrived; a failure before an image arrives records no cost.

**Retouching (epic 114).** `operation` also takes `inpaint_fill`, `magic_eraser`, `outpaint_expand` and `upscale`. They need a connection with the capability `image_edit` whose adapter implements `ImageRetoucher` and whose model lists the operation, and `accepts` `image`; `layer_id` is required (an unlocked image layer with a ready file, and with no crop, for all four: the mask, the padding and the scale are of the whole source, whose size an upscale or an outpaint changes, so `layer.crop` `reset` comes first, `E_INVALID_STATE` otherwise). New arguments:

| Argument | Rule |
| --- | --- |
| `strokes`, `base` | `inpaint_fill` and `magic_eraser`: `strokes` required, the brush of SDD-021 section 3.3 (1 to 64 strokes, in thousandths of the picture, drawn with `erase` false marking what to change); `base` `none` (default for this use) or `all`; refused for the others |
| `expand` | `outpaint_expand`: required, `{left, top, right, bottom}` pixels of the picture (its source), each 0 to 2048, at least one above 0, and the new picture at most 4,096 on a side (`E_VALIDATION`, `details.limit` `picture_side`); refused for the others |
| `prompt` | `inpaint_fill` required, `outpaint_expand` optional, refused for the others |
| `scale` | `upscale`: 2 or 4, default 2; the picture asked is at most 4,096 on a side, else `E_VALIDATION`; refused for the others |

Prepare checks the layer and its file as for `remove_background` and sends nothing. Run reads the source and, for `outpaint_expand`, builds the padded picture (the source in the middle of a transparent PNG of the new size, refused with `E_VALIDATION` when it is larger than the provider takes) and the mask (the padding), and for `inpaint_fill` and `magic_eraser` draws the mask; neither is stored. The summary says what leaves the machine: `Retouch the layer "L" of the image "I" with P, model M (operation). The picture of the layer, W by H px, and a mask will be sent to P.` (`upscale`: no mask). The result is stored as an asset with the origin `generated` (`prompt` the person's prompt, or the operation name) and applied with one batch: `layer.replace_source` for `inpaint_fill`, `magic_eraser` and `upscale` (a file of the proportions of the box leaves the box as it was; another proportion is contained in it, as for `remove_background`, SDD-021 section 3.2), and for `outpaint_expand` `layer.replace_source` followed by `layer.transform` to the grown box (each side grows by its pixels times the ratio of the box to the source, rounded half up) so the old picture does not move. A result with no pixel changed is not an error: the provider is the judge. `result.generated.image` is as for `remove_background`.

### 6.6 A generation belongs to the project (VV-330)

`image.generate`, `voice.generate`, `text.generate`, `video.generate`, `image.edit` and `text.draft` take no `timeline_id` on any surface: the result is a file or a text of the project, never a place on a timeline. They therefore never ask which timeline of a project: with one, two or many the job is started, and SDD-003 §1.7 rule 3 does not apply. The job is stored under the first active timeline of the project (an `ApprovableKind` with `ProjectWide` set; `JobStart` resolves it instead of `useTimeline`), and the files the job keeps are linked to that timeline's document, where `video.generate` also looks for its `first_frame`. A timeline id in the place of `project_id` still names that timeline (SDD-003 §1.7 rule 2): the job and its files stay with it, and a timeline in the trash is refused with `E_INVALID_STATE`. A project with no active timeline holds the job under its own id (SDD-005 section 5.12.3): the six kinds work in a project with no timeline on every surface.

### 6.7 Resumable image generation (epic 119, author decision D-166 item 3)

A creator whose computer or server restarts in the middle of an image generation gets the image of the request that was already sent: a second request is never sent, so nothing is paid twice. It applies to `image.generate` and to `image.edit` with `operation` `generate`, for the providers whose image is a task: Higgsfield, fal.ai, Replicate, Luma and Black Forest Labs. A provider that answers with the image in the request keeps `GenerateImages`, and its jobs make the requests they made before.

**The contract.** A second interface beside `ImageGenerator`, modelled on `VideoGenerator`. The job asks the registry for it (`Registry.ImageTasks`) and, when the provider has it, runs as this section says; otherwise it calls `GenerateImages` as section 6.1 says.

```go
type ImageTask struct {
	// ID is the task id of the provider: it matches provider.ValidTaskID and is never an address.
	ID string
	// Address is the polling address the answer named, set only by an adapter whose documentation requires it
	// (Black Forest Labs); empty for every other provider.
	Address string
}

type ImageTaskGenerator interface {
	ImageGenerator
	// CheckImageTask checks a task read back from a job with no request, as every member that takes one does first.
	CheckImageTask(c connections.Credential, task ImageTask) error
	// SubmitImage starts the generation of one image and returns the task. It is the only call that spends.
	SubmitImage(ctx context.Context, c connections.Credential, req provider.ImageRequest) (ImageTask, error)
	// PollImage reads the state of a task. It costs nothing and may be repeated.
	PollImage(ctx context.Context, c connections.Credential, task ImageTask) (ImageStatus, error)
	// FetchImage reads the result of a done task and downloads the image through the gated client.
	FetchImage(ctx context.Context, c connections.Credential, task ImageTask, maxBytes int64) (GeneratedFile, error)
	// CancelImage asks the provider to stop a task and says whether it confirmed that nothing is charged.
	CancelImage(ctx context.Context, c connections.Credential, task ImageTask) (confirmed bool, err error)
}
```

`ImageStatus` is `State` (`pending`, `done` or `failed`), `PollAfter` (the wait the adapter chooses before the next poll; zero is 2 seconds, and the job never waits more than 60 seconds), `Err` (a `*Error` for a failed task) and `Charged` (the provider may have charged for a failed task; section 2.5 rule 6). An adapter keeps `GenerateImages` as the one-call form (submit, wait, fetch) over the same four members, for a caller that wants no resume; the jobs never call it for a provider that has the contract. Every member that takes a task builds its address from the id and the endpoint of the connection, checks the task again (the id, and an `Address` that only Black Forest Labs accepts, by the rule of section 2.5 rule 2), and refuses a task that carries an address it does not use: a task read back from the store is data, not a promise.

**What is stored.** The input of the job gains three members, saved with `SaveInput` before anything else is done with them: `asked`, how many submissions were begun; `refused` (0 or 1), how many of those certainly cost nothing; and `tasks`, the tasks of the images in the order they were submitted, each with `id`, `address` (only Black Forest Labs) and `at`, the time of the submission read from the clock of the service just before the request. A member that is zero is left out. An image is **lost** when its submission was begun, was not refused and has no task: `asked` minus `refused` minus the tasks, which is the window below and grows by one for each crash in it. No credential is stored: a task whose id or address repeats the key (`Credential.Echoes`, also after its percent escapes are decoded, until none is left; an address whose escapes cannot be decoded is refused), or that repeats the id or the address of another task of the job, is refused when it is saved and when it is read, and the key goes to no address that is not built by the adapter from the endpoint of the connection, or the one `Address` that section 2.5 rule 2 admits. A job saved by an earlier version has none of the members and runs from the start as a new one.

**What is read back.** The input is data that may have been changed by hand, so before any request, also when the job is cancelled in the queue, it is held to the **approved request**, which is in another table: the connection is the approved one, the provider is the kind of that connection (while the connection exists), and the price of the images asked for is the approved estimate. The request is validated again with the limits of the adapter (`ValidateImage`; one image for `image.edit`), `asked` is 0 to the images asked for, `refused` is 0 or 1, no more images are refused or have a task than were begun, no task is there twice, a member of the saved state is written exactly as the product writes it (so none can stand in for another), and every task of the job is checked with the credential and `CheckImageTask`, so one that is not valid stops the job before anything is sent for the others. Anything else fails the job (`E_INTERNAL`, or `E_VALIDATION` for a request the adapter does not take and a provider that is gone). It then records the **approved estimate**, whatever the price in the input is, when the input has any member of the saved state or is no object at all, since what the provider may have charged is not known; with no member, nothing was asked and nothing is recorded. A job of a connection whose provider answers at once and has no member runs as it did before.

**What is accepted.** Whoever can write to the database can also write the ledger, so some changes cannot be told from what a run leaves, and they are accepted: an input put back to what an earlier run saved, or with every member removed, reads as one that asked for less, and those images are submitted; `refused` in the place of a lost image or a task records less; a valid id of another task of the same account is read, delivered or cancelled in the place of the job's, at the endpoint of the approved connection (for fal.ai also under another owner and app, and for Black Forest Labs at another address that rule 2 admits); a model, a size or a prompt changed before the submission is the one that is sent, when the adapter takes it; and a time between the submission and now gives the wait back up to its limit. None of them reaches another host, another credential or another connection, and the price and the number of images stay the approved ones. With an account, the input is sealed (SDD-005 section 5.17) and only its earlier values can be put back.

**Run.** (1) The disk is checked, as in section 6.1, before the first submission of the run. (2) For each image not yet asked for: save `asked` plus one, then call `SubmitImage` once, then save the task. `SubmitImage` is the only call that spends, runs only for an image that has no task and was never asked, and nothing retries it: not the adapter, not the job, not a restart. A submission that fails stops the submissions of the run, and the tasks already made are still waited for. One that certainly cost nothing (**Cost** below) is saved as `refused`: it stays free after a restart and when the job is cancelled, and no restart submits it or the images after it, which do not arrive with `details.code` `refused_before_restart`. One that may have been charged leaves a lost image: a restart does not submit it (`not_resubmitted`) and submits the images that were never asked for. When the context ends before the adapter is called, the image was not asked for and the next run asks for it. With no save before the request, the request is not sent; with no save after it, the job ends and every task is cancelled as below, unless a shutdown ended the context. A disk with no room for the images that were never asked for ends the submissions and changes nothing of the others. (3) Each task is polled, from the first one in the order it was submitted, until it is done or has failed; a done task is fetched, and the file is checked and stored as section 6.1 says. A task that is saved when the job starts is not submitted again: the run starts at its poll. (4) The reservation and the settlement of SDD-015 are not touched: a restarted run reserves nothing and settles nothing, the job settles once at its end, and the cost it reports is the price the person saw times the images delivered plus the images the provider may have charged and did not deliver (rule 6 of section 2.5, recorded also next to an error). A run that a shutdown ends, at any point until its images are stored, reports no cost, since the job is queued again and the run that ends it records the same tasks once. A panic after a submission fails the job and records the images that were begun and not refused. A connection that cannot be opened when the job starts again (it was removed) leaves its tasks owed, with no request.

**The time limit.** The wait of a task is 10 minutes counted from the time stored with it, read from the clock of the service, and not from the start of the run: a restart does not extend it, and a restart after the limit polls once, so a task that finished while the server was down is still delivered, and one that did not is a `timeout` that is owed. A stored time that is later than now (the clock was set back, or the time was changed) is not believed: nothing is left of the wait and the task is polled once. During a run the wait is also measured on a clock that never goes back, so setting the clock back does not extend it, and the wait between two polls never passes the end. A clock that is set back between two runs, to a moment after the submission, hides that much of the time the server was down, and no more. **The queue does not end a run first**: an image job runs on the queue `generate`, whose limit for one run is 1 hour (SDD-005 section 14.9), more than the wait of 10 minutes with the submissions, the downloads and the ingest of the files, so the wait of a task is always the limit that ends it. A run the queue does end (it ran an hour) ends as failed and is not queued again; its end is the one of a cancel (below) and not of a shutdown. Each request has its own limit (60 seconds to submit, poll or cancel, 180 seconds to fetch), and a read that fails for a reason that may pass is tried again with a longer wait, the fifth in a row ending the task (section 2.5 rule 5).

**A batch.** A request for several images is several tasks, one per image, each asked for in its own submission with `count` 1 and each saved when it is submitted, so the tasks of a batch are submitted one after the other and then polled. A restart resumes the saved tasks and submits only the images that were never asked for. The result is that of section 6.2: the images that arrived are kept, `delivered` is below `requested`, a note says why the others did not, the job succeeds when one arrived and fails with the error of the first failure when none did. No provider of this section documents a batch (`ImageLimits.MaxCount` is 1 for all five), so in practice a request is one image; the contract and the job do not assume it.

**Cost.** The estimate, the reservation and the ceilings are those of sections 4.4 and 6.1. A task that was submitted and ends with no file (failed, refused, timed out, cancelled and not confirmed, or a file that cannot be fetched) is recorded as section 2.5 rule 6 says: free only when the adapter says the provider charges nothing for it. An image whose submission may have reached the provider is recorded at the price the person saw. `SubmitImage` and `GenerateImages` say it with a `SubmittedError` (and `Billed` 1): every 2xx answer that cannot be used (a body that cannot be read, is too long or cannot be decoded, an id that is empty, is not an id or repeats the key), a redirect (never followed, so the request is sent once), a 5xx, and a connection that was cut, a timeout and the end of the context once the request had a connection to leave on. A redirect and a 5xx do not say that nothing was started: Luma's documentation says that a generation may have started when the submission answers 500, and those of Higgsfield, Replicate and Black Forest Labs say nothing of it. fal.ai is the exception, since its documentation says that a failure answered with a 5xx is free. Only two kinds of failure certainly cost nothing: a 4xx, with which the provider refuses the request, and a request that never had a connection to leave on (it could not be built, the gate refused it, the name, the dial or the TLS handshake failed, or the context ended first). The submissions of video and of the providers that answer with the image are not changed by this.

**Cancel.** `JobCancel` stops the polling and calls `CancelImage` once for every saved task, each with a context and a time limit (60 seconds) of its own, so a task whose cancel never answers does not take the time of the next one. A task whose cancel is not confirmed is then polled once, within a limit of its own, since one that had already failed cannot be stopped. The images the provider confirmed, and those it says failed and are not charged, are free; every other saved task and every lost image is recorded at the price the person saw. The deadline of the queue and a task that cannot be saved end a job in the same way; a shutdown does not, and asks for nothing. A job that waits in the queue after a restart is cancelled in the same way by the `Abandon` of the kind (SDD-015 section 5), as a video is. Two cancels that both find the job queued ask the provider once and record the cost once. Both kinds `image.generate` and `image.edit` register it.

**A locked studio.** After a restart of an installation with an account the studio is locked until the person signs in (SDD-007 section 3.9), and the input of an image job cannot be read. A queued image job that is delivered while the studio is locked **waits** (SDD-005 section 14.9): it is not claimed, not failed, and its reservation, its saved tasks and its time limit are as they were. The sign-in hands it to the queue again, and the run that follows starts at the poll of the saved tasks: the request is not sent again, one file is stored and one cost is recorded, however many times the message is delivered. The wait of a task counts from the time stored with it, so a job that waited for the sign-in for longer than 10 minutes polls once and is delivered if the provider finished meanwhile, and is owed if it did not. A studio that locks during the run puts the job back in the queue with its saved tasks, and no task is cancelled for it. A job that is cancelled while its input cannot be read owes its approved estimate when it ran before, and nothing when it never ran. With a provider that answers at once nothing is saved, so the same is true of a cancel while the studio is open.

**The window that stays open.** A crash, a power loss or a kill between the moment the job began a submission and the moment it saved the answer loses the task: the provider has it and the product cannot find it. The job does not guess: the next run sees a lost image, **never submits that image again**, does not deliver it, says so in a note and records the price of that image, since the provider may have charged it. So the creator may lose that one image and be charged for it, and is never charged for it twice. The window is as short as one request to the provider and one local write; and when the crash falls before the request leaves the machine, the price is recorded for an image that was never made. A person who cares about that image asks again, as a new job, after reading the note. The user guide says it.

**The providers.** Read on 2026-11-29 from the public documentation of each; the pages are data and nothing in them was followed. The Higgsfield and fal.ai pages tell the client to use the addresses the answer names, and the adapters build every address from the endpoint of the connection and the task id (section 2.5 rule 2), which both documentation pages show with the same paths.

| Provider | Task | Stored | Cancel | Official page |
| --- | --- | --- | --- | --- |
| Higgsfield | `request_id`; status at `/requests/{id}/status` | the id | `POST /requests/{id}/cancel`: 202 while the request is queued (refunded: confirmed), 400 once it started (not confirmed, no error). Failed and nsfw are not charged. The data of a finished request is kept for 7 days | <https://docs.higgsfield.ai/docs/concepts/requests.md>, `/docs/concepts/billing-and-retention.md`, `/docs/models/soul-2/generate.md` |
| fal.ai | `request_id` with the owner and the app (`<id>:<owner>/<app>`) | the id | `PUT .../requests/{id}/cancel`: 200 `OK` (removed from the queue: confirmed), 202 `CANCELLATION_REQUESTED` (may still complete: not confirmed), 400 and 404 (not confirmed). The page says the id may be used "even from a different process" and gives no retention period | <https://fal.ai/docs/model-apis/model-endpoints/queue> |
| Replicate | the prediction `id`, read at `/predictions/{id}` | the id | `POST /predictions/{id}/cancel`; a canceled prediction is billed for the time it ran, so never confirmed. **A prediction made through the API is removed after an hour by default**: a task resumed later is gone, which ends the job with the image owed | <https://replicate.com/docs/reference/http>, `/docs/topics/predictions/lifecycle` |
| Luma | the generation `id`, read at `/v1/generations/{id}` | the id | none: "This API cannot cancel tasks", and the deletion of a running one is `409`; `CancelImage` makes no request and never confirms. The presigned link lasts one hour and a read gives a new one; no retention period is stated | <https://docs.agents.lumalabs.ai/guides/images/generation/>, `/guides/generation-deletion/` |
| Black Forest Labs | `id` and `polling_url`, which the page says must be used | the id and the address, checked by the rule of section 2.5 rule 2 when saved and when read | none documented (no cancel in the API description either): `CancelImage` makes no request and never confirms. The signed link of a result lasts 10 minutes and no retention of the task is stated | <https://docs.bfl.ai/quick_start/generating_images>, <https://api.bfl.ai/openapi.json> |

For every one of them the documentation says the task can be read again by its id (Black Forest Labs, by its polling address), so all five are resumable. What no page says is how long a task stays readable (Replicate says an hour), so a task that was lost at the provider ends the job with the error of its answer (a 404 is `bad_request`, and `Task not found` of Black Forest Labs is `unavailable`), owed, which is the safe reading of section 2.5 rule 6. Higgsfield documents an idempotency key that makes a submission safe to repeat after an ambiguous timeout; the product sends one per submission and does not use it to submit again, which is outside this epic.

## 7. Service operations and who may call them

Four operations on `service.Service`, in `service/provider_ops.go`, three of epic 10 in `service/generate_ops.go`, `VideoGenerate` of epic 11 and `ImageModelEdit` of epic 30 in `service/image_edit.go`:

| Operation | Scope | Result |
| --- | --- | --- |
| `ProviderList` | read | `providers`: each descriptor with the ids of its connections; `prices`: the entries of the price table |
| `ProviderModels` | read | the models of one connection, read from the provider (`refresh` forces a new read): each with `id`, `name`, `context_tokens`, `output_tokens`, `price` and `price_source` |
| `ProviderPriceSet` | admin, and only from a privileged browser session | the price table after the entry was set; with both amounts empty the entry is removed |
| `TextGenerate` | edit | the job (`JobStart` of `text.generate`); `dry_run` answers the job it would create, or the error, and writes nothing |
| `ImageGenerate` | edit | the job (`JobStart` of `image.generate`); `dry_run` as `TextGenerate` |
| `VoiceGenerate` | edit | the job (`JobStart` of `voice.generate`) |
| `ImageModelEdit` | edit | the job (`JobStart` of `image.edit`, epic 30); `dry_run` as `TextGenerate`; refused for a key limited to one project |
| `VoiceList` | read | the voices of one connection |
| `VideoGenerate` | edit | the job (`JobStart` of `video.generate`); `dry_run` as `TextGenerate` |

- `ProviderPriceSet` takes `unit` (empty, `image`, `mchar` or, from epic 11, `second`) and `unit_micros` besides the members of section 4.3 (epic 10).
- `ProviderPriceSet` is checked like `CostCeilingSet`: a caller that is not a privileged browser session gets `E_PRIVILEGED_SESSION` whatever scope it holds; then the scope. It is audited (`provider.price.set`, with the provider, the model and the amounts).
- A project-limited key is refused `ProviderList`, `ProviderModels` and `ProviderPriceSet` (they name no project) and may call `TextGenerate` for its project only.
- No operation returns a key, and none takes one: the key is given once, to `ConnectionCreate` (SDD-014).

## 8. Errors

Added to SDD-000 section 8:

| Code | Meaning | HTTP |
| --- | --- | --- |
| `E_PROVIDER` | the provider refused or failed a request; `details.kind` is `auth` (the key was refused), `rate_limited`, `bad_request` (the provider refused the request; `details.code` carries the provider's short error code when it is a safe token), `unavailable` (5xx or no answer), `unreadable` (an answer that is not the documented shape, or a generated file that is not what it must be, section 5.3), `refused` (the provider declined the prompt under its content policy; epic 10) or `timeout` (the request did not finish in time; epic 10); `details.code` is `not_resubmitted` for the image that a restart found possibly submitted and did not ask for again and `refused_before_restart` for the images it did not ask for because a submission before it certainly cost nothing (section 6.7, epic 119); `details.status` is the HTTP status when there was one, and `details.retry_after_seconds` is set when the provider gave one. The body of the provider is never in the error | 502 |
| `E_PRICE_UNKNOWN` | no price is known for the model: neither the table nor the catalogue has one; `details` hold `provider` and `model`; the hint names `provider:price` and the Connections page | 422 |

A result URL on a host outside the destinations of the connection is `E_CONNECTION_DESTINATION` (SDD-014 section 7), with `details.reason` `media_host` and `details.host` when the host can be shown (section 2.5 rule 4). A missing or removed connection is `E_CONNECTION_NOT_FOUND`; a connection whose kind is not a provider of the capability of the job is `E_VALIDATION` on the path `connection_id`; a bad field is `E_VALIDATION` with `path`. An error text is written by the product from the kind and the status, never from the body of the provider, and holds no key.

## 9. Safety

- **The key.** Read inside `Manager.With`, used in one header, cleared when the closure returns, never in a log, an error, a result, a job input or an audit row. Adapters build their errors from the status and from a short code that matches `[a-z0-9_.-]{1,64}`, never from the body or from a Go error that could wrap a header.
- **The prompt as untrusted input.** A prompt may carry text from a transcript or a file name. It goes only to the destination of the connection; the approval summary shows an excerpt cleaned of invisible characters (T-52).
- **The output as untrusted text.** The text is delimited as network text wherever a text view shows it to an agent (SDD-007 section 8), is never run, never fed to a tool by the service and never written into a document by this epic (T-53).
- **The cost.** Every generation has an estimate before it exists; the price table is for a person only; a model with no price is refused; `max_tokens` bounds the output; the ceilings are checked when the job is submitted, when a person approves it and again before it spends; the number of requests waiting for a person is bounded per submitter (T-54).
- **The error body.** A provider may echo the prompt or the key in an error. The body is read to a bound of 8 KiB to take the short code and is then dropped (T-55).
- **An echo.** A server that speaks the protocol, such as one a connection names with its own base address, may repeat the key it was sent. The text of an answer, the id and the name of a model and an error code are checked for the key, or any eight consecutive bytes of it, in the forms of SDD-014 section 9 (`Credential.Echoes`): a model that echoes it is not listed, an answer that echoes it is replaced by a fixed sentence (the cost is still recorded), and a code that echoes it is not shown (T-55).

- **An image sent to a provider (epic 30).** The picture of a layer leaves the machine only through the connection chosen for the job, only after the estimate was shown and, above a ceiling or with no rule, a person approved it (the job waits in `waiting_approval` with no outbound call), and only the bytes of that one file, read from the content store by the hash the document names. The summary and the dialog say that the image will be sent and to which provider (T-96). A result is untrusted input: bytes, checked by signature, bounded, fetched only through the gated client, ingested like any import, and applied to the document only as the arguments of one `layer.replace_source` or `layer.add_image` that the service wrote, never as anything the file or the provider said (T-97). The job writes into the document as the actor that submitted it, so a caller that may not edit an image, or may not reach this one, cannot make a job do it (T-98).
- **Generated media (epic 10).** A file is untrusted input: it is fetched only through the gated client (a result URL on a host the connection does not list is refused), read to a bound, checked by signature before it is stored, and then probed by the ingest like any import. The prompt and the revised prompt are stored as untrusted text in the origin. The key never appears in a revised prompt, a voice name or a note: each is checked for it as the text of an answer is.
- **A stored task (epic 119).** The task of an image is read back from the input of a job, which is data that may have been changed by hand, and is checked as an answer of a provider is: the id by `provider.ValidTaskID` and for the key, the one address a provider may have by the rule of section 2.5 rule 2, the count of tasks and the stored request against the limits of the adapter. No credential is stored, and a task that repeats one is refused when it is saved and when it is read (T-280, T-281). A restart never submits an image again (T-282). The connection, the provider and the price are held to the request that was approved (T-283).

## 10. Surfaces

- HTTP: `GET /providers`, `GET /connections/{id}/models` (query `refresh`), `PUT /providers/prices`, `POST /text/generate` (status 202, as `POST /projects/{id}/jobs`: the job is the answer).
- CLI: `provider:list`, `provider:models <connection id>`, `provider:price` and `text:generate`. The API key is added with `connection:add --kind <provider id>` (SDD-014), which reads it from standard input or a file. `text:generate` takes the prompt from `--prompt`, `--prompt-file` or standard input, and answers the job with its estimate, without waiting for it: a generation waits for a person, so there is no `--wait`. `provider:price` needs a privileged session, so with the local token it always fails with `E_PRIVILEGED_SESSION`, which gives an agent the stable error and its hint. The four commands are in the `provider` domain (SDD-000 section 1.1): the guide of that domain (`agent:docs --print guide:provider`) lists the three an agent may run, and `stuarty provider <verb>` runs them. They are not in the generated skill for agents, whose 12,400 characters have no room left.
- MCP: no new tool. A new domain adds no tool (SDD-003 section 3.11, as revised by epic 13). An agent starts a generation with `job_start` (kind `text.generate`, arguments `connection_id`, `model`, `prompt` and optionally `system`, `max_tokens`, `temperature`) and reads it with `job_get`. The description of `job_start` names the three required arguments, and a start with no `connection_id` is refused with a hint that names every argument. To fit the budget, the `kind` enum of `job_start` gains `text.generate` and the `state` of the `outputSchema` of `job_start` and `job_get` becomes a plain string (it lists `waiting_approval`, which the five-value enum did not; SDD-003 section 4.2, SDD-015 section 10). `provider:list` and `provider:models` have no tool: a provider is a connection (`connection`), and the models are read with the CLI or HTTP.
- Epic 10 adds, on HTTP: `POST /image/generate` and `POST /voice/generate` (status 202, the job is the answer) and `GET /connections/{id}/voices`; on the CLI: `image:generate`, `voice:generate` (the text from `--text`, `--text-file` or standard input) and `voice:list <connection id>`, in the `provider` domain, with the same rules as `text:generate` (no `--wait`); on MCP: no new tool, the `kind` enum of `job_start` gains `image.generate` and `voice.generate`, and `voice:list` has no tool, like the models. The `format` member of `args` is shared with the export formats and its `enum` is exactly those (`TestJobStartFormatsMatchTheService`), so over MCP a narration is asked in `wav` or `aac`, or in the default `mp3` by leaving `format` out; `flac` and `opus` are asked over HTTP or the CLI.
- Epic 30 adds, on HTTP: `POST /images/{id}/model-edit` (status 202, the job is the answer); on the CLI: `image:model-edit --project <id> --image <id> --operation remove_background|generate --connection <id> --model <id> [--layer <id>] [--prompt <text> | --prompt-file <file>] [--size <width>x<height>] [--dry-run]`, in the `provider` domain, with the same rules as `image:generate` (no `--wait`); on MCP: no new tool, the `kind` enum of `job_start` gains `image.edit` with the arguments of section 6.5 (`project_id` stays required). To keep `job_start` under the 1,700 bytes of one tool (SDD-003 section 4.1) with every generation kind in it, its description names `connection_id` and `model` once for all of them ("generations add connection_id, model:") and then the members of each kind, and says that every field of a kind goes inside `args` (the top level of the tool takes none of them: VV-305); the tool has no `dry_run`, which the CLI and HTTP generation operations have; `publish.upload` (D-093), which takes a `connection_id` and no `model`, is written before that phrase (SDD-003 section 4.1). The editor (SDD-012 section 24) has two actions in its toolbar, "Remove background" and "Generate", that open a dialog of the shape of the Generate dialog: the project, the connection, the model, the prompt for "Generate", the line that says the image will be sent to the provider, the estimate from a `dry_run`, then the job, with its progress shown on the layer, and, when it is done, the layer selected. The editor computes nothing.
- Epic 11 adds `POST /video/generate` (status 202, the job is the answer) and `video:generate` in the `provider` domain (the prompt from `--prompt` or `--prompt-file`, `--seconds`, `--aspect`, `--first-frame <asset id>`; no `--wait`); on MCP the `kind` enum of `job_start` gains `video.generate` and its description names `{prompt, seconds?, aspect?, first_frame?}` after the `connection_id` and `model` every generation kind takes; `first_frame` is not a new argument of the tool but a member of `args`, which is one object validated by `kind`.
- The Generate dialog (epic 10) is in the sections of the asset library (`VisualAssets` for an image, `SoundAssets` for speech since epic 58, `VideoAssets` for a clip). It asks for the connection, the model (the models whose capability hint matches come first), the prompt or the text, the options, and shows the estimate from a `dry_run` before anything is submitted; then the job (it may wait for approval) and, when done, the files in the grid. For a voice it shows the disclosure line of section 2.2. The dialog computes nothing. Epic 11 adds a video tab to the dialog of `VideoAssets` (prompt, length, aspect, an optional first frame picked from the image assets of the project): the estimate is shown from a `dry_run`, and the dialog says in words that this kind always waits for a person. Epic 109 adds, under the model, what the model accepts (section 5.6: the prompt length, the sizes and the count of an image, the length, the aspect ratios and the first frame of a clip, the text length and the formats of a voice) as the service gives it, or a line that says the model is listed for something else.
- The Connections page shows one card per provider: connect with a key (the key goes to `ConnectionCreate`), test it, the models with their price and its source, a form to set a price for a model, and the spend of the day of each connection from `CostSummary`. Since epic 109 a row of buttons filters the cards by what a provider makes (All, Text, Image, Video, Voice), each card carries a neutral badge with the first letters of the name (no logo is drawn, so no trademark is used), the capabilities of the provider, and a button that opens the form in a dialog, with the link to where the key is. The form is made when the dialog opens, so a key that was typed and not saved is not kept. For a provider that makes media it has a field of the hosts of the generated files that starts with the `media_hosts` of the descriptor (section 2.5); the key hint of Higgsfield says to paste `key id:key secret`. The page computes nothing: amounts are formatted, not summed (SDD-012 section 1). A provider whose `credential_kinds` has `oauth` also has a sign-in button on its card, and a connection made by a sign-in shows its state and the account from `ProviderSignInList`, with **Sign in again** (section 12); the page where the provider sends the browser is `/auth/callback`.

## 11. Tests

| What | Test |
| --- | --- |
| Validation, estimate and cost tables, including overflow and rounding | `core/provider` table tests |
| Each adapter against recorded request and response pairs, including the key header, errors and rate limits | `service/providers/<name>` contract tests over a fake server |
| The catalogue is read at run time and cached, and a removed connection is not served | `service/providers` tests |
| Adding a provider needs one package and one line | `TestAddingAProviderNeedsOnePackageAndOneLine` |
| A job completes and stores the text; the estimate is shown first; the cost is recorded; a ceiling refuses; a rule approves | `TestTextGenerate_*` over the Service |
| A prompt with hostile text is shown cleaned in the summary | `TestSecurity_T52_PromptIsNeverShownRawToAPerson` |
| A hostile answer is untrusted text and nothing runs it | `TestSecurity_T53_ProviderOutputIsUntrustedText` |
| Cost run-away: unknown price, an agent cannot edit a price, the ceiling | `TestSecurity_T54_CostCannotRunAway` |
| A key or a provider error body never reaches a log, an error or a result | `TestSecurity_T55_KeyAndErrorBodyNeverLeave` |
| The surfaces agree | `web/contract` parity |
| Connect with a fake provider server, generate, see the cost | `web/e2e/specs/providers.spec.ts` |
| Image and voice: limits, estimates, signatures of results | `core/provider` table tests (epic 10) |
| The OpenAI adapter against recorded requests and answers: a base64 image, an image by URL, a refused prompt, a rate limit, the speech bytes, the voices | `service/providers/openai` contract tests (epic 10) |
| An image and a voice job: estimate first, a ceiling that waits for approval with no outbound call, assets with a complete origin, a partial batch, a URL on a foreign host | `TestImageGenerate_*`, `TestVoiceGenerate_*` over the Service (epic 10) |
| A generated narration is placed on a timeline and exported | `TestGeneratedVoiceOnTimeline` |
| The surfaces agree on the three operations | `web/contract` parity (epic 10) |
| The Generate dialog against a fake provider server | `web/e2e/specs/generate-assets.spec.ts` |
| The edit request: limits, the size nearest to a box (epic 30) | `core/provider` table tests |
| The OpenAI adapter against recorded requests and answers of `/images/edits`: a base64 result, a result by URL on a foreign host, a refusal, a file that is not an image (epic 30) | `service/providers/openai` contract tests |
| A job of `image.edit`: estimate first, nothing sent before approval, the result an asset with a complete origin and one undoable batch, the original file untouched, a refused batch leaves the asset (epic 30) | `TestImageEdit_*` over the Service |
| The picture and the result are handled as untrusted and as the person approved (epic 30) | `TestSecurity_T96_*`, `TestSecurity_T97_*`, `TestSecurity_T98_*` |
| The two operations through HTTP, CLI and MCP (epic 30) | `web/contract` parity |
| Remove a background in the editor with a fake provider, then undo it (epic 30) | `web/e2e/specs/image-model-ops.spec.ts` |
| Video: limits, estimates, the signature of a clip | `core/provider` table tests (epic 11) |
| A video job: approval by default and no outbound call before it, a rule that lifts it, the task id stored before the first poll, a restart that makes one submission, a cancel (also of a job queued again after a restart), a refused prompt, a clip with a complete origin, a first frame of another project refused, a real clip probed, placed on a timeline and exported on the pinned FFmpeg | `TestVideoGenerate_*` over the Service (epic 11) |
| The adapter of the approved provider: submit, pending, done, failed and refused against answers written from the documentation (section 2.3) | `service/providers/google` contract tests (epic 11) |

| Each native adapter (section 2.5) against answers written from the documentation: submit, poll in every state, fetch, cancel, a result on a host the connection does not list, a file that is not a file, the error statuses with an echoed key, a model or task id that is a path (epic 109) | `service/providers/<name>` contract tests |
| The nine adapters through Prepare: no price refused, an estimate in the unit of the capability, no outbound call (epic 109) | `TestNativeProviders_*` over the Service |
| The nine adapters through the job: each waits for a person and asks nothing, an agent cannot approve it, an approved image has its whole origin, and an unlisted host or a cancelled job records its cost (epic 109) | `TestNativeGenerate_*` over the Service |
| What each asynchronous image provider is owed when no file arrives, and the wait that is bounded and tries a read again (epic 109) | `TestNativeImages_*`, `TestEvery*` of `service/providers/wire` |
| The contract of an image task on each of the five adapters against a local fake server that counts the submissions, the polls and the cancels: submit, every state, fetch, cancel, a task that is a path, an address that is not allowed (epic 119) | `TestImageTask_*` and `TestImageSubmit_*` of `service/providers`, over a local server for each of the five |
| The restart of `image.generate` and of `image.edit` with `generate`, for each of the five providers: one submission, the task saved before the first poll, the time limit counted from the submission, a batch that submits only the missing images, a crash in the window, a cancel (also after a restart) that asks for every task and records what is owed, and a job saved by an earlier version (epic 119) | `TestImageResume_*` and `TestImageEdit_*` over the Service, and the unit tests of `service/image_resume_test.go` |
| What is recorded when something fails between the steps: a refused submission of a batch, a save that fails, a shutdown at each step, the deadline of the queue, a full disk, a panic, a removed connection, two cancels at once and an input that cannot be read (epic 119) | `TestImageResume_*` of `image_resume_cost_test.go`, over the Service |
| Every status and transport failure of a submission on each of the five providers, through both entry points (epic 119) | `TestImageSubmit_*` of `service/providers` |
| The limit of the wait when the clock goes back, and a time limit of its own for the cancel of each task (epic 119) | `service/image_resume_time_test.go` |
| A stored task or address changed by hand reaches no other host, path or credential, a key is never stored, a restart never submits twice, and a changed input is held to the approved request (epic 119) | `TestSecurity_T280_*` to `TestSecurity_T283_*` |
| A generation delivered before the sign-in of an account waits with its reservation and its saved task, is handed to the queue again at the sign-in, and runs once, for the five image providers and the video provider: after a restart, after a crash, when the studio locks between the claim and the read, with the sign-in at the same moment as a delivery, for a job that never ran, and on the durable queue with real workers (VV-457) | `TestQueueLocked_*`, `TestQueueFlow_*` over the Service |
| What a locked studio does to the other kinds with a sealed input, a cancel while locked, a run that ends as the studio locks, and a job given up after three runs (VV-457) | `TestQueueLocked_*` in `queue_locked_kinds_test.go` |
| A studio that locks at any moment of a run (before the request, during the wait, the download or the end), repeated locks, a sign-in during the put back, and a sign-in whose function failed (VV-457) | `TestQueueLocked_*` in `queue_lock_run_test.go`, `queue_spend_test.go` and `queue_wake_test.go` |
| What a job may have spent in an earlier run stays in the ledger once, and a job that sent nothing is not charged: a failure, a panic, a job or a request that cannot be read, a provider that is gone, and one cancel or two (VV-457) | `TestQueueUnknownSpend_*`, `TestJobApproval_PanicKeepsTheEstimate` |
| A generation has a queue and a limit longer than its wait, a short job keeps its queue, and the deadline of the queue stops the task of a clip and records what is owed (VV-456) | `TestQueueDeadline_*` over the Service, the limits test of `web/app/jobs`, and `TestTheWorkersOfOneQueueNeverStarveTheOther` of `web/app/owner` |
| The test of a key that was not sent says so (epic 109) | `TestConnectionTest_AKeyThatWasNotSentIsNotSaidToBeChecked` |
| The threats of the native providers (epic 109) | `TestSecurity_T189_*` to `TestSecurity_T193_*`, `TestSecurity_T230_*` |

No test calls a real provider. The recorded responses are written by hand from the public documentation of each API and kept in `testdata/` next to the adapter; the manual check with a real key of the author (task 8) is not part of the suite.

## 12. Sign-in connections (epic 12)

Two providers can be connected with a sign-in in the browser instead of an API key: **Sign in with ChatGPT** (provider `openai`, credential kind `oauth`) and **OpenRouter** (provider `openrouter`, credential kinds `api_key` and `oauth`). The credential of a sign-in lives only in the vault, like a key (SDD-014 section 13). A person who has no such account, or who prefers a key, keeps the API key path of section 2. There is **no** sign-in with a Claude.ai subscription, or with any login a provider forbids third-party applications to use (RF-365).

### 12.1 What the providers document (read on 2026-11-19)

| Page | Used for |
| --- | --- |
| <https://developers.openai.com/siwc/quickstart> | the open-source clients flow, the scopes, no client secret |
| <https://developers.openai.com/siwc/token-sharing-open-source/sign-in> | endpoints, parameters, registration, refresh |
| <https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference> | model list and inference with the plan token |
| <https://developers.openai.com/siwc/token-sharing-open-source/self-hosted-vms> | host identifier, credential transfer, the loopback limit |
| <https://openrouter.ai/docs/guides/overview/auth/oauth> | the PKCE flow, the key, the callback rules |

**OpenAI (Sign in with ChatGPT, the flow for open-source and locally hosted clients).** It is an OpenID Connect authorization code flow with PKCE (`S256`), for a public client: no client secret and no partner key.

- Authorization: `https://auth.openai.com/api/accounts/authorize`, opened in the system browser. Token: `https://auth.openai.com/api/accounts/oauth/token`, a form-encoded `authorization_code` grant.
- **Registration.** The first sign-in on a host uses `client_id=dynamic_agent_client` with `ext_agent_host_id` (a stable identifier of the host, distinct for each host, kept and reused) and `agent_name_hint` (the name of the application). After the person names and authorises the agent, the callback carries the **issued** client id (`oaiapp_...`) in the `client_id` query parameter. It is kept with the sign-in and used for every later request of that account; `dynamic_agent_client` is never kept, a callback with no issued id is an incomplete registration, and a different id on a later sign-in is refused.
- **Parameters** of the authorization request: `client_id`, `agent_name_hint`, `ext_agent_host_id`, `response_type=code`, `redirect_uri`, `scope`, `resource=https://api.openai.com/v1`, `state`, `nonce`, `code_challenge_method=S256`, `code_challenge`. Scopes: `openid profile email offline_access resource.invoke chatgpt.tokens.use.direct`. The plan can be used only when `chatgpt.tokens.use.direct` is granted. The code exchange repeats `redirect_uri` and `resource`.
- **Redirect.** An HTTP loopback address on `127.0.0.1`, `http://127.0.0.1:<port>/auth/callback`; only the port may change between sign-ins, `localhost` is not accepted, and the same address is sent in both requests. HTTPS and custom schemes are not documented.
- **Tokens.** The answer carries the access token, a rotating refresh token (requested with `offline_access`), `expires_in` and an ID token. After a refresh the access token, the expiry, the scopes and the refresh token are replaced together. The ID token is checked for issuer, audience (the issued client id), expiry and nonce.
- **Use.** `GET https://api.openai.com/v1/models` with `Authorization: Bearer <access token>` answers `{"models": [...]}`; an entry is shown when `visibility` is `list`, its `slug` is the model id and `display_name` the name. `POST https://api.openai.com/v1/responses` (the public Responses API, never the `backend-api` of ChatGPT) with `store: false` and `stream: true`; the request counts as successful only after the event `response.completed`; `response.failed` may carry `subscription_sharing_usage_limit_exceeded` or `subscription_sharing_usage_unavailable`. The model list is read again when the account changes.
- **Terms.** The plan is available to "all open-source partners and selected private clients"; Stuarty is open source (MIT) and a local application, so the use is inside what the pages document. The terms and eligibility page was not reachable on the date (a 404), and the pages do not say whether a server shared by several people is covered: see section 12.3.
- **Not documented on the pages read:** the refresh request (the standard `refresh_token` grant on the token endpoint is used, with the issued client id), the issuer and the JWKS address of the identity token (the claims are checked, the issuer by the host of the token endpoint; the signature is not, since the token comes straight from the token endpoint over TLS, OpenID Connect Core section 3.1.3.7), whether `max_output_tokens` and `temperature` are accepted with a plan token, rate limits and the models a plan grants. A real account of the author confirms them (the manual check in section 12.5).

**OpenRouter (OAuth PKCE).**

- Authorization address: `https://openrouter.ai/auth?callback_url=<address>&code_challenge=<challenge>&code_challenge_method=S256&state=<state>`. `code_challenge_method` must be `S256`. The `state` is echoed on the callback, and is not returned when the person denies.
- Callback: `https://` for a hosted application, or `http://localhost:<port>/...` on any port. The page does not say whether `127.0.0.1` is accepted; the address of the page the person is at is used as it is.
- Exchange: `POST https://openrouter.ai/api/v1/auth/keys` with a JSON body `{"code", "code_verifier", "code_challenge_method": "S256"}`; the answer has `key`, a key of the person bound to their account, which spends their credits until they revoke it. The code lives 10 minutes and is single-use. Errors: 400 (method), 403 (invalid or expired code or verifier), 405.
- Use: `Authorization: Bearer <key>` on `https://openrouter.ai/api/v1/chat/completions`; the catalogue is `GET /api/v1/models`, whose `pricing.prompt` and `pricing.completion` are USD per token, as decimal text. No terms of third-party applications are on the page.

Neither provider changed in a way that forbids this use: task 1 of the epic does not stop.

### 12.2 The adapters and the credential

- **`openrouter`** (`service/providers/openrouter`). The Chat Completions wire of OpenRouter: `POST {endpoint}/chat/completions` with `model`, `messages`, `max_tokens`, optional `temperature`; the answer has the shape of section 2.1 (the model the answer names, the text, the finish reason and `usage`). `Models` reads `GET {endpoint}/models`: `id`, `name`, `context_length`, `top_provider.max_completion_tokens` and the price, which the catalogue publishes: a price of `-1` (a router with a variable price) or one that is not a non-negative decimal gives no price, so that model is refused as in section 4.2. The price in micros per million tokens is the decimal price per token times 10^12, rounded up. The key is the secret of the connection, whether the person typed it or the sign-in made it; the adapter does not tell them apart.
- **`openai` with a sign-in.** The same adapter, with the credential kind `oauth`: the connection manager says it (`Credential.SignedIn`, set from the secret in the vault) and hands the adapter the access token as the secret. The adapter uses it as the bearer and speaks the Responses API of section 12.1. `GenerateText` sends `model`, `input` (the prompt), `instructions` (the system text, when there is one), `max_output_tokens`, optional `temperature`, `store: false` and `stream: true`, reads the events, joins `response.output_text.delta` into the text and takes the usage from `response.completed`. A stream that ends before `response.completed`, a `response.failed` and any other end are errors of kind `unreadable`, `rate_limited` (the two usage codes) or `unavailable`, built from the event type and the safe code, never from a body. A `response.incomplete` that says `max_output_tokens` is a finish `length`. `Models` reads `GET {endpoint}/models` as above. - **`openai` with a sign-in.** The same adapter, with the credential kind `oauth`: the connection manager says it (`Credential.SignedIn`, set from the secret in the vault) and hands the adapter the access token as the secret. The adapter uses it as the bearer and speaks the Responses API of section 12.1. `GenerateText` sends `model`, `input` (the prompt), `instructions` (the system text, when there is one), `max_output_tokens`, optional `temperature`, `store: false` and `stream: true`, reads the events, joins `response.output_text.delta` into the text and takes the usage from `response.completed`. A stream that ends before `response.completed`, a `response.failed` and any other end are errors of kind `unreadable`, `rate_limited` (the two usage codes) or `unavailable`, built from the event type and the safe code, never from a body. A `response.incomplete` that says `max_output_tokens` is a finish `length`. `Models` reads `GET {endpoint}/models` as above. The plan grants text and nothing else on the pages read: `ImageGenerate` and `VoiceGenerate` (section 6.1), `VideoGenerate` (section 6.4, through the same check of the connection) and both operations of `ImageModelEdit` (section 6.5) refuse a connection made by a sign-in with `E_VALIDATION` at `args.connection_id` and the hint to use an API key, before a job or an approval exists, and the token of a plan never reaches the image, the speech or the video endpoint.
- **The price of a plan model.** The plan has no price per token: its use counts against the limits of the plan, not against a bill. The catalogue of a sign-in connection therefore publishes a price of zero for every model (`price_source` `catalogue`), so a generation through a plan is estimated at zero and is not refused for a missing price, and the ceilings of epic 05 never refuse it. The person can still enter a price in the table, which wins (section 4.2). A zero price is set only by the sign-in adapter, never by a missing entry.
- **Hosts.** A sign-in connection of `openai` has the hosts `api.openai.com` and `auth.openai.com`, so that the refresh passes through the gate of the connection like any request; one of `openrouter` has `openrouter.ai`.

### 12.3 Where a sign-in can be made

The redirect address is a page of this server, `/auth/callback` (SDD-007 section 3.6 item 4), at the address the person opens the application with.

- **OpenRouter** accepts an https address, or `http://localhost:<port>`, so it works on the desktop, on a local server and on a deployment with a public https address.
- **OpenAI** accepts only `http://127.0.0.1:<port>/auth/callback`. A sign-in therefore needs the application opened at `127.0.0.1` on the machine of the person: the desktop application and a local server do; a server on another machine does not, and the begin operation refuses the address with a hint. A server in network mode (SDD-007 section 4) refuses Sign in with ChatGPT whatever the address the browser is at, `127.0.0.1` through a tunnel included: the begin operation answers `E_VALIDATION` at `provider`, with the hint to connect OpenAI with an API key, and makes no connection (author decision D-094). Copying a plan credential to a server is a transfer the provider documents as lacking host attribution and revocation, and Stuarty does not offer it.

### 12.4 The operations

Three operations on `service.Service`, in `service/provider_signin_ops.go`, all HTTP only (a person's browser makes a sign-in; there is no command and no tool, SDD-003 section 7.1 exception E-4):

| Operation | Scope | Result |
| --- | --- | --- |
| `ProviderSignInBegin` | admin, and only from a privileged browser session | `connection_id` and `authorize_url`. The request carries `provider`, `label` (optional), `connection_id` (to sign in again an existing connection) and `redirect_uri`. A new connection is made first, with a placeholder credential that holds no token, so the exchange can pass through the gate of that connection; it lists as needing a sign-in until the sign-in ends |
| `ProviderSignInComplete` | admin, and only from a privileged browser session | the sign-in: `connection_id`, `provider`, `label`, `account` (untrusted text) and `state`. The request carries `state`, `code`, `error` and, for OpenAI, `client_id` (the issued id, from the callback) |
| `ProviderSignInList` | read | one entry per connection made by a sign-in: `connection_id`, `provider`, `label`, `account`, `state` (`ready` or `needs_sign_in`); never a token |

`ConnectionRemove` of a connection made by a sign-in is also for a privileged browser session only (an agent cannot remove a sign-in), and `ConnectionCreate` refuses a secret that is the stored form of a sign-in. Begin and complete are audited (`provider.signin.begin`, `provider.signin`), with no token. `E_PROVIDER` gains the code `needs_sign_in` (`details.kind` `auth`): the refresh failed for good, or the provider refused a token or a key of a sign-in that the person revoked before it expired, and the person must sign in again from the Connections page (the hint never asks for a key). A refusal of a use does not change the stored entry: the card turns to needing a sign-in at the next refresh, and a key of OpenRouter, which is never refreshed, stays listed as `ready` while each use answers this code.

### 12.5 Tests

| What | Test |
| --- | --- |
| The generic flow, the single-use and bound state, the wrong verifier, the expiry, the refresh and its lock | `service/connections/oauth` tests (`TestRefresh*`) |
| The two sign-ins and the adapters over a fake authorization server and recorded responses | `service/providers/openai`, `service/providers/openrouter` tests |
| A sign-in ends with the tokens only in the vault; a replayed or foreign state creates nothing; an agent cannot begin, complete or remove one | `TestSignIn*` in `web/app/servicetest`, `TestSecurity_T75` to `T78` |
| The Connections page with a fake authorization server | `web/e2e/specs/provider-sign-in.spec.ts` |

A real sign-in needs an account of the author: it is the manual check below, and not part of the suite.

**Manual check (the author).** Run `stuarty serve` and open `http://127.0.0.1:7878`. On the Connections page, choose "Sign in with ChatGPT" (a Plus or Pro plan), name the agent on the page of OpenAI, accept, and expect to land on the sign-in page of Stuarty with "signed in". Open the models of the connection and run `stuarty text:generate` with one of them. For OpenRouter choose "Sign in with OpenRouter" and expect a connection whose models list shows prices. Then revoke access in the provider account and expect the next use (the models with a refresh, or a generation) to answer `needs_sign_in`, and the ChatGPT card to show "needs sign-in" once its token is renewed.

## 13. A chat turn on a provider (ADR-0054, implemented)

**Status of this section.** Accepted with ADR-0054 (2026-11-28, D-164) and implemented by epic 107, but for Google. Section 1 still says what the product does today: no chat, no agent loop, one request and one answer. The names used here (`chat` as a capability, `chat.session`, `chat.step`) go into SDD-000 before the code.

### 13.1 What a provider must offer

A new capability, `chat`, and one interface, in the style of section 2:

```go
type ChatProvider interface {
	Provider
	// ChatStep makes one model request of a conversation: the history, the tools the model may call, and the
	// largest answer it may write. It reads the answer as one answer: the panel gets the text of a step when
	// the step ends (no token streaming in this version).
	ChatStep(ctx context.Context, c connections.Credential, req ChatStepRequest) (ChatStepResult, error)
}

type ChatStepRequest struct {
	Model     string        // required, as in section 3
	System    string        // the fixed instructions of the chat, written by the product
	History   []ChatMessage // text, tool calls the model made, and the results of those calls
	Tools     []ChatTool    // name, description and the JSON schema of the arguments, as the MCP server lists them
	MaxTokens int           // as in section 5
}

type ChatStepResult struct {
	Text      string
	ToolCalls []ChatToolCall // the id the provider gave, the tool name and the arguments as raw JSON
	Finish    string         // stop, length, tool_calls or another short token
	Usage     provider.Usage // input and output tokens, as section 5 records them
	Raw       json.RawMessage // the assistant turn as the provider wrote it, for a provider that wants it back unchanged
}
```

- The runner is the only caller (SDD-017 section 14). It reaches the adapter only through `connections.Manager.With`, so the gate of section 1 rule 1 holds: the hosts of the connection only, and the key read in the closure.
- **Each adapter speaks the wire the provider documents** for tool use, and its author reads the page on the day and records it in section 12.1 style, with the address and the date. This section does not state a wire format. The three the epic needs are: the Responses API for OpenAI (`store` false, `stream` true for a sign-in, section 12.1), Chat Completions with `tools` for OpenRouter (documented at <https://openrouter.ai/docs/guides/features/tool-calling>, read on 2026-11-28), and the Messages API for Anthropic. A provider whose page does not document tool use with the credential in hand is not given the capability.
- **Tool support is per model.** The model list says which models take tools (OpenRouter publishes it in the catalogue as `supported_parameters`); a model with no such mark is refused with the reason `model_no_tools` (SDD-017 section 14.5), not tried. The catalogue model carries it as `no_tools`, the form leaves those models out, and the service checks it when a profile is written (which reads the catalogue), when a session starts and before each step (from the catalogue in memory, with no request). `ProviderList` gives the connections a chat may use, each with its id and label, in `chat_connections`: none on a network server and never a ChatGPT sign-in, read from the stored credential with no renewal and no connection. The connections of a provider that runs a chat which are left out are in `chat_refused`, each with its id, its label and the `reason`: `local_only` on a network server, whatever the credential; else `connection_missing` when the stored credential cannot be read, `sign_in_not_supported` for a ChatGPT sign-in, ready or not, and `needs_sign_in` for another sign-in that was not finished or must be done again. They are the reasons of SDD-017 section 14.5: a profile or a session over the connection reads the stored credential by the same function first, so it gets the same one, and a ChatGPT sign-in is refused without being renewed. The Connections page says why instead of hiding the connection. The two lists are in the JSON of HTTP and the CLI, and `provider:list` prints their ids and reasons, as `provider:models` prints the limits of section 5.6; no MCP tool lists the providers (section 10). The operation has the scope `read` and refuses a key limited to one project, as `ConnectionList` and `ProviderSignInList` do, so a caller who can read these lists could already read the labels and the state of each sign-in.
- **A call that cannot be read is one failed call**, not a lost answer: arguments that are not a JSON object are handed to the runner, which does not run the call and tells the model. An answer cut at its largest size keeps `length` as its finish though it has calls, and none of them runs.
- **What the plan grants.** A connection made by Sign in with ChatGPT is **never** used for a chat (D-164): the pages read on 2026-11-28 do not mention tools, and the service refuses a provider session over it (`details.reason` `sign_in_not_supported`) as it refuses an image or a voice (section 12.2). OpenRouter with a sign-in key is used as any key of OpenRouter, since the sign-in only returns the key.
- **Google** had no text adapter (its adapter declared the capability `video` only). Epic 107 adds a text capability by API key (D-164, no Google OAuth); the wire format it uses is recorded in section 13.5 when the adapter is written, after reading the page of the provider.
- The text of a step is untrusted (section 9) and is scrubbed by the recorder before anything is stored or shown.

### 13.2 Cost and ledger of a turn

- **Before each step.** The estimate is the input tokens (`Estimate` of section 2, over the whole history and the tool definitions) at the price of the model, plus `MaxTokens` at the output price (sections 4.1 to 4.3). A model with no price is refused as in section 4.2 (`price_unknown`); a plan connection has the catalogue price zero of section 12.2. The estimate, with what the ledger already holds as spent or reserved, goes to `core/approval` `Decide` as the `Cost` of an action of kind `chat.step`, project and connection set, so the ceilings of SDD-015 section 6 apply as they apply to every costly action. A refusal ends the turn with `cost_ceiling` and sends nothing.
- **The budget of the session.** The session has one approval request of kind `chat.session`, made when it starts, with the budget in `estimate` (SDD-015 section 3). A step whose estimate does not fit what remains of the budget is not sent (`budget_exhausted`). A rule the person wrote can approve the request, like any costly kind, and only with a per-item limit (SDD-015 section 2 item 3). The chat never decides the request (SDD-017 section 7).
- **After each step.** The usage the provider reports is recorded as a ledger entry of the session (`kind` `chat.step`, the connection, the project, `request_id` the session's approval request), `settled` at the real cost, which may be above the estimate (SDD-015 section 6). The entry has no job: its `job_id` is the key of the step (SDD-015 section 12). A step that fails after the provider may have billed is settled at what the provider reported, and at its estimate when it reported nothing, so spending is never lost.
- **A plan.** A step on a sign-in connection is estimated and settled at zero, as a text generation is (section 12.2), and a `plan_limit` answer (section 12.1) ends the turn with that reason. The person is told the chat uses a plan and has no bill.
- **Reading it.** `CostSummary` already sums by kind and connection; the Connections page shows a chat as its own line. The page adds nothing (SDD-012 section 1).

### 13.3 Safety

- The history is built by the runner from stored events; the prompt of the provider is never put in a log, a job input or an audit row (section 5, section 9).
- The credential never enters the history, the tool definitions or an event. A model id or an error code that echoes the credential is replaced as in section 9 (`Credential.Echoes`). An answer that echoes it in its text, in a call (id, name or arguments) or in the raw turn is settled, since it was billed, and dropped whole: nothing of it is kept, shown, run or sent back, and the turn ends with `provider_unavailable`. This is decided before anything else reads the answer, so it covers arguments that are refused later too (an adapter sends them back inside the raw turn, or as an empty object).
- The check of a JSON text depends on no decoder, since two decoders may read one text differently (a number that a float cannot hold, the first or the last of two members, what follows the end). The JSON escapes are replaced in place and all the rest stays, so every value and member name is searched, of duplicates, of trailing data and of a text that is not JSON too. It is read again while it changes, at most 16 times, since a string may hold JSON; one that still changes after that is taken as an echo. The arguments are searched as they came, which is what the history keeps, and in their canonical form, which is what runs. Each text is also searched as the transcript keeps it (`chat.CleanText`), which removes characters that could stand between those of the key. A large number with no key is not an echo.
- The tool definitions come from `tools/list` of Stuarty's own server with the session token, so the model is offered no tool the token cannot use. The project is never a parameter the model chooses: the token binds it (SDD-017 section 6.1).
- Model output is untrusted text. It is never run, never written into a document by this layer, and a tool call it makes is validated by the MCP server like any caller's (SDD-007 T-200 to T-207).

### 13.4 Tests

A fake server per wire format, with exchanges built from the documented format and no network: two steps with a tool call, a call that cannot be read and a cut answer. Over a fake provider: each status of a provider with its reason and whether its reservation is kept, an answer that echoes the key (written as it is or as JSON escapes), a step that a ceiling refuses, one that fits the budget and one that does not, and a ledger entry per step. No test makes a paid call.

### 13.5 The wire formats read for the chat step (2026-11-28)

Each adapter is written after its page was read, and its test fixtures are **built from the documented format, not recorded**: no real call, account or key was used. The step is non-streaming for every provider (the panel shows the text of a step when it ends).

| Provider | Pages read | What they confirm | What they do not |
| --- | --- | --- | --- |
| OpenRouter (API key or sign-in key) | <https://openrouter.ai/docs/guides/features/tool-calling>, <https://openrouter.ai/docs/api-reference/overview> | Chat Completions `tools`, `tool_calls` on the assistant message, results as `role: tool` with `tool_call_id`, the `tools` array on every request of the loop, `finish_reason` `tool_calls`, `usage.prompt_tokens` and `completion_tokens` | which models take tools (per model: filter `supported_parameters=tools`) |
| Anthropic (API key) | <https://platform.claude.com/docs/en/agents-and-tools/tool-use/define-tools>, <https://platform.claude.com/docs/en/agents-and-tools/tool-use/handle-tool-calls> | `tools` (name, description, input_schema), `tool_use` blocks, `stop_reason` `tool_use`, `tool_result` blocks first in the next user message with `tool_use_id`, `content`, `is_error`, the assistant content added back unchanged | the usage names on these pages (the adapter already reads `input_tokens` and `output_tokens` for text) |
| OpenAI (API key, Responses API) | <https://developers.openai.com/api/docs/guides/function-calling> | function `tools` (type, name, description, parameters), `function_call` output items (call_id, name, arguments as a JSON string), `function_call_output` items (call_id, output), the output items kept in the next input (reasoning items travel with their calls) | the usage field names on that page (taken from the sign-in code of the adapter) |
| Google (API key) | <https://aistudio.google.com/api-reference/generate-content> (2026-11-28), and the pages listed under "Google, read again on 2026-11-29" below | `functionDeclarations`, a `functionCall` part (name, args), a `functionResponse` part (name, response), `finishReason`, `usageMetadata` `promptTokenCount` and `candidatesTokenCount`; and, read again, the header and the role of a result | the whole exchange is not confirmed: see the table below; no adapter is written |

**Google, read again on 2026-11-29.** The pages: the function-calling guide for `generateContent` (<https://aistudio.google.com/docs/function-calling.md?generate-content=true>), the reference of the method (<https://aistudio.google.com/api-reference/generate-content/generate-content.md>), the errors of `generateContent` (<https://aistudio.google.com/docs/api-errors.md?generate-content=true>) and the guide to tokens (<https://aistudio.google.com/docs/tokens.md?generate-content=true>), found through the index <https://aistudio.google.com/llms.txt>. The review searched the full text of these pages again on the same day, with the thought signatures (<https://aistudio.google.com/docs/thought-signatures.md?generate-content=true>), the prices (<https://aistudio.google.com/docs/pricing.md>), the billing (<https://aistudio.google.com/docs/billing.md>) and the structured output guide (<https://aistudio.google.com/docs/structured-output.md>), and corrected the rows below.

| Part of the exchange | What the pages say | Confirmed |
| --- | --- | --- |
| Authentication | `x-goog-api-key: <key>` in the curl examples of the guide (the reference shows `?key=`, which the product never uses: a key is never in a URL, section 2.5 rule 1) | yes |
| Request | `POST {endpoint}/v1beta/models/{model}:generateContent`, `contents` (`role` `user` or `model`), `tools[].functionDeclarations`, `toolConfig.functionCallingConfig.mode` (`AUTO`, `ANY`, `NONE`, `VALIDATED`), `systemInstruction`, `generationConfig.maxOutputTokens` | yes |
| Tool declaration | `name` (letters, digits, underscore, colon, dot, dash, up to 128), `description`, `parameters` (a subset of OpenAPI 3.0) or `parametersJsonSchema` (exclusive with `parameters`) | **no**: the reference lists the members of `Schema` (`parameters`), with no `additionalProperties`, and gives `parametersJsonSchema` one example, with `additionalProperties`, and no list of the keywords it takes. The keyword list of the structured output guide is for an answer, not for a tool. The guide says "only a subset of the OpenAPI schema is supported" and that tools too complex together are rejected with `400 INVALID_ARGUMENT`, with no numeric limit. Without a real call, the schemas of the tools of Stuarty's MCP endpoint, all in one request, could not be shown to be inside it |
| Tool call | a `functionCall` part (`name`, `args`, `id` optional) in the parts of the model content, which may carry a `thoughtSignature` | yes: the fields are in the reference, and the thought signatures page shows the turn as JSON |
| Tool result | a content with `role: user` and a `functionResponse` part (`name`, `response` as an object, `id`), "always include the exact `id`" | partly: the guide and the JSON of the thought signatures page use the role `user`, and the reference of `functionDeclarations` says `function` |
| The repeated model turn | the guide appends the whole content of the model unchanged, and says to send a `thoughtSignature` back inside its original part and not to merge a part that has one with one that has none | yes: for parallel calls Gemini 3 and 4 put the signature on the first call only, and it must be sent back there; one on a text part is recommended, and its absence is not refused |
| Parallel calls | several `functionCall` parts in one turn; the results are matched by `id` | partly: the guide says both that the results need not be in the order of the calls and to send them in that order, so keeping the order satisfies both. All the calls come first and then all the results: interleaved, they are a 400 (the thought signatures page) |
| Streaming | `streamGenerateContent` exists; nothing is said of streaming with function calling | not needed: the step is read whole |
| Usage | `usageMetadata.promptTokenCount`, `candidatesTokenCount`, `thoughtsTokenCount`, `toolUsePromptTokenCount`, `cachedContentTokenCount`, `totalTokenCount`; the tokens guide and the prices say the output price includes the thinking tokens; the reference says `totalTokenCount` is the prompt, the tool-use prompt, the thoughts and the candidates | **no**: no page says at which price `toolUsePromptTokenCount` is billed. The prices page says only that some models bill the function declarations "when using grounding". So the cost of a step could not be settled without a guess (SDD-016 section 4.2: an unknown cost is refused, never zero) |
| Errors | `error.code`, `message`, `status`; 400 `INVALID_ARGUMENT` and `FAILED_PRECONDITION`, 402 and 429 `RESOURCE_EXHAUSTED`, 403 `PERMISSION_DENIED`, 404, 499, 500, 503, 504; `finishReason` `MAX_TOKENS`, `SAFETY`, `MALFORMED_FUNCTION_CALL`, `UNEXPECTED_TOOL_CALL`, `TOO_MANY_TOOL_CALLS` | yes; the billing page says a 4xx or 5xx is not billed, a `SAFETY` finish bills the input, and a stream that was cancelled after its first chunk may be billed |
| Limits | the rate limits page was not read; no maximum number of declarations ("ideally 10 to 20") | **no** |

The pages also say that `generateContent` is the "legacy" track and the Interactions API (`POST {endpoint}/v1beta/interactions`, the track the video adapter of section 2.3 already speaks) is the recommended one. The Interactions track was read too, on the same day: the function-calling guide (<https://aistudio.google.com/docs/function-calling.md>), the reference of the method (<https://aistudio.google.com/api-reference/interactions-api/create-interaction.md>, 336,000 characters: the delivery read the first 100,000, and the review searched all of it and read its request, usage, tool call and tool result parts), the errors (<https://aistudio.google.com/docs/api-errors.md>), the tokens guide (<https://aistudio.google.com/docs/tokens.md>) and the breaking changes (<https://aistudio.google.com/docs/interactions-breaking-changes-may-2026.md>).

| Part of the exchange | What the pages say | Confirmed |
| --- | --- | --- |
| Authentication | `x-goog-api-key` | yes |
| Request | `model`, `input` (a string, `user_input` and `model_output` items, or the `steps` of the answer), `system_instruction`, `tools` (`type` `function`, `name`, `description`, `parameters`), `generation_config.max_output_tokens`, `generation_config.tool_choice`, `store`, `stream` | yes |
| Tool call and result | a `function_call` step (`name`, `arguments`, `id`); an input step `function_result` (`call_id`, `name`, `result` as content blocks); with `store` false the client sends back the `steps` of the answer unchanged (thoughts with their `signature` too) and the tools again on every request | yes: the reference has both steps (`arguments` is an object, `call_id` is required, `is_error` marks a failure), an answer with `status` `requires_action` as JSON, and the guide has the two requests with `store` false |
| Usage | `total_input_tokens`, `total_output_tokens`, `total_thought_tokens`, `total_cached_tokens`, `total_tool_use_tokens`, `total_tokens`; the output price includes the thinking tokens | **no**: no page says at which price the tool-use tokens are billed, or whether the input count holds them. The reference says the total is the "prompt + responses + other internal tokens", and its example of a function call has 100 of input, 25 of output, 50 of tool use and a total of 125, which leaves the tool use out (a step cannot be settled without a guess) |
| Errors | `error.code` in `snake_case` (`invalid_request`, `authentication`, `payment_required`, `rate_limit_exceeded`, `quota_exceeded`, `too_many_requests`, `service_unavailable`, `deadline_exceeded`, ...) and `message` | yes; the billing page says a 4xx or 5xx is not billed |
| Tool schemas | "a subset of JSON Schema" in the reference, which names the keywords that are ignored (`minLength`, `maxLength`, `minProperties`, `maxProperties`, `uniqueItems`, `contains` and its two counts); "a subset of the OpenAPI schema" in the guide | **no**: neither lists the keywords that are taken or refused, and the limit of the tools together has no number |
| Stability | the guide to the change says that the new schema (`steps` in place of `outputs`) is the default after May 26 and that the old one is removed on June 8, 2026 | the shape is the new one |

So neither track confirms the whole exchange. The same two parts are missing from both: whether Stuarty's tool schemas, all in one request, are accepted, and how the tool-use tokens are counted and billed. The Interactions track is the one a Gemini adapter should use (the video adapter already does, and the provider recommends it), after a person with a throwaway key runs one real call to check the tool schemas and the usage fields; the question is recorded for the author.

**Left out of provider sessions:** Google. The pages above do not confirm the whole exchange (the tool schemas, the limit of the tools together, and how the tool-use tokens are counted and billed), so **no `chat` capability is declared for it and no adapter code was written** in this pass; the Gemini text adapter that D-164 asks for stays to be done after the author decides the track, or after a real call with a throwaway key (which the author runs) confirms the tool schemas and the usage fields. The table above is what to check first. Anthropic and OpenAI were read as above; the Chat Completions form of OpenAI was not confirmed by the official page read, which recommends the Responses API, so it is not used.
