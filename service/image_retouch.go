package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/webp"

	core "github.com/AlexGalhardo/stuarty/core/approval"
	"github.com/AlexGalhardo/stuarty/core/command"
	coreimage "github.com/AlexGalhardo/stuarty/core/image"
	"github.com/AlexGalhardo/stuarty/core/plan"
	"github.com/AlexGalhardo/stuarty/core/provider"
	"github.com/AlexGalhardo/stuarty/engine/rasterize"
	"github.com/AlexGalhardo/stuarty/service/connections"
	"github.com/AlexGalhardo/stuarty/service/providers"
)

// The retouching of a layer with a model (SDD-016 sections 2.4 and 6.5, epic 114): inpaint, erase, outpaint and
// upscale. They are the jobs of image.edit of the same approval, ceilings and cost as the removal of a background.

const (
	// maxExpand is the most pixels one side of a picture is extended by.
	maxExpand = 2048
	// maxRetouchSide is the largest side of the picture a retouch asks for, the largest canvas of a document.
	maxRetouchSide = coreimage.MaxCanvas
	// retouchOperationPrompt are the words the origin of a file records for the operations that have no prompt.
	retouchMagicEraser = "magic eraser"
	retouchUpscale     = "upscale"
	retouchOutpaint    = "outpaint expand"
)

// ImageExpand is how far outpaint_expand extends the picture of a layer on each side, in pixels of its source.
type ImageExpand struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

// retouchInput is what Prepare keeps of a retouch for Run: the brush, the extension, the scale and the size of the
// source, which is the size of the mask.
type retouchInput struct {
	Strokes []coreimage.Stroke `json:"strokes,omitempty"`
	Base    string             `json:"base,omitempty"`
	Expand  *ImageExpand       `json:"expand,omitempty"`
	Scale   int                `json:"scale,omitempty"`
	SrcW    int                `json:"src_w"`
	SrcH    int                `json:"src_h"`
	// Box is the box of the layer when it was read: an outpaint puts the grown box back around the old picture.
	Box [4]int `json:"box"`
}

func refusedFor(args *ImageModelArgs, op string) *Error {
	refuse := func(member string) *Error {
		return newError(command.CodeValidation, "%s takes no %s.", op, member).withPath("args."+member).
			withHint("remove %s", member)
	}

	if args.Size != "" {
		return refuse("size")
	}

	if (op == provider.OperationInpaintFill || op == provider.OperationMagicEraser) && args.Expand != nil {
		return refuse("expand")
	}

	if op != provider.OperationInpaintFill && op != provider.OperationMagicEraser &&
		(args.Strokes != nil || args.Base != "") {
		return refuse("strokes")
	}

	if op != provider.OperationOutpaintExpand && args.Expand != nil {
		return refuse("expand")
	}

	if op != provider.OperationUpscale && args.Scale != 0 {
		return refuse("scale")
	}

	if op != provider.OperationInpaintFill && op != provider.OperationOutpaintExpand && args.Prompt != "" {
		return refuse("prompt")
	}

	return nil
}

// checkRetouchArgs refuses the arguments that do not belong to the operation, and the ones it needs and lacks.
func checkRetouchArgs(args *ImageModelArgs) *Error {
	op := args.Operation

	if e := refusedFor(args, op); e != nil {
		return e
	}

	if (op == provider.OperationInpaintFill || op == provider.OperationMagicEraser) && args.Base == "" {
		args.Base = coreimage.BaseNone // the strokes mark what to change, on a picture that starts untouched
	}

	switch op {
	case provider.OperationInpaintFill, provider.OperationMagicEraser:
		if len(args.Strokes) == 0 {
			return newError(command.CodeValidation, "%s needs strokes: the region to change.", op).
				withPath("args.strokes").withHint("give 1 to %d strokes, as layer.mask_set does", coreimage.MaxStrokes)
		}

		if v := coreimage.BrushViolations("args", args.Base, args.Strokes); len(v) > 0 {
			return newError(command.CodeValidation, "the strokes are not valid: %s.", v[0]).withPath("args.strokes")
		}
	case provider.OperationOutpaintExpand:
		x := args.Expand
		if x == nil {
			return newError(command.CodeValidation, "outpaint_expand needs expand.").withPath("args.expand").
				withHint("give left, top, right and bottom, in pixels of the picture")
		}

		for name, v := range map[string]int{"left": x.Left, "top": x.Top, "right": x.Right, "bottom": x.Bottom} {
			if v < 0 || v > maxExpand {
				return newError(command.CodeValidation, "expand.%s is %d; it is 0 to %d.", name, v, maxExpand).
					withPath("args.expand." + name)
			}
		}

		if x.Left+x.Top+x.Right+x.Bottom == 0 {
			return newError(command.CodeValidation, "expand extends nothing.").withPath("args.expand").
				withHint("give at least one side more than 0")
		}
	case provider.OperationUpscale:
		if args.Scale != 0 && args.Scale != 2 && args.Scale != 4 {
			return newError(command.CodeValidation, "scale is %d; it is 2 or 4.", args.Scale).withPath("args.scale")
		}
	}

	if op == provider.OperationInpaintFill && args.Prompt == "" {
		return newError(command.CodeValidation, "inpaint_fill needs a prompt: what to paint into the region.").
			withPath("args.prompt")
	}

	return nil
}

