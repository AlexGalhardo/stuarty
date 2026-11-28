package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"

	coreimage "github.com/AlexGalhardo/stuarty/core/image"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/service"
)

var imageModelEditCmd = &spec{
	name: "image:model-edit",
	summary: "remove the background of a layer, retouch it (inpaint, erase, extend, upscale), or generate an image into a document, with the provider of a connection; " +
		"the job says that the picture is sent, shows its estimate, waits for approval and puts the result in the document as one undoable step",
	usage: []string{
		"stuarty image:model-edit --project <id> --image <id> --operation remove_background|inpaint_fill|magic_eraser|outpaint_expand|upscale|generate --connection <id> --model <id>" +
			" [--layer <id>] [--prompt <text> | --prompt-file <file>] [--size <width>x<height>]" +
			" [--strokes <json> | --strokes-file <file>] [--base none|all] [--expand <left>,<top>,<right>,<bottom>] [--scale 2|4] [--dry-run]",
	},
	example: "stuarty image:model-edit --project prj_7k2m9x4q1b --image img_7k2m9x4q1b --operation remove_background --connection con_0123456789 --model a-model --layer lyr_7k2m9x4q1b",
	project: true,
	globals: []string{"dry-run"},
	write:   true,
	flags: []flagDef{
		{Name: "image", Kind: kindString, Usage: "the image document (required)"},
		{
			Name:  "operation",
			Kind:  kindString,
			Usage: "remove_background, inpaint_fill, magic_eraser, outpaint_expand, upscale or generate (required)",
		},
		{Name: "connection", Kind: kindString, Usage: "the connection to the provider (required)"},
		{Name: "model", Kind: kindString, Usage: "the model id, as provider:models lists it (required)"},
		{
			Name:  "layer",
			Kind:  kindString,
			Usage: "every operation but generate: the image layer (required); generate: a layer whose box the picture must cover",
		},
		{
			Name:  "prompt",
			Kind:  kindString,
			Usage: "generate only: what to draw; without it and without --prompt-file a generation reads it from standard input",
		},
		{Name: "prompt-file", Kind: kindString, Usage: "generate only: a file that holds the prompt"},
		{Name: "size", Kind: kindString, Usage: "generate only: width and height in pixels joined by x"},
		{
			Name:  "strokes",
			Kind:  kindString,
			Usage: "inpaint_fill and magic_eraser: the region to change, a JSON array of brush strokes as layer.mask_set takes",
		},
		{Name: "strokes-file", Kind: kindString, Usage: "inpaint_fill and magic_eraser: a file that holds the strokes"},
		{Name: "base", Kind: kindString, Usage: "inpaint_fill and magic_eraser: none (default) or all"},
		{
			Name:  "expand",
			Kind:  kindString,
			Usage: "outpaint_expand: pixels to add on the left, top, right and bottom, joined by commas",
		},
		{Name: "scale", Kind: kindInt, Usage: "upscale only: 2 (default) or 4"},
	},
	run: func(ctx context.Context, c *call) (*output, error) {
		for _, f := range []string{"image", "operation", "connection", "model"} {
			if !c.args.has(f) {
				return nil, validation(f, "--%s is required.", f)
			}
		}

		var prompt string

		// A removal takes no prompt, so standard input is read only for a generation, or when a prompt was named.
		if c.args.str("operation") == provider.OperationGenerate || c.args.has("prompt") || c.args.has("prompt-file") {
			var err error

			if prompt, err = c.readInput("prompt", "prompt-file", provider.MaxImagePrompt); err != nil {
				return nil, err
			}
		}

		strokes, err := c.strokes()
		if err != nil {
			return nil, err
		}

		expand, err := c.expand()
		if err != nil {
			return nil, err
		}

		job, err := c.svc.ImageModelEdit(ctx, service.ImageModelEditRequest{
			ProjectID: c.projectID, DryRun: c.args.boolean("dry-run"),
			ConnectionID: c.args.str(
				"connection",
			),
			ImageID:   c.args.str("image"),
			Operation: c.args.str("operation"),
			Model:     c.args.str("model"),
			LayerID:   c.args.str("layer"),
			Prompt:    prompt,
			Size:      c.args.str("size"),
			Strokes:   strokes,
			Base:      c.args.str("base"),
			Expand:    expand,
			Scale:     c.args.integer("scale"),
		})
		if err != nil {
			return nil, err
		}

		return &output{value: job, text: job.Text}, nil
	},
}

// strokes reads the brush of --strokes or --strokes-file: a JSON array of the strokes layer.mask_set takes.
func (c *call) strokes() ([]coreimage.Stroke, error) {
	var raw []byte

	switch {
	case c.args.has("strokes"):
		raw = []byte(c.args.str("strokes"))
	case c.args.has("strokes-file"):
		var err error
		if raw, err = os.ReadFile(c.args.str("strokes-file")); err != nil {
			return nil, validation("strokes-file", "cannot read the strokes: %s.", readReason(err))
		}
	default:
		return nil, nil
	}

	var out []coreimage.Stroke

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&out); err != nil {
		return nil, validation("strokes", "the strokes are not a JSON array of strokes: %s.", err.Error())
	}

	return out, nil
}

// expand reads --expand: four whole numbers, left, top, right and bottom.
func (c *call) expand() (*service.ImageExpand, error) {
	if !c.args.has("expand") {
		return nil, nil
	}

	parts := strings.Split(c.args.str("expand"), ",")
	if len(parts) != 4 {
		return nil, validation("expand", "--expand is four numbers joined by commas: left,top,right,bottom.")
	}

	var n [4]int

	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return nil, validation("expand", "--expand is four whole numbers; %q is not one.", p)
		}

		n[i] = v
	}

	return &service.ImageExpand{Left: n[0], Top: n[1], Right: n[2], Bottom: n[3]}, nil
}
