package asset

import (
	"cmp"
	"slices"
	"strings"
)

// The kinds of target an allocation names (SDD-011 section 14.13).
const (
	TargetTimeline       = "timeline"        // a timeline of a project holds the file
	TargetImage          = "image"           // an image document uses the file in a layer or an adjustment
	TargetProjectPending = "project_pending" // a project holds the file as an import not yet added to a timeline
	TargetPublication    = "publication"     // reserved: a publication uses the file as its thumbnail
)

// Allocation is one place where a file is used: the project (empty for an image, which belongs to none), the
// kind of target and the target with its title.
type Allocation struct {
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	TargetKind  string `json:"target_kind"`
	TargetID    string `json:"target_id"`
	TargetTitle string `json:"target_title"`
}

var targetOrder = map[string]int{TargetTimeline: 0, TargetProjectPending: 1, TargetImage: 2, TargetPublication: 3}

// Allocations sorts the places a file is used by project, then kind, then title and id, and keeps each place
// once. A file that is used nowhere is "Library only": the result is empty and never nil.
func Allocations(in []Allocation) []Allocation {
	out := slices.Clone(in)
	if out == nil {
		out = []Allocation{}
	}

	slices.SortFunc(out, func(a, b Allocation) int {
		return cmp.Or(
			strings.Compare(a.ProjectID, b.ProjectID),
			cmp.Compare(targetOrder[a.TargetKind], targetOrder[b.TargetKind]),
			strings.Compare(a.TargetTitle, b.TargetTitle),
			strings.Compare(a.TargetID, b.TargetID),
		)
	})

	return slices.CompactFunc(out, func(a, b Allocation) bool {
		return a.ProjectID == b.ProjectID && a.TargetKind == b.TargetKind && a.TargetID == b.TargetID
	})
}

// LibraryOnly says a file is used nowhere.
func LibraryOnly(allocations []Allocation) bool { return len(allocations) == 0 }

// ImportPlan is what an import does with the file once the person has answered the question "keep a copy in the
// library?".
type ImportPlan struct {
	KeepInLibrary bool   // a row of library_assets is written
	ProjectID     string // the project the file is linked to; empty for a file that only enters the library
}

// PlanImport decides an import from the answer (nil means yes, the default) and the project of the call. A file
// that is not kept in the library must be used by a project, or it would be stored for nobody.
func PlanImport(saveToLibrary *bool, projectID string) (ImportPlan, *RuleError) {
	keep := saveToLibrary == nil || *saveToLibrary
	if !keep && projectID == "" {
		return ImportPlan{}, &RuleError{
			Path: "project_id", Reason: "project_required",
			Detail: "a file that is not kept in the library needs the project that uses it",
		}
	}

	return ImportPlan{KeepInLibrary: keep, ProjectID: projectID}, nil
}