// prepareRetouch is Prepare for the four operations of epic 114. It makes no outbound call.
func (s *svc) prepareRetouch(
	ctx context.Context, args *ImageModelArgs, doc *coreimage.Document, in *imageEditInput, members string,
) (Prepared, error) {
	if e := checkRetouchArgs(args); e != nil {
		return Prepared{}, e
	}

	conn, err := s.editConnection(
		ctx,
		args.ConnectionID,
		provider.CapabilityImageEdit,
		connections.AcceptImage,
		members,
	)
	if err != nil {
		return Prepared{}, err
	}

	rt, ok := s.providers.Retoucher(conn.Kind)
	if !ok {
		return Prepared{}, newError(command.CodeValidation, "the provider of the connection cannot retouch pictures.").
			withPath("args.connection_id").withHint("connect a provider that retouches: provider:list names them")
	}

	if args.LayerID == "" {
		return Prepared{}, newError(command.CodeValidation, "layer_id is required for %s.", args.Operation).
			withPath("args.layer_id").withHint("image:show lists the layers of the image")
	}

	layer, rerr := coreimage.CheckReplaceable(doc, args.LayerID)
	if rerr != nil {
		return Prepared{}, fromCommand(rerr)
	}

	ref, ok := doc.Assets[layer.Asset]
	if layer.Asset == "" || !ok {
		return Prepared{}, newError(command.CodeValidation, "the layer %s has no picture to send yet.", layer.ID).
			withPath("args.layer_id").withHint("fill the slot with an image first")
	}

	if layer.Crop != nil {
		return Prepared{}, newError(command.CodeInvalidState,
			"the layer %s shows a part of its picture; %s works on the whole picture.", layer.ID, args.Operation).
			withPath("args.layer_id").withHint("show the whole picture first with layer.crop and reset true")
	}

	ar, gerr := s.store.Assets().Get(ctx, layer.Asset)
	if gerr != nil || ar.Kind != "image" || ar.IngestState != IngestReady {
		return Prepared{}, newError(
			command.CodeValidation,
			"the picture of the layer %s is not a ready image.",
			layer.ID,
		).
			withPath("args.layer_id").
			withHint("wait for its ingest, or import it again")
	}

	limits := rt.EditLimits(args.Model)
	if ar.SizeBytes > limits.SourceLimit() || ar.SizeBytes > s.generationLimit(maxGeneratedImage) {
		return Prepared{}, newError(command.CodeValidation,
			"the picture of the layer %s is %d bytes; the provider takes at most %d.",
			layer.ID, ar.SizeBytes, min(limits.SourceLimit(), s.generationLimit(maxGeneratedImage))).
			withPath("args.layer_id").withHint("use a smaller picture").
			withLimit("source_bytes", ar.SizeBytes, limits.SourceLimit())
	}

	if !s.sendableSource(layer.Asset) {
		return Prepared{}, newError(command.CodeValidation,
			"the picture of the layer %s is not a PNG, a JPEG or a WebP file.", layer.ID).
			withPath("args.layer_id").withHint("put a PNG, a JPEG or a WebP picture in the layer")
	}

	re := &retouchInput{
		Strokes: args.Strokes,
		Base:    args.Base,
		Expand:  args.Expand,
		Scale:   args.Scale,
		SrcW:    ref.Width,
		SrcH:    ref.Height,
		Box:     [4]int{layer.X, layer.Y, layer.W, layer.H},
	}

	w, h := ref.Width, ref.Height // the size of the picture the provider is asked for

	switch args.Operation {
	case provider.OperationOutpaintExpand:
		w, h = w+args.Expand.Left+args.Expand.Right, h+args.Expand.Top+args.Expand.Bottom
	case provider.OperationUpscale:
		if re.Scale == 0 {
			re.Scale = 2
		}

		w, h = w*re.Scale, h*re.Scale
	}

	if w > maxRetouchSide || h > maxRetouchSide {
		return Prepared{}, newError(command.CodeValidation,
			"the picture would be %d by %d; the largest side is %d.", w, h, maxRetouchSide).
			withPath("args").
			withHint("extend less, or use a smaller scale").withLimit("picture_side", max(w, h), maxRetouchSide)
	}

	size := ""
	if len(limits.Sizes) > 0 {
		size = provider.ClosestSize(w, h, limits.Sizes)

		if args.Operation == provider.OperationUpscale {
			size = upscaleSize(w, h, limits.Sizes)
		}
	}

	r := provider.NormalizeEdit(provider.EditRequest{
		Model: args.Model, Operation: args.Operation, Size: size, Prompt: args.Prompt,
	})
	if ferr := provider.ValidateEdit(r, limits); ferr != nil {
		return Prepared{}, newError(command.CodeValidation, "%s", ferr.Message).withPath("args." + ferr.Path)
	}

	price, source, perr := s.generationPrice(&conn, r.Model, provider.UnitImage)
	if perr != nil {
		return Prepared{}, perr
	}

	cost := provider.ImageCost(1, price)
	estimate := core.Money{Micros: cost.Micros, Currency: cost.Currency}

	in.ConnectionID, in.Provider, in.Edit, in.Retouch = conn.ID, conn.Kind, &r, re
	in.Source = &imageEditSource{Hash: layer.Asset, Bytes: ar.SizeBytes}
	in.Price, in.PriceSource, in.Estimate = price, source, estimate

	name := rt.Descriptor().Name
	sent := "The picture of the layer, %d by %d px, and a mask will be sent to %s."

	if args.Operation == provider.OperationUpscale {
		sent = "The picture of the layer, %d by %d px, will be sent to %s."
	}

	head := fmt.Sprintf("Retouch the layer %q of the image %q with %s, model %s (%s). "+sent,
		excerpt(layer.Name, 40), excerpt(doc.Name, 40), name, r.Model, args.Operation, ref.Width, ref.Height, name)

	if r.Prompt != "" {
		return Prepared{Summary: summaryWithExcerpt(head, r.Prompt), ConnectionID: conn.ID, Estimate: estimate}, nil
	}

	return Prepared{Summary: head, ConnectionID: conn.ID, Estimate: estimate}, nil
}

