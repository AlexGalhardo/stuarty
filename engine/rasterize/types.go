package rasterize

import (
	"errors"

	"github.com/AlexGalhardo/stuarty/engine/bitmap"
)

// Bitmap is a rendered bitmap and its metrics.
type Bitmap = bitmap.Bitmap

// Kinds of plan.BitmapSpec.
const (
	KindText    = "text"
	KindCaption = "caption"
	KindShape   = "shape"
	KindStrokes = "strokes"
)

// Shapes of plan.ShapeSpec (SDD-001 section 3.6).
const (
	ShapeRect        = "rect"
	ShapeRoundedRect = "rounded_rect"
	ShapeEllipse     = "ellipse"

	// The shapes of an image document (SDD-021 section 3.3), numbered 3 to 11 in the request (SDD-013 section 4.2.1).
	ShapePolygon     = "polygon"
	ShapeStar        = "star"
	ShapeArrow       = "arrow"
	ShapeLine        = "line"
	ShapeFrameArch   = "frame_arch"
	ShapeFrameCircle = "frame_circle"
	ShapeFrameStar   = "frame_star"
	ShapeFrameBadge  = "frame_badge"
	ShapeFrameDevice = "frame_device"
)

// Alignments of plan.ResolvedStyle.
const (
	AlignLeft   = "left"
	AlignCenter = "center"
	AlignRight  = "right"
)

// ErrInvalidSpec is returned for a spec the rasterizer cannot draw.
var ErrInvalidSpec = errors.New("raster: invalid spec")

// MaxPixels bounds the size of a bitmap: a 4x oversampled 1080 by 1920 frame
// is 33 million pixels, which is also the largest bitmap a text can need.
const MaxPixels = 4096 * 8192
