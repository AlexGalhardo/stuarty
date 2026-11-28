package servicetest

import (
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// SDD-011 section 14.13: a generated file is always kept in the library of the owner, so it stays in the library
// when the project lets go of it (epic 106 review).
func TestImageGenerate_TheFileStaysInTheLibraryWhenTheProjectLetsGo(t *testing.T) {
	t.Parallel()

	g := newGenEnv(t, mediaCfg{})
	g.setPrice(imageModel, "image", 40_000)

	job, err := g.image(1, "A lighthouse at night")
	if err != nil {
		t.Fatal(err)
	}

	if aerr := g.approve(job.ApprovalID); aerr != nil {
		t.Fatal(aerr)
	}

	done := g.jobOf(job.JobID)
	if done.State != service.JobSucceeded || done.Result == nil || done.Result.Generated == nil ||
		len(done.Result.Generated.Items) != 1 {
		t.Fatalf("job = %+v", done)
	}

	hash := done.Result.Generated.Items[0].Hash
	ctx := g.as(token)

	unlinked, uerr := g.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash, ProjectID: g.prj})
	if uerr != nil || !unlinked.InLibrary || unlinked.Allocations != 0 {
		t.Fatalf("unlink from the project = %+v, %v", unlinked, uerr)
	}

	got, err := g.svc.AssetGet(ctx, service.AssetRef{Hash: hash})
	if err != nil || !got.LibraryOnly || got.Origin.Kind != "generated" {
		t.Fatalf("the generated file left the library with the project: %+v, %v", got, err)
	}
}
