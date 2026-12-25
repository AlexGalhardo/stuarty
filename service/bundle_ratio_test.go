package service

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"io"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/workspace"
)

// Plan 016 Step 5: deflate reaches ~1012:1 on zero-filled data (and up to 1032:1 in theory), so bundle
// import must use workspace.MaxDeflateRatio rather than 1000.
func TestBundleImportUsesRealDeflateRatioLimit(t *testing.T) {
	t.Parallel()

	if bundleBombRatio != workspace.MaxDeflateRatio || bundleBombRatio < 1032 {
		t.Fatalf(
			"bundleBombRatio = %d, want workspace.MaxDeflateRatio (%d)",
			bundleBombRatio,
			workspace.MaxDeflateRatio,
		)
	}

	// Build a zip containing manifest.json and a 4 MiB all-zeros media entry compressed with BestCompression.
	// Go's deflate compresses 4 MiB of zeros at ~1012:1, which failed at 1000 and must pass at 1032.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	mw, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := mw.Write([]byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}

	mediaName := "media." + strings.Repeat("a", 64)

	fw, err := zw.CreateHeader(&zip.FileHeader{Name: mediaName, Method: zip.Deflate})
	if err != nil {
		t.Fatal(err)
	}

	zeros := make([]byte, 4<<20)
	if _, err := fw.Write(zeros); err != nil {
		t.Fatal(err)
	}

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}

	var ratio uint64
	for _, f := range zr.File {
		if f.Name == mediaName {
			ratio = f.UncompressedSize64 / max(f.CompressedSize64, 1)
		}
	}

	if ratio <= 1000 {
		t.Fatalf("expected zero-filled deflate entry to exceed 1000:1 ratio, got %d:1", ratio)
	}

	s := &svc{limits: Limits{MaxImportBytes: 10 << 20}}
	parts := &bundleParts{zr: zr, entries: map[string]*zip.File{}}

	if serr := s.scanBundleEntries(parts); serr != nil {
		t.Fatalf("legitimate zero-filled entry (ratio %d:1) was rejected: %v", ratio, serr)
	}
}
