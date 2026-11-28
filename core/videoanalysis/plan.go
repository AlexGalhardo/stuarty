package videoanalysis

import (
	"math"
	"sort"
)

// Layout says how a clip is drawn in the frame (SDD-004 §3.4), the numbers a stabilization needs: K is the
// project pixels that one pixel of the source takes, SrcW the source width in its own pixels, DrawW and DrawH
// the drawn size of the cropped clip and FrameW and FrameH the project frame.
type Layout struct {
	K              float64
	SrcW           float64
	DrawW, DrawH   float64
	FrameW, FrameH float64
}

// StabilizeInput is what the stabilization of a clip needs (SDD-004 §3.19).
type StabilizeInput struct {
	Camera []CameraSample
	// AssetMS is the instant of the asset that each frame of the clip shows, one entry per frame.
	AssetMS []int
	// FPS is the frame rate of the project.
	FPS        float64
	Layout     Layout
	Smoothness int
	MaxCropPct int
}

// Stabilization is the compensation of every frame of the clip: the pixels to move the picture along x and y
// and the degrees to turn it, and the constant enlargement that hides the borders.
type Stabilization struct {
	DX, DY, Rot []float64
	Zoom        float64
}

// SampleCamera is the motion of the camera at ms: linear between samples and held at the ends.
func SampleCamera(cam []CameraSample, ms int) (dx, dy, rot float64) {
	i := sort.Search(len(cam), func(i int) bool { return cam[i].TMS > ms })
	switch {
	case i == 0:
		return float64(cam[0].DX), float64(cam[0].DY), float64(cam[0].Rot)
	case i == len(cam):
		l := cam[len(cam)-1]
		return float64(l.DX), float64(l.DY), float64(l.Rot)
	}

	a, b := cam[i-1], cam[i]
	f := float64(ms-a.TMS) / float64(b.TMS-a.TMS)

	return lerp(
			float64(a.DX),
			float64(b.DX),
			f,
		), lerp(
			float64(a.DY),
			float64(b.DY),
			f,
		), lerp(
			float64(a.Rot),
			float64(b.Rot),
			f,
		)
}

// SamplePath is the centre of the box at ms in ten-thousandths of the frame: linear between samples, held at
// the ends.
func SamplePath(path []PathSample, ms int) (x, y float64) {
	i := sort.Search(len(path), func(i int) bool { return path[i].TMS > ms })
	switch {
	case i == 0:
		return float64(path[0].X), float64(path[0].Y)
	case i == len(path):
		l := path[len(path)-1]
		return float64(l.X), float64(l.Y)
	}

	a, b := path[i-1], path[i]
	f := float64(ms-a.TMS) / float64(b.TMS-a.TMS)

	return lerp(float64(a.X), float64(b.X), f), lerp(float64(a.Y), float64(b.Y), f)
}

func lerp(a, b, f float64) float64 { return a + (b-a)*f }

// Stabilize computes the compensation of every frame (SDD-004 §3.19). It is deterministic: the same input gives
// the same numbers.
func Stabilize(in *StabilizeInput) Stabilization {
	n := len(in.AssetMS)
	raw := [3][]float64{make([]float64, n), make([]float64, n), make([]float64, n)}

	for i, ms := range in.AssetMS {
		raw[0][i], raw[1][i], raw[2][i] = SampleCamera(in.Camera, ms)
	}

	radius := int(math.Round(float64(in.Smoothness) * in.FPS / 100))

	var smooth [3][]float64
	for k := range smooth {
		smooth[k] = movingMean(raw[k], radius)
	}

	px := in.Layout.K * in.Layout.SrcW / Unit
	comp := Stabilization{DX: make([]float64, n), DY: make([]float64, n), Rot: make([]float64, n), Zoom: 1}

	for i := range n {
		comp.DX[i] = (smooth[0][i] - raw[0][i]) * px
		comp.DY[i] = (smooth[1][i] - raw[1][i]) * px
		comp.Rot[i] = (smooth[2][i] - raw[2][i]) / 1000
	}

	capZoom := 1 + float64(in.MaxCropPct)/100
	if requiredZoom(&comp, 1, &in.Layout) > capZoom {
		lo, hi := 0, 1024 // the largest k in 1/1024 that fits
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if requiredZoom(&comp, float64(mid)/1024, &in.Layout) <= capZoom {
				lo = mid
			} else {
				hi = mid - 1
			}
		}

		k := float64(lo) / 1024
		for i := range n {
			comp.DX[i], comp.DY[i], comp.Rot[i] = comp.DX[i]*k, comp.DY[i]*k, comp.Rot[i]*k
		}
	}

	comp.Zoom = math.Ceil(max(requiredZoom(&comp, 1, &in.Layout), 1)*1000) / 1000
	if comp.Zoom > capZoom {
		comp.Zoom = capZoom
	}

	return comp
}

// movingMean is the mean of v over the frames i-r to i+r, the window shortened near the ends so that it stays
// inside v.
func movingMean(v []float64, r int) []float64 {
	out := make([]float64, len(v))
	if r <= 0 {
		copy(out, v)
		return out
	}

	pre := make([]float64, len(v)+1)
	for i, x := range v {
		pre[i+1] = pre[i] + x
	}

	for i := range v {
		w := min(r, i, len(v)-1-i)
		out[i] = (pre[i+w+1] - pre[i-w]) / float64(2*w+1)
	}

	return out
}

// requiredZoom is the least z >= 1 for which the four corners of the frame stay inside the clip drawn z times
// larger after the compensation scaled by k.
func requiredZoom(c *Stabilization, k float64, l *Layout) float64 {
	z := 1.0
	hw, hh := l.FrameW/2, l.FrameH/2

	for i := range c.DX {
		th := c.Rot[i] * k * math.Pi / 180
		cs, sn := math.Cos(th), math.Sin(th)

		for _, sx := range [2]float64{-1, 1} {
			for _, sy := range [2]float64{-1, 1} {
				x, y := sx*hw-c.DX[i]*k, sy*hh-c.DY[i]*k
				u, v := x*cs+y*sn, -x*sn+y*cs
				z = max(z, 2*math.Abs(u)/l.DrawW, 2*math.Abs(v)/l.DrawH)
			}
		}
	}

	return z
}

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

// Pose is how the source clip is drawn at one frame: the centre of its picture in the project (CX, CY), the
// project pixels per source pixel (K), the rotation in degrees clockwise and the crop in source pixels.
type Pose struct {
	CX, CY, K, Rot             float64
	CropX, CropY, CropW, CropH float64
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

// Attach is the position of the item at every frame: the tracked point as the clip draws it plus the offset.
func Attach(in *AttachInput) (x, y []float64) {
	n := len(in.AssetMS)
	x, y = make([]float64, n), make([]float64, n)

	for i, ms := range in.AssetMS {
		fx, fy := SamplePath(in.Path, ms)
		p := in.Pose[i]
		u := (fx/Unit*in.SrcW - p.CropX - p.CropW/2) * p.K
		v := (fy/Unit*in.SrcH - p.CropY - p.CropH/2) * p.K
		th := p.Rot * math.Pi / 180
		cs, sn := math.Cos(th), math.Sin(th)
		x[i] = p.CX + u*cs - v*sn + in.OffsetX
		y[i] = p.CY + u*sn + v*cs + in.OffsetY
	}

	return x, y
}
