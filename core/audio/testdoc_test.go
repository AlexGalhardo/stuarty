package audio

import (
	"encoding/json"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
)

const (
	hashA = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	trkVoice = "atk_a000000001"
	trkMusic = "atk_b000000002"
	clipOne  = "acl_c000000001"
	clipTwo  = "acl_c000000002"
)

const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// counterIDs is a deterministic id generator: the same sequence on every run.
func counterIDs() func(prefix string) string {
	n := 0

	return func(prefix string) string {
		n++
		s := []byte("xxxxxxxxxx")

		for i, v := 9, n; i >= 0; i, v = i-1, v/len(alphabet) {
			s[i] = alphabet[v%len(alphabet)]
		}

		return prefix + "_" + string(s)
	}
}

func testEnv() Env {
	return Env{
		NewIDs: counterIDs(),
		Asset: func(h string) (AssetRef, bool) {
			switch h {
			case hashA:
				return AssetRef{Name: "voice.wav", Samples: 480000, Channels: 2}, true
			case hashB:
				return AssetRef{Name: "music.wav", Samples: 960000, Channels: 2}, true
			}

			return AssetRef{}, false
		},
		Silences: func(_ string, from, to int64, _ float64, minLen int64) []Range {
			// A fixed silence of one second in the middle of the file, whatever the threshold.
			s := Range{From: 200000, To: 248000}
			if s.From >= from && s.To <= to && s.To-s.From >= minLen {
				return []Range{s}
			}

			return nil
		},
	}
}

// base is a document with two tracks and two clips, all with ids that are valid and readable.
func base(tb testing.TB) *Document {
	tb.Helper()

	d := New("aud_test000001", "Test", Rate48k)
	d.Assets = map[string]AssetRef{
		hashA: {Name: "voice.wav", Samples: 480000, Channels: 2},
		hashB: {Name: "music.wav", Samples: 960000, Channels: 2},
	}
	d.Tracks = []Track{
		{ID: trkVoice, Name: "Voice", Kind: TrackVoice, Order: 0, Clips: []Clip{
			{ID: clipOne, Asset: hashA, Start: 0, SourceIn: 0, Length: 480000, Speed: NormalSpeed},
		}},
		{ID: trkMusic, Name: "Music", Kind: TrackMusic, Order: 1, Clips: []Clip{
			{ID: clipTwo, Asset: hashB, Start: 0, SourceIn: 0, Length: 960000, Speed: NormalSpeed},
		}},
	}

	if vs := Validate(d); len(vs) > 0 {
		tb.Fatalf("the base document is invalid: %v", vs)
	}

	return d
}

func op(name, args string) command.Operation {
	return command.Operation{Op: name, Args: json.RawMessage(args)}
}

func mustApply(tb testing.TB, d *Document, ops ...command.Operation) BatchResult {
	tb.Helper()

	res, err := ApplyBatch(d, ops, testEnv())
	if err != nil {
		tb.Fatalf("%s: %v", ops[0].Op, err)
	}

	return res
}

func errCode(err error) string {
	if err == nil {
		return ""
	}

	return command.AsError(err).Code
}

func canon(tb testing.TB, d *Document) string {
	tb.Helper()

	b, err := Canonical(d)
	if err != nil {
		tb.Fatal(err)
	}

	return string(b)
}
