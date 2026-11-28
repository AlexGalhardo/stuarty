package cli

// The asset library commands of SDD-011 section 14.5, and the library flags of media:import.

import (
	"context"
	"time"

	"github.com/AlexGalhardo/stuarty/core/asset"
	"github.com/AlexGalhardo/stuarty/service"
)

// libraryFlags are the flags of media:import that say where the files came from and what they are for.
func libraryFlags() []flagDef {
	return []flagDef{
		{
			Name: "hash", Kind: kindString, Repeat: true,
			Usage: "the hash of a file of the library to use in the project, in place of a path",
		},
		{
			Name:  "origin-kind",
			Kind:  kindString,
			Usage: "imported (default), generated, fetched_by_agent or rendered_externally",
		},
		{
			Name:  "origin-source",
			Kind:  kindString,
			Usage: "a path, a URL or a tool name, as plain text (required for fetched_by_agent and rendered_externally)",
		},
		{Name: "provider", Kind: kindString, Usage: "the provider that generated the files (required for generated)"},
		{Name: "model", Kind: kindString, Usage: "the model that generated the files (required for generated)"},
		{Name: "prompt", Kind: kindString, Usage: "the prompt that generated the files"},
		{Name: "cost-micros", Kind: kindInt, Usage: "what the files cost, in millionths of a US dollar"},
		{Name: "engine", Kind: kindString, Usage: "the motion engine that rendered the files (rendered_externally)"},
		{Name: "engine-version", Kind: kindString, Usage: "the version of that engine (rendered_externally)"},
		{
			Name: "render-key", Kind: kindString,
			Usage: "a stable name for the animation, the same each time it is rendered again (rendered_externally)",
		},
		{
			Name: "rights-note", Kind: kindString,
			Usage: "your own record of the licence or the permission (required for fetched_by_agent)",
		},
		{Name: "tag", Kind: kindString, Repeat: true, Usage: "a tag for the files; repeat it or give a comma list"},
		{Name: "reusable", Kind: kindBool, Usage: "mark the files to be offered again"},
		{Name: "description", Kind: kindString, Usage: "what the files are, in your words"},
		{Name: "sound-kind", Kind: kindString, Usage: "music, voice or effect, for the audio files"},
	}
}

// importBlocks reads the origin and the info of media:import; nil when no flag asks for them.
func importBlocks(p *parsed) (*asset.Origin, *service.AssetInfo) {
	var (
		origin *asset.Origin
		info   *service.AssetInfo
	)

	for _, f := range []string{
		"origin-kind", "origin-source", "provider", "model", "prompt", "cost-micros", "rights-note",
		"engine", "engine-version", "render-key",
	} {
		if !p.has(f) {
			continue
		}

		o := asset.Origin{
			Kind: asset.OriginKind(p.str("origin-kind")), Source: p.str("origin-source"),
			Provider: p.str("provider"), Model: p.str("model"), Prompt: p.str("prompt"),
			RightsNote: p.str("rights-note"), Engine: p.str("engine"), EngineVersion: p.str("engine-version"),
			RenderKey: p.str("render-key"),
		}

		if p.has("cost-micros") {
			o.CostMicros = new(int64(p.integer("cost-micros")))
		}

		origin = &o

		break
	}

	if p.has("tag") || p.has("reusable") || p.has("description") || p.has("sound-kind") {
		info = &service.AssetInfo{
			Tags: splitAll(p.all("tag")), Description: p.str("description"), SoundKind: p.str("sound-kind"),
		}

		if p.has("reusable") {
			info.Reusable = new(p.boolean("reusable"))
		}
	}

	return origin, info
}