// upscaleSize is the size an upscale asks for: among the documented sizes with the most pixels, the one whose
// proportions are nearest to those of the picture (the first of the list wins a tie). Taking the largest alone
// asked a portrait picture for a landscape one, which the box then letterboxed.
func upscaleSize(width, height int, sizes []string) string {
	var largest []string

	area := 0

	for _, sz := range sizes {
		var w, h int
		if _, err := fmt.Sscanf(sz, "%dx%d", &w, &h); err != nil || w < 1 || h < 1 {
			continue
		}

		switch {
		case w*h > area:
			largest, area = []string{sz}, w*h
		case w*h == area:
			largest = append(largest, sz)
		}
	}

	if len(largest) == 0 {
		return ""
	}

	return provider.ClosestSize(width, height, largest)
}

// retouchFiles are what goes to the provider: the picture, as it was or extended, and the mask when the operation
// has a region.
func (s *svc) retouchFiles(
	in *imageEditInput, src providers.SourceImage, limit int64,
) (providers.SourceImage, *providers.SourceImage, error) {
	re := in.Retouch
	if re == nil {
		return src, nil, newError(command.CodeInternal, "the input of the job has no retouch.")
	}

	switch in.Operation {
	case provider.OperationUpscale:
		return src, nil, nil
	case provider.OperationOutpaintExpand:
		return outpaintFiles(src, re, limit)
	}

	mask, err := brushMask(re)
	if err != nil {
		return src, nil, err
	}

	return src, &providers.SourceImage{Data: mask, Format: "png"}, nil
}

// brushMask draws the strokes with the renderer at the size of the source and turns the coverage into the alpha of
// a PNG: transparent where the strokes cover, which is the region the provider changes.
func brushMask(re *retouchInput) ([]byte, error) {
	bm, err := rasterize.Render(plan.BitmapSpec{
		Kind: rasterize.KindStrokes, ActiveWord: -1, PixelScale: 1,
		Strokes: coreimage.BrushSpec(re.Base, re.Strokes, float64(re.SrcW), float64(re.SrcH)),
	}, nil)
	if err != nil {
		return nil, newError(command.CodeInternal, "the mask could not be drawn.")
	}

	img := image.NewNRGBA(image.Rect(0, 0, bm.Width, bm.Height))

	for i := 0; i+3 < len(bm.Pix) && i+3 < len(img.Pix); i += 4 {
		img.Pix[i+3] = 255 - bm.Pix[i+3] // the colour is black; the alpha is what the provider reads
	}

	var out bytes.Buffer
	if eerr := png.Encode(&out, img); eerr != nil {
		return nil, newError(command.CodeInternal, "the mask could not be encoded.")
	}

	return out.Bytes(), nil
}

