package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The route that brings the bytes of one file into the library (SDD-011 section 14.13, epic 106 task 3). The
// harness has the content store and no ingest queue, so a file is stored by hash and its ingest stays pending.

const assetUploadPath = "/api/v1/assets/upload"

func (h *harness) uploadAsset(body io.Reader, size int64, query url.Values, contentType string) resp {
	h.t.Helper()

	hr, err := http.NewRequest(http.MethodPost, h.srv.URL+assetUploadPath+"?"+query.Encode(), body)
	if err != nil {
		h.t.Fatal(err)
	}

	hr.ContentLength = size
	hr.Header.Set("Authorization", "Bearer "+canary)
	hr.Header.Set("Content-Type", contentType)

	res, err := h.srv.Client().Do(hr)
	if err != nil {
		h.t.Fatal(err)
	}

	defer res.Body.Close()

	b, err := io.ReadAll(res.Body)
	if err != nil {
		h.t.Fatal(err)
	}

	return resp{status: res.StatusCode, header: res.Header, body: b}
}

func decodeUpload(t *testing.T, r resp) (hash, name string) {
	t.Helper()

	var got struct {
		Assets []struct {
			Hash string `json:"hash"`
			Name string `json:"name"`
		} `json:"assets"`
		Imported      int  `json:"imported"`
		SaveToLibrary bool `json:"save_to_library"`
	}

	if err := json.Unmarshal(
		r.body,
		&got,
	); err != nil || len(got.Assets) != 1 || got.Imported != 1 ||
		!got.SaveToLibrary {
		t.Fatalf("upload answer = %s (%v)", r.body, err)
	}

	return got.Assets[0].Hash, got.Assets[0].Name
}

func TestAssetUploadAcceptsTheRawBodyAndAMultipartPart(t *testing.T) {
	h := fileHarness(t, 1<<20)
	data := []byte("riff-not-really-a-sound")

	raw := h.uploadAsset(
		bytes.NewReader(data),
		int64(len(data)),
		url.Values{"file_name": {"theme.wav"}},
		"application/json",
	)
	if raw.status != http.StatusOK {
		t.Fatalf("raw upload = %d %s", raw.status, raw.body)
	}

	hash, name := decodeUpload(t, raw)
	if hash != hashOf(data) || name != "theme.wav" {
		t.Errorf("hash %s name %q", hash, name)
	}

	var form bytes.Buffer

	mw := multipart.NewWriter(&form)

	part, err := mw.CreateFormFile("file", "sound.wav")
	if err != nil {
		t.Fatal(err)
	}

	other := []byte("a second file")
	_, _ = part.Write(other)
	_ = mw.Close()

	multi := h.uploadAsset(&form, int64(form.Len()), url.Values{}, mw.FormDataContentType())
	if multi.status != http.StatusOK {
		t.Fatalf("multipart upload = %d %s", multi.status, multi.body)
	}

	if hash, name = decodeUpload(t, multi); hash != hashOf(other) || name != "sound.wav" {
		t.Errorf("hash %s name %q", hash, name)
	}
}

func TestAssetUploadRefusesAnOversizedBodyAndKeepsNothing(t *testing.T) {
	h := fileHarness(t, 64)
	data := bytes.Repeat([]byte("x"), 500)

	declared := h.uploadAsset(
		bytes.NewReader(data),
		int64(len(data)),
		url.Values{"file_name": {"big.mp4"}},
		"application/json",
	)
	if declared.status != http.StatusUnprocessableEntity && declared.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("declared size over the cap = %d %s", declared.status, declared.body)
	}

	if !strings.Contains(string(declared.body), "E_LIMIT_EXCEEDED") {
		t.Errorf("answer = %s", declared.body)
	}

	// A body that says nothing about its length is bounded as it is read.
	chunked := h.uploadAsset(
		io.NopCloser(bytes.NewReader(data)),
		-1,
		url.Values{"file_name": {"big.mp4"}},
		"application/json",
	)
	if !strings.Contains(string(chunked.body), "E_LIMIT_EXCEEDED") {
		t.Errorf("undeclared size over the cap = %d %s", chunked.status, chunked.body)
	}
}

func TestAssetUploadKeepsOnlyTheBaseNameOfTheFile(t *testing.T) {
	h := fileHarness(t, 1<<20)
	data := []byte("more than twelve bytes")

	r := h.uploadAsset(
		bytes.NewReader(data), int64(len(data)), url.Values{"file_name": {`../../etc/passwd`}}, "application/json",
	)
	if r.status != http.StatusOK {
		t.Fatalf("upload = %d %s", r.status, r.body)
	}

	if _, name := decodeUpload(t, r); name != "passwd" {
		t.Errorf("name = %q, want the base name only", name)
	}
}

func TestAssetUploadChecksTheQueryAndTheScope(t *testing.T) {
	h := fileHarness(t, 1<<20)

	for name, q := range map[string]url.Values{
		"save_to_library": {"save_to_library": {"maybe"}},
		"wait_ms":         {"wait_ms": {"-1"}},
		"project_id":      {"save_to_library": {"false"}},
	} {
		r := h.uploadAsset(strings.NewReader("x"), 1, q, "application/json")
		if r.status != http.StatusUnprocessableEntity && r.status != http.StatusBadRequest {
			t.Errorf("%s: status %d %s", name, r.status, r.body)
		}
	}
}

func TestAssetUploadRefusesAFileTooSmallToBeMedia(t *testing.T) {
	h := fileHarness(t, 1<<20)

	r := h.uploadAsset(strings.NewReader("tiny"), 4, url.Values{"file_name": {"a.mp4"}}, "application/json")
	if r.status != http.StatusUnprocessableEntity || !strings.Contains(string(r.body), "E_UNSUPPORTED_MEDIA") {
		t.Errorf("a 4 byte file = %d %s", r.status, r.body)
	}
}