var assetListCmd = &spec{
	name:    "asset:list",
	summary: "list the files of the library, with origin, tags and reuse",
	usage: []string{
		"stuarty asset:list",
	},
	example: "stuarty asset:list --tag logo --reusable --json",
	flags: append([]flagDef{
		{Name: "section", Kind: kindString, Usage: "visual (images and LUTs), video (clips) or audio (sounds)"},
		{Name: "kind", Kind: kindString, Usage: "image, video, audio or lut"},
		{Name: "tag", Kind: kindString, Usage: "only the files with this tag"},
		{Name: "project", Kind: kindString, Usage: "only the files this project, or one of its timelines, uses"},
		{Name: "origin", Kind: kindString, Usage: "imported, generated, fetched_by_agent or rendered_externally"},
		{Name: "reusable", Kind: kindBool, Usage: "only the files marked reusable; --no-reusable keeps the others"},
		{Name: "sound-kind", Kind: kindString, Usage: "only the audio files of this kind: music, voice or effect"},
		{Name: "text", Kind: kindString, Usage: "a full-text query over name, tags, description and origin"},
	}, pageFlags("50")...),
	run: func(ctx context.Context, c *call) (*output, error) {
		req := service.AssetListRequest{
			Kind: c.args.str("kind"), Section: c.args.str("section"), Tag: c.args.str("tag"),
			Project: c.args.str("project"), Origin: c.args.str("origin"), Text: c.args.str("text"),
			SoundKind: c.args.str("sound-kind"),
			Limit:     c.args.integer("limit"), Cursor: c.args.str("cursor"),
		}

		if c.args.has("reusable") {
			req.Reusable = new(c.args.boolean("reusable"))
		}

		res, err := c.svc.AssetList(ctx, req)
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

func assetHash(c *call, name string) (string, error) {
	if len(c.args.Positional) != 1 {
		return "", validation("", "%s takes one hash, got %d.", name, len(c.args.Positional))
	}

	return c.args.Positional[0], nil
}

var assetShowCmd = &spec{
	name:       "asset:show",
	summary:    "show a file of the library: its origin, its tags and the projects that use it",
	usage:      []string{"stuarty asset:show <hash>"},
	example:    "stuarty asset:show sha256:3b4c0a1d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b --json",
	positional: true,
	run: func(ctx context.Context, c *call) (*output, error) {
		hash, err := assetHash(c, "asset:show")
		if err != nil {
			return nil, err
		}

		res, err := c.svc.AssetGet(ctx, service.AssetRef{Hash: hash})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var assetUsesCmd = &spec{
	name:       "asset:uses",
	summary:    "list the projects that use a file of the library",
	usage:      []string{"stuarty asset:uses <hash>"},
	example:    "stuarty asset:uses sha256:3b4c0a1d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b --json",
	positional: true,
	flags:      pageFlags("50"),
	run: func(ctx context.Context, c *call) (*output, error) {
		hash, err := assetHash(c, "asset:uses")
		if err != nil {
			return nil, err
		}

		res, err := c.svc.AssetUses(ctx, service.AssetUsesRequest{Hash: hash, Page: page(c.args)})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var assetSetCmd = &spec{
	name:    "asset:set",
	summary: "set the description, the rights note, the reuse mark and the sound kind of a file of the library",
	usage: []string{
		"stuarty asset:set <hash>",
	},
	example:    "stuarty asset:set sha256:3b4c0a1d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b --reusable",
	positional: true,
	write:      true,
	flags: []flagDef{
		{Name: "description", Kind: kindString, Usage: "what the file is, in your words; an empty value clears it"},
		{
			Name: "rights-note", Kind: kindString,
			Usage: "your own record of the licence or the permission; the product does not check it",
		},
		{
			Name:  "reusable",
			Kind:  kindBool,
			Usage: "mark the file to be offered again; --no-reusable takes the mark off",
		},
		{
			Name: "sound-kind", Kind: kindString,
			Usage: "music, voice or effect, for an audio file; an empty value clears it",
		},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		hash, err := assetHash(c, "asset:set")
		if err != nil {
			return nil, err
		}

		req := service.AssetSetInfoRequest{Hash: hash}

		if c.args.has("description") {
			req.Description = new(c.args.str("description"))
		}

		if c.args.has("rights-note") {
			req.RightsNote = new(c.args.str("rights-note"))
		}

		if c.args.has("reusable") {
			req.Reusable = new(c.args.boolean("reusable"))
		}

		if c.args.has("sound-kind") {
			req.SoundKind = new(c.args.str("sound-kind"))
		}

		if req.Description == nil && req.RightsNote == nil && req.Reusable == nil && req.SoundKind == nil {
			return nil, validation("", "asset:set needs --description, --rights-note, --reusable or --sound-kind.")
		}

		res, err := c.svc.AssetSetInfo(ctx, req)
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var assetTagCmd = &spec{
	name:       "asset:tag",
	summary:    "add and remove the tags of a file of the library",
	usage:      []string{"stuarty asset:tag <hash>"},
	example:    "stuarty asset:tag sha256:3b4c0a1d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b --add logo,brand",
	positional: true,
	write:      true,
	flags: []flagDef{
		{Name: "add", Kind: kindString, Repeat: true, Usage: "tags to add; repeat it or give a comma list"},
		{Name: "remove", Kind: kindString, Repeat: true, Usage: "tags to take off"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		hash, err := assetHash(c, "asset:tag")
		if err != nil {
			return nil, err
		}

		add, remove := splitAll(c.args.all("add")), splitAll(c.args.all("remove"))
		if len(add) == 0 && len(remove) == 0 {
			return nil, validation("", "asset:tag needs --add or --remove.")
		}

		res, err := c.svc.AssetTag(ctx, service.AssetTagRequest{Hash: hash, Add: add, Remove: remove})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

// assetPathCmd exists so that an agent that tries gets E_PRIVILEGED_SESSION and its hint instead of "unknown
// command" (SDD-003 E-6): the CLI runs with the local token that every agent holds, so it is never a person, and
// a path on the disk is personal data. A person opens the folder in the app.
var assetPathCmd = &spec{
	name:       "asset:path",
	summary:    "the stored path of a file: only a person in the app can read it, the CLI always refuses",
	usage:      []string{"stuarty asset:path <hash>"},
	example:    "stuarty asset:path sha256:3b4c0a1d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b",
	positional: true,
	run: func(ctx context.Context, c *call) (*output, error) {
		hash, err := assetHash(c, "asset:path")
		if err != nil {
			return nil, err
		}

		res, err := c.svc.AssetReveal(ctx, service.AssetRevealRequest{Hash: hash})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Path}, nil
	},
}

var assetRenameCmd = &spec{
	name:       "asset:rename",
	summary:    "rename a file of the library; the stored file keeps its hash",
	usage:      []string{"stuarty asset:rename <hash> --name <name>"},
	example:    "stuarty asset:rename sha256:3b4c0a1d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b --name Beach-day",
	positional: true,
	write:      true,
	flags: []flagDef{
		{
			Name: "name", Kind: kindString,
			Usage: "the new name, 1 to 120 characters, with no path separator; the extension is kept",
		},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		hash, err := assetHash(c, "asset:rename")
		if err != nil {
			return nil, err
		}

		if !c.args.has("name") {
			return nil, validation("", "asset:rename needs --name.")
		}

		res, err := c.svc.AssetRename(ctx, service.AssetRenameRequest{Hash: hash, Name: c.args.str("name")})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}

var assetImportCmd = &spec{
	name:    "asset:import",
	summary: "bring files into the library with no project (and keep a copy there), or into a project",
	usage: []string{
		"stuarty asset:import <path>... [--wait] [--timeout d] [--no-library --project <id>] [--timeline <id>]",
		"stuarty asset:import --hash sha256:...   (keep a file a project holds in the library)",
		"origin and reuse: [--origin-kind k] [--origin-source s] [--provider p] [--model m] [--prompt t] [--rights-note t] [--tag t] [--reusable] [--description t] [--sound-kind k]",
	},
	example:    "stuarty asset:import ~/Music/theme.wav --sound-kind music --wait --json",
	positional: true,
	globals:    []string{"wait", "timeout", "dry-run"},
	write:      true,
	flags: append([]flagDef{
		{Name: "project", Kind: kindString, Usage: "also use the files in this project"},
		{Name: "timeline", Kind: kindString, Usage: "the timeline of the project; needed when it has several"},
		{
			Name: "no-library", Kind: kindBool,
			Usage: "use the files only in the project: no copy is kept in the library (needs --project)",
		},
	}, libraryFlags()...),
	run: func(ctx context.Context, c *call) (*output, error) {
		paths := c.args.Positional
		hashes := c.args.all("hash")

		if len(paths)+len(hashes) == 0 {
			return nil, validation("", "asset:import needs at least one path or --hash.")
		}

		abs := make([]string, len(paths))

		for i, p := range paths {
			var err error
			if abs[i], err = c.rt.abs(p); err != nil {
				return nil, err
			}
		}

		if err := c.noWaitInProcess(); err != nil {
			return nil, err
		}

		req := service.AssetImportRequest{
			Paths: abs, Hashes: hashes, ProjectID: c.args.str("project"), TimelineID: c.args.str("timeline"),
			DryRun: c.args.boolean("dry-run"),
		}

		if c.args.boolean("no-library") {
			req.SaveToLibrary = new(false)
		}

		if c.args.boolean("wait") {
			req.WaitMS = int(min(c.args.timeout(), 25*time.Second).Milliseconds())
		}

		req.Origin, req.Info = importBlocks(c.args)

		res, err := c.svc.AssetImport(ctx, req)
		if err != nil {
			return nil, err
		}

		out := &output{value: res, text: res.Text}
		if res.Failed > 0 {
			out.exit = ExitFailure
		}

		return out, nil
	},
}

var assetUnlinkCmd = &spec{
	name:    "asset:unlink",
	summary: "take a file out of a project, or out of the library when no project is given; the bytes stay",
	usage: []string{
		"stuarty asset:unlink <hash> [--project <id>]",
	},
	example:    "stuarty asset:unlink sha256:3b4c0a1d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b --project prj_7k2m9x4q1b",
	positional: true,
	write:      true,
	flags: []flagDef{
		{
			Name:  "project",
			Kind:  kindString,
			Usage: "the project to take the file out of; without it the library lets go of the file",
		},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		hash, err := assetHash(c, "asset:unlink")
		if err != nil {
			return nil, err
		}

		res, err := c.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash, ProjectID: c.args.str("project")})
		if err != nil {
			return nil, err
		}

		return &output{value: res, text: res.Text}, nil
	},
}
