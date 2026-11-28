package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AlexGalhardo/stuarty/core/asset"
	"github.com/AlexGalhardo/stuarty/service/assets"
	"github.com/AlexGalhardo/stuarty/service/textview"
)

// maxAllocationImages bounds the image documents read to find where a file is used.
const maxAllocationImages = 200

// allocationsOf is every place the file is used, for the caller: the timelines and the pending imports of the
// projects that hold it, and the image documents that use it (SDD-011 section 14.13). The grouping and the order
// are core/asset.Allocations; here only the rows are read.
func (s *svc) allocationsOf(ctx context.Context, c Caller, h *assets.Held) []asset.Allocation {
	names := s.useNames(ctx, h)
	titles := map[string]map[string]string{}

	timelineTitle := func(projectID, timelineID string) string {
		byID, ok := titles[projectID]
		if !ok {
			byID = map[string]string{}

			if refs, err := s.store.Productions().ActiveTimelines(ctx, projectID); err == nil {
				for _, r := range refs {
					byID[r.TimelineID] = r.Title
				}
			}

			titles[projectID] = byID
		}

		return byID[timelineID]
	}

	var out []asset.Allocation

	for _, hd := range h.Holdings {
		a := asset.Allocation{ProjectID: hd.ProjectID, ProjectName: names[hd.ProjectID]}

		if hd.Pending {
			a.TargetKind, a.TargetID, a.TargetTitle = asset.TargetProjectPending, hd.AssetID, h.Name
		} else {
			a.TargetKind, a.TargetID, a.TargetTitle = asset.TargetTimeline, hd.TimelineID, timelineTitle(
				hd.ProjectID,
				hd.TimelineID,
			)
		}

		out = append(out, a)
	}

	out = append(out, s.imageAllocations(ctx, c, h.Hash)...)

	return asset.Allocations(out)
}

// imageAllocations finds the image documents of the caller that list the hash among their assets. A key limited
// to one project reaches no image (SDD-021 section 10), so it is told of none.
func (s *svc) imageAllocations(ctx context.Context, c Caller, hash string) []asset.Allocation {
	images := s.store.Images()
	if images == nil || c.ProjectID != "" {
		return nil
	}

	heads, err := images.List(
		ctx,
		ImageQuery{OwnerUserID: c.OwnerUserID, Limit: maxAllocationImages, Templates: "none"},
	)
	if err != nil {
		return nil
	}

	var out []asset.Allocation

	for i := range heads {
		if i == maxAllocationImages {
			break
		}

		row, gerr := images.Get(ctx, heads[i].ID)
		if gerr != nil {
			continue
		}

		var doc struct {
			Assets map[string]json.RawMessage `json:"assets"`
		}

		if json.Unmarshal(row.Document, &doc) != nil {
			continue
		}

		if _, uses := doc.Assets[hash]; uses {
			out = append(out, asset.Allocation{
				TargetKind: asset.TargetImage, TargetID: row.ID, TargetTitle: row.Name,
			})
		}
	}

	return out
}

// allocationsOfProject is the allocations of one project's use of a file.
func allocationsOfProject(all []asset.Allocation, projectID string) []asset.Allocation {
	out := []asset.Allocation{}

	for _, a := range all {
		if a.ProjectID == projectID {
			out = append(out, a)
		}
	}

	return out
}

// allocationsText says where a file is used, one line each, or that it is in the library only. The titles are
// untrusted text.
func allocationsText(all []asset.Allocation) string {
	if len(all) == 0 {
		return "\nlibrary only: no project or image uses the file"
	}

	var b strings.Builder

	for _, a := range all {
		fmt.Fprintf(&b, "\nused in %s %s %s", a.TargetKind, a.TargetID, textview.Quote(a.TargetTitle, 80))

		if a.ProjectID != "" {
			fmt.Fprintf(&b, " of project %s %s", a.ProjectID, textview.Quote(a.ProjectName, 80))
		}
	}

	return b.String()
}
