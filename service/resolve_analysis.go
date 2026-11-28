package service

import (
	"context"
	"encoding/json"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/timeline"
	"github.com/AlexGalhardo/stuarty/core/videoanalysis"
)

// analysisWanted is what an operation needs of the stored analyses.
type analysisWanted struct {
	ItemID       string          `json:"item_id"`
	SourceItemID string          `json:"source_item_id"`
	Track        string          `json:"track"`
	Enabled      *bool           `json:"enabled"`
	Resolved     json.RawMessage `json:"resolved"`
}

// resolveVideoAnalysis fills resolved.track of clip.set_stabilization, item.attach_track and clip.auto_color with
// the analysis of the clip's asset that covers the range the clip plays (SDD-004 section 3.19). It starts no
// job: without an analysis the batch fails with E_INVALID_STATE and the job to run.
func (s *svc) resolveVideoAnalysis(
	ctx context.Context,
	tx Tx,
	doc *timeline.Document,
	op *command.Operation,
	index int,
) (json.RawMessage, error) {
	var w analysisWanted

	if err := json.Unmarshal(op.Args, &w); err != nil {
		return nil, nil //nolint:nilnil,nilerr // malformed: the command answers
	}

	if len(w.Resolved) > 0 || w.Enabled != nil && !*w.Enabled {
		return nil, nil //nolint:nilnil // supplied or switched off: the command answers
	}

	want, clipID := videoanalysis.AnalysisStabilize, w.ItemID

	switch op.Op {
	case "item.attach_track":
		want, clipID = videoanalysis.AnalysisTrack, w.SourceItemID
	case "clip.auto_color":
		want = videoanalysis.AnalysisColor
	}

	it, ok := doc.Items[clipID]
	if !ok {
		return nil, nil //nolint:nilnil // the command answers E_NOT_FOUND
	}

	asset, ok := doc.Assets[it.Asset]
	if !ok {
		return nil, nil //nolint:nilnil // the command answers E_NOT_FOUND
	}

	fps := doc.Settings.FPS
	if fps.Num < 1 || fps.Den < 1 || it.Speed.Num < 1 || it.Speed.Den < 1 {
		return nil, nil //nolint:nilnil // the command reports it
	}

	arts, err := tx.Assets().Artifacts(ctx, asset.Hash)
	if err != nil {
		return nil, asError(err)
	}

	from := int(int64(it.SourceIn) * 1000 * int64(fps.Den) / int64(fps.Num))
	to := int(int64(it.SourceIn+it.Duration*it.Speed.Num/it.Speed.Den) * 1000 * int64(fps.Den) / int64(fps.Num))

	// An analysis may stop a sample short of the end of the clip.
	const slack = 1000

	var best *videoanalysis.Artifact

	bestAt := int64(-1)

	for i := range arts {
		if arts[i].Kind != analysisKind || arts[i].Ext != "json" || w.Track != "" && arts[i].Variant != w.Track {
			continue
		}

		raw := s.readArtifact(arts[i:i+1], analysisKind, arts[i].Variant)

		var a videoanalysis.Artifact
		if raw == nil || json.Unmarshal(raw, &a) != nil || a.Validate() != nil || a.Analysis != want {
			continue
		}

		covers := a.StartMS <= from+slack && a.EndMS+slack >= to
		if want == videoanalysis.AnalysisColor {
			covers = a.StartMS < to && a.EndMS > from
		}

		if covers && arts[i].CreatedMs > bestAt {
			best, bestAt = &a, arts[i].CreatedMs
		}
	}

	if best == nil {
		return nil, notAnalysed(index, asset.ID, "the "+want+" analysis of the range the clip plays",
			"run job_start with kind video_analysis, analysis "+want+" for the asset (and, for a track, the box), "+
				"covering the clip's source range")
	}

	out, merr := json.Marshal(command.ResolvedAnalysis{Track: *best})
	if merr != nil {
		return nil, internalError()
	}

	return out, nil
}