// outpaintFiles puts the picture in the middle of a transparent PNG of the new size, and makes the mask that is
// transparent over the new area and opaque over the picture.
func outpaintFiles(
	src providers.SourceImage,
	re *retouchInput,
	limit int64,
) (providers.SourceImage, *providers.SourceImage, error) {
	pic, err := decodeSource(src)
	if err != nil {
		return src, nil, newError(
			command.CodeValidation,
			"the picture of the layer cannot be extended: %s.",
			err.Error(),
		).
			withHint("use a PNG, a JPEG or a WebP picture")
	}

	x := re.Expand
	b := pic.Bounds()
	w, h := b.Dx()+x.Left+x.Right, b.Dy()+x.Top+x.Bottom

	if w > maxRetouchSide || h > maxRetouchSide {
		return src, nil, newError(
			command.CodeValidation,
			"the picture would be %d by %d; the largest side is %d.",
			w,
			h,
			maxRetouchSide,
		)
	}

	inner := image.Rect(x.Left, x.Top, x.Left+b.Dx(), x.Top+b.Dy())
	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, inner, pic, b.Min, draw.Src)

	mask := image.NewNRGBA(image.Rect(0, 0, w, h))

	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		for px := inner.Min.X; px < inner.Max.X; px++ {
			mask.Pix[mask.PixOffset(px, y)+3] = 255
		}
	}

	var pb, mb bytes.Buffer
	if err := png.Encode(&pb, canvas); err != nil {
		return src, nil, newError(command.CodeInternal, "the extended picture could not be encoded.")
	}

	if err := png.Encode(&mb, mask); err != nil {
		return src, nil, newError(command.CodeInternal, "the mask could not be encoded.")
	}

	if int64(pb.Len()) > limit {
		return src, nil, newError(
			command.CodeValidation,
			"the extended picture is %d bytes; the provider takes at most %d.",
			pb.Len(),
			limit,
		).
			withLimit("source_bytes", int64(pb.Len()), limit)
	}

	return providers.SourceImage{
		Data:   pb.Bytes(),
		Format: "png",
	}, &providers.SourceImage{
		Data:   mb.Bytes(),
		Format: "png",
	}, nil
}

// decodeSource decodes a picture the provider takes. Its size is read first and refused above the largest canvas,
// so a hostile header cannot ask for a decode of gigabytes.
func decodeSource(src providers.SourceImage) (image.Image, error) {
	var (
		cfg image.Config
		err error
		pic image.Image
	)

	switch src.Format {
	case "png":
		cfg, err = png.DecodeConfig(bytes.NewReader(src.Data))
	case "jpeg":
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(src.Data))
	case "webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(src.Data))
	default:
		return nil, errors.New("the format is not one of PNG, JPEG or WebP")
	}

	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > maxEditPixels {
		return nil, errors.New("the picture is not readable or is too large")
	}

	switch src.Format {
	case "png":
		pic, err = png.Decode(bytes.NewReader(src.Data))
	case "jpeg":
		pic, err = jpeg.Decode(bytes.NewReader(src.Data))
	default:
		pic, err = webp.Decode(bytes.NewReader(src.Data))
	}

	return pic, err
}

// retouchOps are the operations of the batch that puts the result in the document: the file replaces the source
// of the layer and, for an outpaint, the box grows around the old picture so that it does not move.
func retouchOps(in *imageEditInput, hash string) []command.Operation {
	ops := []command.Operation{operation("layer.replace_source", map[string]any{"layer_id": in.LayerID, "asset": hash})}

	re := in.Retouch
	if in.Operation != provider.OperationOutpaintExpand || re == nil || re.Expand == nil || re.SrcW < 1 || re.SrcH < 1 {
		return ops
	}

	x, bx := re.Expand, re.Box
	sx, sy := bx[2], bx[3] // the box over the source: a pixel of the source is w/src_w pixels of the box wide

	grow := func(n, box, src int) int { return (2*n*box + src) / (2 * src) } // half up

	l, t := grow(x.Left, sx, re.SrcW), grow(x.Top, sy, re.SrcH)
	w := sx + l + grow(x.Right, sx, re.SrcW)
	h := sy + t + grow(x.Bottom, sy, re.SrcH)

	return append(ops, operation("layer.transform", map[string]any{
		"layer_id": in.LayerID, "x": bx[0] - l, "y": bx[1] - t, "w": w, "h": h,
	}))
}

// retouchWords are the prompt the origin of the file records: the person's, or the name of the operation.
func (in *imageEditInput) retouchWords() string {
	if in.Edit != nil && in.Edit.Prompt != "" {
		return in.Edit.Prompt
	}

	switch in.Operation {
	case provider.OperationMagicEraser:
		return retouchMagicEraser
	case provider.OperationUpscale:
		return retouchUpscale
	default:
		return retouchOutpaint
	}
}
