package ffargs

import (
	"slices"
	"strings"
	"testing"
)

// soundCmd is the encode of the Sound Editor (SDD-026 section 7): the float WAV of the render, and an ffmetadata file
// that carries the tags and the chapters.
func soundCmd(codec, format string, extra ...Opt) Cmd {
	opts := append([]Opt{Enum("-c:a", codec), Int("-ac", 2), Int("-ar", 44100)}, extra...)

	return Cmd{
		Inputs: []Input{FileInput(run("master.wav")), MetadataInput(run("sound.ffmeta"))},
		Outputs: []Output{{
			Format: format, Path: run("out.bin"), Maps: []string{"0:a:0"}, NoVideo: true,
			Chapters: 1, Tags: true, Opts: append(opts, Bitexact()...),
		}},
	}
}

func TestSoundEncodersAreInTheGrammar(t *testing.T) {
	pol := testPolicy()

	for name, c := range map[string]Cmd{
		"wav 16":  soundCmd("pcm_s16le", "wav"),
		"wav 24":  soundCmd("pcm_s24le", "wav"),
		"wav 32f": soundCmd("pcm_f32le", "wav"),
		"flac":    soundCmd("flac", "flac", Int("-compression_level", 8), Enum("-sample_fmt", "s32")),
		"mp3 cbr": soundCmd("libmp3lame", "mp3", Bitrate("-b:a", "192k")),
		"mp3 vbr": soundCmd("libmp3lame", "mp3", Int("-q:a", 2)),
		"aac":     soundCmd("aac", "mp4", Bitrate("-b:a", "192k"), Enum("-movflags", "+faststart")),
		"opus":    soundCmd("libopus", "ogg", Bitrate("-b:a", "96k")),
	} {
		argv, err := c.Argv(pol)
		if err != nil {
			t.Errorf("%s: %v", name, err)

			continue
		}

		line := strings.Join(argv, " ")
		if !strings.Contains(line, "-map_metadata:g 1 -map_metadata:s -1 -map_chapters 1") {
			t.Errorf("%s: the tags of the metadata input are not mapped: %s", name, line)
		}
	}
}

func TestSoundTagsComeOnlyFromAMetadataInput(t *testing.T) {
	pol := testPolicy()

	good, err := soundCmd("flac", "flac").Argv(pol)
	if err != nil {
		t.Fatal(err)
	}

	// -map_metadata:g 0 names the mix, which is not an ffmetadata input (FF-08).
	bad := slices.Clone(good)
	bad[slices.Index(bad, "-map_metadata:g")+1] = "0"

	if err := Check(FFmpeg, bad, pol); err == nil || !strings.Contains(err.Error(), "FF-08") {
		t.Errorf("-map_metadata:g 0 on a media input: %v", err)
	}

	// A free text value is never an option: the text is in the file.
	free := slices.Clone(good)
	free = slices.Insert(free, slices.Index(free, "-c:a"), "-metadata", "title=x")

	if err := Check(FFmpeg, free, pol); err == nil {
		t.Error("-metadata with a free text was accepted")
	}
}

func TestSoundOptionsAreBounded(t *testing.T) {
	pol := testPolicy()

	for name, opt := range map[string]Opt{
		"a flac level of 13":    Int("-compression_level", 13),
		"a vbr quality of 10":   Int("-q:a", 10),
		"a sample format of u8": Enum("-sample_fmt", "u8"),
	} {
		if _, err := soundCmd("flac", "flac", opt).Argv(pol); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	if _, err := soundCmd("libx265", "mp3").Argv(pol); err == nil {
		t.Error("a codec that is not in the table was accepted")
	}
}
