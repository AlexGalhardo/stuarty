package servicetest

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
	"github.com/AlexGalhardo/stuarty/engine/analysis"
	"github.com/AlexGalhardo/stuarty/engine/ingest"
	"github.com/AlexGalhardo/stuarty/service"
)

// stubAnalyzer needs no FFmpeg: a camera that shakes, a box that crosses the frame, levels with a blue cast.
type stubAnalyzer struct {
	calls atomic.Int64
	last  atomic.Pointer[analysis.Input]
}

func (s *stubAnalyzer) Analyze(_ context.Context, in *analysis.Input) (*videoanalysis.Artifact, error) {
	s.calls.Add(1)
	s.last.Store(in)

	a := &videoanalysis.Artifact{
		Version: videoanalysis.Version, Analysis: in.Analysis, Provider: videoanalysis.Provider,
		Source:  videoanalysis.Source{Width: in.SrcW, Height: in.SrcH},
		StartMS: in.StartMS, EndMS: in.EndMS, Rate: in.Rate,
	}

	for i := range in.Frames() {
		ms := in.StartMS + i*1000*in.Rate.Den/in.Rate.Num

		switch in.Analysis {
		case videoanalysis.AnalysisStabilize:
			a.Camera = append(a.Camera, videoanalysis.CameraSample{TMS: ms, DX: i * 20, DY: (i % 3) * 30})
		case videoanalysis.AnalysisTrack:
			a.Box, a.AtMS = in.Box, in.AtMS
			a.Path = append(
				a.Path,
				videoanalysis.PathSample{TMS: ms, X: min(2000+i*100, 8000), Y: 5000, Scale: 1000, Score: 900},
			)
		}
	}

	if in.Analysis == videoanalysis.AnalysisColor {
		a.Levels = &videoanalysis.ColorLevels{
			Samples: 1000, R: videoanalysis.Levels{P1: 10, P50: 100, P99: 200},
			G: videoanalysis.Levels{P1: 16, P50: 128, P99: 235}, B: videoanalysis.Levels{P1: 30, P50: 160, P99: 250},
		}
	}

	return a, nil
}

func (m *mediaEnv) analysisJob(project, asset, args string) (*service.Job, error) {
	return m.svc.JobStart(m.as(ui), service.JobStartRequest{
		ProjectID: project, Kind: service.JobVideoAnalysis,
		Args: []byte(fmt.Sprintf(`{"asset_id":%q,%s}`, asset, args)),
	})
}

func TestVideoAnalysisJobsStoreOnceAndFeedTheCommands(t *testing.T) {
	an := &stubAnalyzer{}
	m := newMediaEnv(t, mediaCfg{analyzer: an})
	project, clip, _, hash := m.speechProject()
	asset := m.projectAssetOf(project, hash)

	// Before the job each command names the job to run, and starts nothing.
	for _, o := range []command.Operation{
		op("clip.set_stabilization", fmt.Sprintf(`{"item_id":%q}`, clip)),
		op("clip.auto_color", fmt.Sprintf(`{"item_id":%q}`, clip)),
	} {
		_, err := m.svc.Edit(m.as(ui), service.EditRequest{
			ProjectID: project, BaseRevision: m.head(project).Revision, Operations: []command.Operation{o},
		})
		if code(err) != "E_INVALID_STATE" || !strings.Contains(err.Error(), " analysis of ") || an.calls.Load() != 0 {
			t.Fatalf("%s before the job = %v (analyzer ran %d times)", o.Op, err, an.calls.Load())
		}
	}

	job, err := m.analysisJob(project, asset, `"analysis":"stabilize"`)
	if err != nil || job.State != service.JobSucceeded || job.Result == nil || job.Result.VideoAnalysis == nil ||
		job.Result.VideoAnalysis.Analysis != "stabilize" || job.Result.VideoAnalysis.Samples < 10 {
		t.Fatalf("job = %+v, %v", job, err)
	}

	if again, err := m.analysisJob(project, asset, `"analysis":"stabilize"`); err != nil ||
		again.State != service.JobSucceeded || an.calls.Load() != 1 {
		t.Errorf("second job = %+v, %v; analyzer ran %d times, want 1", again, err, an.calls.Load())
	}

	res := m.mustEdit(ui, project, m.head(project).Revision,
		op("clip.set_stabilization", fmt.Sprintf(`{"item_id":%q,"smoothness":80}`, clip)))
	if len(res.Diff) == 0 {
		t.Errorf("the stabilization changed nothing: %+v", res)
	}

	if stored := storedOps(t, m, project, res.Revision); len(stored) != 1 ||
		!strings.Contains(
			string(stored[0].Args),
			`"resolved"`,
		) || !strings.Contains(string(stored[0].Args), `"camera"`) {
		t.Errorf("the stored operation has no resolved analysis: %s", stored[0].Args)
	}

	// A track of a box, then the colour, each feeds its own command.
	if job, err = m.analysisJob(
		project,
		asset,
		`"analysis":"track","box":{"x":2000,"y":4000,"width":1000,"height":1000}`,
	); err != nil ||
		job.State != service.JobSucceeded ||
		job.Result.VideoAnalysis.Track == "" {
		t.Fatalf("track job = %+v, %v", job, err)
	}

	if job, err = m.analysisJob(project, asset, `"analysis":"color"`); err != nil || job.State != service.JobSucceeded {
		t.Fatalf("color job = %+v, %v", job, err)
	}

	res = m.mustEdit(ui, project, m.head(project).Revision, op("clip.auto_color", fmt.Sprintf(`{"item_id":%q}`, clip)))
	if len(res.Diff) == 0 {
		t.Errorf("the auto colour changed nothing: %+v", res)
	}
}

