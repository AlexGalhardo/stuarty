package asset

import "testing"

func TestAllocationsSortsAndDeduplicates(t *testing.T) {
	in := []Allocation{
		{ProjectID: "prj_b", TargetKind: TargetTimeline, TargetID: "prj_t2", TargetTitle: "Zed"},
		{ProjectID: "prj_a", TargetKind: TargetProjectPending, TargetID: "ast_1", TargetTitle: "clip"},
		{ProjectID: "prj_a", TargetKind: TargetTimeline, TargetID: "prj_t1", TargetTitle: "Main Cut"},
		{ProjectID: "prj_a", TargetKind: TargetTimeline, TargetID: "prj_t1", TargetTitle: "Main Cut"},
		{TargetKind: TargetImage, TargetID: "img_1", TargetTitle: "Cover"},
	}

	got := Allocations(in)
	if len(got) != 4 {
		t.Fatalf("got %d allocations, want 4: %+v", len(got), got)
	}

	want := []string{"img_1", "prj_t1", "ast_1", "prj_t2"}
	for i, id := range want {
		if got[i].TargetID != id {
			t.Fatalf("position %d is %s, want %s", i, got[i].TargetID, id)
		}
	}

	if len(in) != 5 {
		t.Fatal("the input was changed")
	}
}

func TestAllocationsOfNothingIsLibraryOnly(t *testing.T) {
	got := Allocations(nil)
	if got == nil || !LibraryOnly(got) {
		t.Fatalf("got %#v, want an empty non-nil list", got)
	}
}

func TestPlanImport(t *testing.T) {
	no, yes := false, true

	cases := []struct {
		name    string
		save    *bool
		project string
		keep    bool
		reason  string
	}{
		{"default keeps", nil, "", true, ""},
		{"explicit yes", &yes, "prj_a", true, ""},
		{"only here with a project", &no, "prj_a", false, ""},
		{"only here with no project", &no, "", false, "project_required"},
	}

	for _, c := range cases {
		plan, err := PlanImport(c.save, c.project)
		if c.reason != "" {
			if err == nil || err.Reason != c.reason || err.Path != "project_id" {
				t.Fatalf("%s: got %v, want reason %s", c.name, err, c.reason)
			}

			continue
		}

		if err != nil || plan.KeepInLibrary != c.keep || plan.ProjectID != c.project {
			t.Fatalf("%s: got %+v %v", c.name, plan, err)
		}
	}
}
