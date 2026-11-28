package httpapi_test

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const soundImportPath = "/api/v1/audio-docs/import/file"

// sendSound posts the bytes of an audio file the way the Sound Editor does.
func (h *harness) sendSound(body io.Reader, size int64, query url.Values) resp {
	h.t.Helper()

	hr, err := http.NewRequest(http.MethodPost, h.srv.URL+soundImportPath+"?"+query.Encode(), body)
	if err != nil {
		h.t.Fatal(err)
	}

	hr.ContentLength = size
	hr.Header.Set("Authorization", "Bearer "+canary)
	hr.Header.Set("Content-Type", "application/json")

	res, err := h.srv.Client().Do(hr)
	if err != nil {
		h.t.Fatal(err)
	}

	defer func() { _ = res.Body.Close() }()

	raw, err := io.ReadAll(res.Body)
	if err != nil {
		h.t.Fatal(err)
	}

	return resp{status: res.StatusCode, body: raw}
}

// TestSecurity_T186_SoundUploadOverTheLimitIsRefusedAndStoresNothing: a take or a file over the limit, declared or
// streamed with no length, is E_LIMIT_EXCEEDED, and nothing of it is left in the content store.
func TestSecurity_T186_SoundUploadOverTheLimitIsRefusedAndStoresNothing(t *testing.T) {
	t.Parallel()

	h := fileHarness(t, 100)
	data := bytes.Repeat([]byte("y"), 5000)

	declared := h.sendSound(bytes.NewReader(data), int64(len(data)), url.Values{"file_name": {"take.wav"}})
	if declared.status != http.StatusUnprocessableEntity ||
		!strings.Contains(string(declared.body), "E_LIMIT_EXCEEDED") {
		t.Fatalf("declared: %d %s", declared.status, declared.body)
	}

	streamed := h.sendSound(io.NopCloser(bytes.NewReader(data)), -1, url.Values{"file_name": {"take.wav"}})
	if streamed.status != http.StatusUnprocessableEntity ||
		!strings.Contains(string(streamed.body), "E_LIMIT_EXCEEDED") {
		t.Fatalf("streamed: %d %s", streamed.status, streamed.body)
	}

	var left []string

	_ = filepath.WalkDir(filepath.Join(string(h.dir), "store"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			left = append(left, p)
		}

		return nil
	})

	if len(left) != 0 {
		t.Fatalf("a refused file left %v", left)
	}
}

// TestSecurity_T187_SoundUploadRefusalsNeedACredentialAndAValidShape: no credential is 401, and a member that is
// not of the route, an empty body or an id of another kind is refused before a byte is stored.
func TestSecurity_T187_SoundUploadRefusalsNeedACredentialAndAValidShape(t *testing.T) {
	t.Parallel()

	h := fileHarness(t, 1<<20)
	data := []byte(strings.Repeat("x", 300))

	for name, c := range map[string]struct {
		query  url.Values
		body   []byte
		status int
		code   string
	}{
		"an empty body":            {url.Values{"file_name": {"a.wav"}}, nil, http.StatusUnprocessableEntity, "E_UNSUPPORTED_MEDIA"},
		"an image id":              {url.Values{"sound_id": {"img_zzzzzzzzzz"}, "base_revision": {"1"}}, data, http.StatusBadRequest, "E_VALIDATION"},
		"a negative base revision": {url.Values{"base_revision": {"-3"}}, data, http.StatusBadRequest, "E_VALIDATION"},
		"an unknown sound":         {url.Values{"sound_id": {"aud_zzzzzzzzzz"}, "base_revision": {"1"}}, data, http.StatusNotFound, "E_NOT_FOUND"},
		"a wait over the limit":    {url.Values{"wait_ms": {"99999"}}, data, http.StatusBadRequest, "E_VALIDATION"},
	} {
		res := h.sendSound(bytes.NewReader(c.body), int64(len(c.body)), c.query)
		if res.status != c.status || !strings.Contains(string(res.body), c.code) {
			t.Errorf("%s: %d %s", name, res.status, res.body)
		}
	}

	hr, err := http.NewRequest(http.MethodPost, h.srv.URL+soundImportPath, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	hr.Header.Set("Content-Type", "application/json")

	res, err := h.srv.Client().Do(hr)
	if err != nil {
		t.Fatal(err)
	}

	_ = res.Body.Close()

	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("no credential = %d", res.StatusCode)
	}
}
