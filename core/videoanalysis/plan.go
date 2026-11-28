package videoanalysis

import (
	"math"
	"sort"
)

// SamplePath is the centre of the box at ms in ten-thousandths of the frame and its size in thousandths of the one
// it had when it was drawn: linear between samples, held at the ends.
func SamplePath(path []PathSample, ms int) (x, y, scale float64) {
	i := sort.Search(len(path), func(i int) bool { return path[i].TMS > ms })
	switch {
	case i == 0:
		return float64(path[0].X), float64(path[0].Y), float64(path[0].Scale)
	case i == len(path):
		l := path[len(path)-1]
		return float64(l.X), float64(l.Y), float64(l.Scale)
	}

	a, b := path[i-1], path[i]
	f := float64(ms-a.TMS) / float64(b.TMS-a.TMS)

	return lerp(float64(a.X), float64(b.X), f), lerp(float64(a.Y), float64(b.Y), f),
		lerp(float64(a.Scale), float64(b.Scale), f)
}

func lerp(a, b, f float64) float64 { return a + (b-a)*f }

// Simplify keeps the fewest frames of v whose straight lines stay within a tolerance (Ramer-Douglas-Peucker),
// raising the tolerance, starting at tol and doubling, until at most maxPoints remain. It returns the kept
// frame indexes, in order and always with the first and the last, and the largest error of the lines.
func Simplify(v []float64, tol float64, maxPoints int) (keep []int, maxErr float64) {
	n := len(v)
	if n <= 2 {
		for i := range n {
			keep = append(keep, i)
		}

		return keep, 0
	}

	for {
		mark := make([]bool, n)
		mark[0], mark[n-1] = true, true
		rdp(v, 0, n-1, tol, mark)

		keep = keep[:0]

		for i, m := range mark {
			if m {
				keep = append(keep, i)
			}
		}

		if len(keep) <= maxPoints || tol > 1e9 {
			break
		}

		tol *= 2
	}

	for s := 1; s < len(keep); s++ {
		a, b := keep[s-1], keep[s]
		for i := a; i <= b; i++ {
			f := float64(i-a) / float64(b-a)
			maxErr = max(maxErr, math.Abs(lerp(v[a], v[b], f)-v[i]))
		}
	}

	return keep, maxErr
}

func rdp(v []float64, a, b int, tol float64, mark []bool) {
	type seg struct{ a, b int }

	stack := []seg{{a, b}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		worst, at := 0.0, -1

		for i := s.a + 1; i < s.b; i++ {
			f := float64(i-s.a) / float64(s.b-s.a)
			if d := math.Abs(lerp(v[s.a], v[s.b], f) - v[i]); d > worst {
				worst, at = d, i
			}
		}

		if at >= 0 && worst > tol {
			mark[at] = true
			stack = append(stack, seg{s.a, at}, seg{at, s.b})
		}
	}
}

// Pose is how a clip is drawn at one frame: the centre of its picture in the project (CX, CY), the project pixels
// per source pixel (K), the rotation in degrees clockwise, the crop in source pixels and the flips.
type Pose struct {
	CX, CY, K, Rot             float64
	CropX, CropY, CropW, CropH float64
	FlipX, FlipY               bool
}

// Point is where a point of the source frame (in source pixels) is drawn in the project.
func (p *Pose) Point(sx, sy float64) (x, y float64) {
	u, v := (sx-p.CropX-p.CropW/2)*p.K, (sy-p.CropY-p.CropH/2)*p.K

	if p.FlipX {
		u = -u
	}

	if p.FlipY {
		v = -v
	}

	sn, cs := math.Sincos(p.Rot * math.Pi / 180)

	return p.CX + u*cs - v*sn, p.CY + u*sn + v*cs
}

// Fraction is the place of a point of the project in the drawn rectangle of the clip, 0 to 1 inside it: the frame
// of a mask, which a flip does not mirror (SDD-004 §3.9).
func (p *Pose) Fraction(x, y float64) (fx, fy float64) {
	sn, cs := math.Sincos(p.Rot * math.Pi / 180)
	u, v := x-p.CX, y-p.CY

	return (u*cs+v*sn)/(p.CropW*p.K) + 0.5, (-u*sn+v*cs)/(p.CropH*p.K) + 0.5
}

// AttachInput is what the attachment of an item to a tracked path needs (SDD-004 §3.19).
type AttachInput struct {
	Path []PathSample
	// AssetMS and Pose are the instant of the asset and the pose of the source clip at each frame of the item,
	// already held at the first and the last frame of the clip.
	AssetMS    []int
	Pose       []Pose
	SrcW, SrcH float64
	OffsetX    float64
	OffsetY    float64
}

// Attach is, at every frame of the item, the tracked point as the clip draws it plus the offset, and how large the
// object is drawn, 1 at the first frame.
func Attach(in *AttachInput) (x, y, size []float64) {
	n := len(in.AssetMS)
	x, y, size = make([]float64, n), make([]float64, n), make([]float64, n)

	for i, ms := range in.AssetMS {
		fx, fy, scale := SamplePath(in.Path, ms)
		x[i], y[i] = in.Pose[i].Point(fx/Unit*in.SrcW, fy/Unit*in.SrcH)
		x[i], y[i] = x[i]+in.OffsetX, y[i]+in.OffsetY
		size[i] = scale * in.Pose[i].K
	}

	for i := n - 1; i >= 0; i-- {
		size[i] /= size[0]
	}

	return x, y, size
}
