package cli

// The audio documents of SDD-026: the CLI face of the sound operations of the Service. Each handler parses, calls
// one Service method and formats; no editing rule lives here (ADR-0007).

import (
	"context"

	"github.com/AlexGalhardo/stuarty/service"
)

// soundID takes the sound id, the first positional argument, off the arguments.
func soundID(c *call) (string, error) {
	if len(c.args.Positional) == 0 {
		return "", validation("sound", "give the sound id, such as aud_7k2m9x4q1b.")
	}

	id := c.args.Positional[0]
	c.args.Positional = c.args.Positional[1:]

	return id, nil
}

var soundCreate = &spec{
	name:    "sound:create",
	summary: "create an audio document, blank or with one clip of a sound or video file",
	usage:   []string{"stuarty sound:create [--hash h | --path file] [--name n]"},
	example: `stuarty sound:create --path /home/ana/voice/take-1.wav --name "Episode 12"`,
	write:   true,
	flags: []flagDef{
		{Name: "name", Kind: kindString, Usage: "name of the sound (default: the name of the file)"},
		{Name: "rate", Kind: kindInt, Usage: "sample rate, 48000 (default) or 44100"},
		{
			Name:  "hash",
			Kind:  kindString,
			Usage: "a sound or video already in the workspace (asset:list shows its hash)",
		},
		{
			Name:  "path",
			Kind:  kindString,
			Usage: "an absolute path to an audio or video file on the machine of the server",
		},
		{Name: "project", Kind: kindString, Usage: "link the sound to this project"},
		{
			Name:  "wait-ms",
			Kind:  kindInt,
			Usage: "how long to wait for a file to be ingested, 0 to 25000 (default 10000)",
		},
		{Name: "id", Kind: kindString, Usage: "identifier for the sound (omit it in network mode: the server chooses)"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		res, err := c.svc.SoundCreate(ctx, service.SoundCreateRequest{
			Name: c.args.str("name"), SampleRate: c.args.integer("rate"), Hash: c.args.str("hash"),
			Path: c.args.str("path"), ProjectID: c.args.str("project"), WaitMS: c.args.integer("wait-ms"),
			ID: c.args.str("id"),
		})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var soundList = &spec{
	name:    "sound:list",
	summary: "list the audio documents",
	usage:   []string{"stuarty sound:list [--project p]"},
	example: "stuarty sound:list --json",
	flags: append(
		[]flagDef{{Name: "project", Kind: kindString, Usage: "only the sounds linked to this project"}},
		pageFlags("20")...),
	run: func(ctx context.Context, c *call) (*output, error) {
		res, err := c.svc.SoundList(ctx, service.SoundListRequest{ProjectID: c.args.str("project"), Page: page(c.args)})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var soundShow = &spec{
	name:       "sound:show",
	summary:    "describe an audio document: its tracks, clips, effects, findings and its revision",
	usage:      []string{"stuarty sound:show <id>"},
	example:    "stuarty sound:show aud_7k2m9x4q1b",
	positional: true,
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		res, err := c.svc.SoundDescribe(ctx, service.SoundDescribeRequest{SoundID: id})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var soundEdit = &spec{
	name:       "sound:edit",
	summary:    "apply a batch of sound operations (stuarty command:help --domain audio lists them)",
	usage:      []string{"stuarty sound:edit <id> <op> k=v..."},
	example:    `stuarty sound:edit aud_7k2m9x4q1b loudness.normalize preset=podcast_stereo`,
	positional: true,
	globals:    []string{"dry-run"},
	write:      true,
	flags:      edit.flags,
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		req, err := editRequest(c)
		if err != nil {
			return nil, err
		}

		if !c.args.has("base") && !req.baseGiven {
			cur, gerr := c.svc.SoundDescribe(ctx, service.SoundDescribeRequest{SoundID: id})
			if gerr != nil {
				return nil, gerr
			}

			req.BaseRevision = cur.Revision
		}

		res, err := c.svc.SoundEdit(ctx, service.SoundEditRequest{
			SoundID: id, BaseRevision: req.BaseRevision, Operations: req.Operations,
			IdempotencyKey: req.IdempotencyKey, DryRun: req.DryRun,
		})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: service.SoundEditText(res)}, nil
	},
}

func soundStepCommand(name, summary string, redo bool) *spec {
	return &spec{
		name:       name,
		summary:    summary,
		usage:      []string{"stuarty " + name + " <id>"},
		example:    "stuarty " + name + " aud_7k2m9x4q1b",
		positional: true,
		globals:    []string{"dry-run"},
		write:      true,
		run: func(ctx context.Context, c *call) (*output, error) {
			id, err := soundID(c)
			if err != nil {
				return nil, err
			}

			req := service.SoundStepRequest{SoundID: id, DryRun: c.args.boolean("dry-run")}

			var res *service.SoundStepResult
			if redo {
				res, err = c.svc.SoundRedo(ctx, req)
			} else {
				res, err = c.svc.SoundUndo(ctx, req)
			}

			if err != nil {
				return nil, err
			}

			return &output{value: res, text: service.SoundStepText(res)}, nil
		},
	}
}

var (
	soundUndo = soundStepCommand("sound:undo", "undo the last step of the caller on a sound", false)
	soundRedo = soundStepCommand("sound:redo", "redo the last undone step of the caller on a sound", true)
)

var soundRevert = &spec{
	name:       "sound:revert",
	summary:    "go back to the document of an earlier revision of a sound, as a new step that sound:undo takes back",
	usage:      []string{"stuarty sound:revert <id> (--revision n | --checkpoint name) [--base n] [--dry-run]"},
	example:    `stuarty sound:revert aud_7k2m9x4q1b --checkpoint "before the agent" --dry-run`,
	positional: true,
	globals:    []string{"dry-run"},
	write:      true,
	flags: []flagDef{
		{Name: "revision", Kind: kindInt, Usage: "the revision to go back to"},
		{Name: "checkpoint", Kind: kindString, Usage: "the name of a checkpoint to go back to"},
		{
			Name:  "base",
			Kind:  kindInt,
			Usage: "the revision you read (default the current one); an older one conflicts with other actors' changes",
		},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		res, err := c.svc.SoundRevert(ctx, service.SoundRevertRequest{
			SoundID: id, Revision: int64(c.args.integer("revision")), Checkpoint: c.args.str("checkpoint"),
			BaseRevision: int64(c.args.integer("base")), DryRun: c.args.boolean("dry-run"),
		})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var soundDiff = &spec{
	name:       "sound:diff",
	summary:    "list what changed between two revisions of a sound, most significant first",
	usage:      []string{"stuarty sound:diff <id> (--from n | --from-checkpoint name) [--until n]"},
	example:    "stuarty sound:diff aud_7k2m9x4q1b --from 12",
	positional: true,
	flags: []flagDef{
		{Name: "from", Kind: kindInt, Usage: "the revision the diff starts from"},
		{Name: "from-checkpoint", Kind: kindString, Usage: "the name of a checkpoint the diff starts from"},
		{Name: "until", Kind: kindInt, Usage: "the revision the diff ends at (default the current one)"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		res, err := c.svc.SoundDiff(ctx, service.SoundDiffRequest{
			SoundID: id, From: int64(c.args.integer("from")), FromCheckpoint: c.args.str("from-checkpoint"),
			Until: int64(c.args.integer("until")),
		})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var soundCheckpointCreate = &spec{
	name:       "sound:checkpoint:create",
	summary:    "name a revision of a sound so that it can be gone back to",
	usage:      []string{"stuarty sound:checkpoint:create <id> --name <name> [--note t] [--revision n]"},
	example:    `stuarty sound:checkpoint:create aud_7k2m9x4q1b --name "before the agent"`,
	positional: true,
	write:      true,
	flags: []flagDef{
		{Name: "name", Kind: kindString, Usage: "1 to 60 characters, no slash"},
		{Name: "note", Kind: kindString, Usage: "up to 300 characters"},
		{Name: "revision", Kind: kindInt, Usage: "the revision to name (default the current one)"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		res, err := c.svc.SoundCheckpointCreate(ctx, service.SoundCheckpointCreateRequest{
			SoundID:  id,
			Name:     c.args.str("name"),
			Note:     c.args.str("note"),
			Revision: int64(c.args.integer("revision")),
		})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: service.CheckpointText("created", res)}, nil
	},
}

var soundCheckpointList = &spec{
	name:       "sound:checkpoint:list",
	summary:    "list the checkpoints of a sound, newest revision first",
	usage:      []string{"stuarty sound:checkpoint:list <id>"},
	example:    "stuarty sound:checkpoint:list aud_7k2m9x4q1b --json",
	positional: true,
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		res, err := c.svc.SoundCheckpointList(ctx, service.SoundCheckpointListRequest{SoundID: id})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var soundCheckpointRename = &spec{
	name:       "sound:checkpoint:rename",
	summary:    "rename a checkpoint of a sound, and change its note",
	usage:      []string{"stuarty sound:checkpoint:rename <id> --name <name> --new-name <name> [--note t]"},
	example:    `stuarty sound:checkpoint:rename aud_7k2m9x4q1b --name draft --new-name "first cut"`,
	positional: true,
	write:      true,
	flags: []flagDef{
		{Name: "name", Kind: kindString, Usage: "the checkpoint to rename"},
		{Name: "new-name", Kind: kindString, Usage: "the new name"},
		{Name: "note", Kind: kindString, Usage: "replaces the note when given"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		req := service.SoundCheckpointRenameRequest{
			SoundID: id,
			Name:    c.args.str("name"),
			NewName: c.args.str("new-name"),
		}

		if c.args.has("note") {
			note := c.args.str("note")
			req.Note = &note
		}

		res, err := c.svc.SoundCheckpointRename(ctx, req)
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: service.CheckpointText("renamed", res)}, nil
	},
}

var soundCheckpointRemove = &spec{
	name:       "sound:checkpoint:remove",
	summary:    "remove a checkpoint of a sound; no revision is removed",
	usage:      []string{"stuarty sound:checkpoint:remove <id> --name <name>"},
	example:    "stuarty sound:checkpoint:remove aud_7k2m9x4q1b --name draft",
	positional: true,
	write:      true,
	flags:      []flagDef{{Name: "name", Kind: kindString, Usage: "the checkpoint to remove"}},
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		res, err := c.svc.SoundCheckpointRemove(
			ctx,
			service.SoundCheckpointRemoveRequest{SoundID: id, Name: c.args.str("name")},
		)
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: service.CheckpointText("removed", res)}, nil
	},
}

var soundExport = &spec{
	name:       "sound:export",
	summary:    "export an audio document to a WAV, FLAC, MP3, AAC or Opus file at its loudness target",
	usage:      []string{"stuarty sound:export <id> [--format f]"},
	example:    `stuarty sound:export aud_7k2m9x4q1b --format mp3 --bitrate 192 --title "Episode 12"`,
	positional: true,
	write:      true,
	flags: []flagDef{
		{Name: "format", Kind: kindString, Default: "wav", Usage: "wav, flac, mp3, aac or opus"},
		{Name: "depth", Kind: kindInt, Usage: "16, 24 or 32 for a wav; 16 or 24 for a flac (default 24)"},
		{Name: "bitrate", Kind: kindInt, Usage: "24 to 320 kbps, for mp3, aac and opus"},
		{Name: "vbr", Kind: kindInt, Usage: "0 (best) to 9, for mp3, instead of a bit rate"},
		{Name: "title", Kind: kindString, Usage: "the title tag (default: the name of the sound)"},
		{Name: "artist", Kind: kindString, Usage: "the artist tag"},
		{Name: "album", Kind: kindString, Usage: "the album tag"},
		{Name: "date", Kind: kindString, Usage: "the date tag"},
		{Name: "comment", Kind: kindString, Usage: "the comment tag"},
		{Name: "to-library", Kind: kindBool, Default: "false", Usage: "also keep the file as a Sound Asset"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		req := service.SoundExportRequest{
			SoundID: id, Format: c.args.str("format"), BitDepth: c.args.integer("depth"),
			BitrateKbps: c.args.integer("bitrate"), Title: c.args.str("title"), Artist: c.args.str("artist"),
			Album: c.args.str("album"), Date: c.args.str("date"), Comment: c.args.str("comment"),
			ToLibrary: c.args.boolean("to-library"),
		}

		if c.args.has("vbr") {
			q := c.args.integer("vbr")
			req.VBRQuality = &q
		}

		res, err := c.svc.SoundExport(ctx, req)
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: service.SoundExportText(res)}, nil
	},
}

var soundAnalyze = &spec{
	name:       "sound:analyze",
	summary:    "measure the mix of an audio document: loudness, true peak, range, and the response of an equaliser",
	usage:      []string{"stuarty sound:analyze <id> [--fx afx_...] [--series [--from n] [--until n]]"},
	example:    "stuarty sound:analyze aud_7k2m9x4q1b --json",
	positional: true,
	flags: []flagDef{
		{Name: "fx", Kind: kindString, Usage: "the id of an eq effect: its response is returned"},
		{
			Name:    "series",
			Kind:    kindBool,
			Default: "false",
			Usage:   "one point per 100 ms of the meters and the spectrum",
		},
		{Name: "from", Kind: kindInt, Usage: "where the series starts, in samples of the sound (default the start)"},
		{Name: "until", Kind: kindInt, Usage: "where the series ends, in samples of the sound (default the end)"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		id, err := soundID(c)
		if err != nil {
			return nil, err
		}

		res, err := c.svc.SoundAnalyze(ctx, service.SoundAnalyzeRequest{
			SoundID: id, FxID: c.args.str("fx"), Series: c.args.boolean("series"),
			From: int64(c.args.integer("from")), Until: int64(c.args.integer("until")),
		})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}