// TestVideoAnalysisSamplesThePicturesOfTheVideo: the camera is measured on every picture up to 30 a second, from the
// start of a picture, and a blur region and a text follow a track of the same asset.
func TestVideoAnalysisSamplesThePicturesOfTheVideo(t *testing.T) {
	an := &stubAnalyzer{}
	m := newMediaEnv(t, mediaCfg{analyzer: an})
	project, clip, _, hash := m.speechProject()
	asset := m.projectAssetOf(project, hash)

	if job, err := m.analysisJob(project, asset, `"analysis":"stabilize","start_ms":50`); err != nil ||
		job.State != service.JobSucceeded || job.Result.VideoAnalysis.FPS != 30 {
		t.Fatalf("job = %+v, %v", job, err)
	}

	if in := an.last.Load(); in.StartMS != 33 || in.Rate.Num != 30 || in.Rate.Den != 1 {
		t.Errorf("analysed from %d ms at %v, want 33 (the picture on screen at 50) at 30", in.StartMS, in.Rate)
	}

	if job, err := m.analysisJob(project, asset, `"analysis":"stabilize","fps":12`); err != nil ||
		job.State != service.JobSucceeded || an.last.Load().Rate.Num != 10 {
		t.Errorf("at most 12 of 30 pictures = %+v (rate %v), %v; want 10", job, an.last.Load().Rate, err)
	}

	if job, err := m.analysisJob(project, asset,
		`"analysis":"track","box":{"x":2000,"y":4000,"width":1000,"height":1000}`); err != nil ||
		job.State != service.JobSucceeded {
		t.Fatalf("track job = %+v, %v", job, err)
	}

	res := m.mustEdit(ui, project, m.head(project).Revision,
		op("clip.blur_region", fmt.Sprintf(
			`{"item_id":%q,"x":0.2,"y":0.4,"width":0.1,"height":0.1,"new_id":"itm_b1b1b1b1b1"}`, clip)),
		op("item.attach_track", fmt.Sprintf(`{"item_id":"itm_b1b1b1b1b1","source_item_id":%q}`, clip)))

	if d := fmt.Sprint(res.Diff); !strings.Contains(d, "mask_x") {
		t.Errorf("the region does not follow the object: %s", d)
	}
}

// TestVideoAnalysisReadsTheLevelsOfAPicture: a still picture has levels, whatever the range, and no motion.
func TestVideoAnalysisReadsTheLevelsOfAPicture(t *testing.T) {
	an := &stubAnalyzer{}

	var m *mediaEnv

	m = newMediaEnv(
		t,
		mediaCfg{analyzer: an, ingest: func(ctx context.Context, in ingest.Input) (*ingest.Result, error) {
			res, err := m.fakeIngest(ctx, in)
			if err != nil {
				return nil, err
			}

			res.Kind, res.Facts = ingest.KindImage, ingest.Facts{Width: 64, Height: 48}
			res.Summary = &ingest.Summary{Version: 1, Kind: ingest.KindImage}

			return res, nil
		}},
	)
	project, track := m.withTrack()
	asset := m.importOne(project, m.write("photo.png", string(editPNG(64, 48, false)))).Assets[0].AssetID

	if _, err := m.analysisJob(project, asset, `"analysis":"stabilize"`); code(err) != "E_INVALID_STATE" {
		t.Errorf("the motion of a picture = %v, want E_INVALID_STATE", err)
	}

	if job, err := m.analysisJob(project, asset, `"analysis":"color","start_ms":4000,"end_ms":9000`); err != nil ||
		job.State != service.JobSucceeded {
		t.Fatalf("job = %+v, %v", job, err)
	}

	if in := an.last.Load(); in.StartMS != 0 || in.Rate != analysis.StillRate {
		t.Errorf("analysed from %d ms at %v", in.StartMS, in.Rate)
	}

	added := m.mustEdit(ui, project, m.head(project).Revision, op(
		"clip.add", fmt.Sprintf(`{"track_id":%q,"asset_id":%q,"start":"0s","duration":"2s"}`, track, asset),
	))

	res := m.mustEdit(
		ui,
		project,
		added.Revision,
		op("clip.auto_color", fmt.Sprintf(`{"item_id":%q}`, added.Created[0])),
	)
	if len(res.Diff) == 0 {
		t.Errorf("the auto colour changed nothing: %+v", res)
	}
}

func TestVideoAnalysisRefusesBadArguments(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{analyzer: &stubAnalyzer{}})
	project, _, _, hash := m.speechProject()
	asset := m.projectAssetOf(project, hash)

	for name, args := range map[string]string{
		"no analysis":         `"fps":5`,
		"unknown analysis":    `"analysis":"blur"`,
		"track without a box": `"analysis":"track"`,
		"box on stabilize":    `"analysis":"stabilize","box":{"x":0,"y":0,"width":10,"height":10}`,
		"box out of frame":    `"analysis":"track","box":{"x":9000,"y":0,"width":2000,"height":10}`,
		"fps too high":        `"analysis":"stabilize","fps":31`,
		"empty range":         `"analysis":"stabilize","start_ms":1500,"end_ms":1000`,
	} {
		if _, err := m.analysisJob(project, asset, args); code(err) != "E_VALIDATION" {
			t.Errorf("%s: err = %v, want E_VALIDATION", name, err)
		}
	}

	if _, err := m.analysisJob(project, "ast_zzzzzzzzzz", `"analysis":"color"`); code(err) != "E_NOT_FOUND" {
		t.Errorf("unknown asset: err = %v", err)
	}
}
