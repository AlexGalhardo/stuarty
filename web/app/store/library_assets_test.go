package store

import (
	"errors"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/service/assets"
)

// The files kept with no project: one row per owner and hash, removed by a timestamp, brought back by a new put,
// found by their library name, and kept out of the orphans the emptying of the trash deletes.
func TestLibraryAssetsRepo(t *testing.T) {
	s := testStore(t)

	if _, _, err := s.Assets().Upsert(ctx, service.AssetRow{
		Hash: "sha256:aa", SizeBytes: 1, OriginalName: "orig.mp4", IngestState: service.IngestReady,
		CreatedMs: 1, UpdatedMs: 1,
	}); err != nil {
		t.Fatal(err)
	}

	lib := s.AssetLibrary()

	if err := lib.PutLoose(
		ctx,
		assets.Loose{Owner: "", Hash: "sha256:aa", Name: "Harbour.mp4", Kind: "video", CreatedMs: 5},
	); err != nil {
		t.Fatal(err)
	}

	got, err := lib.GetLoose(ctx, "", "sha256:aa")
	if err != nil || got.Name != "Harbour.mp4" || got.Kind != "video" || got.CreatedMs != 5 {
		t.Fatalf("GetLoose = %+v, %v", got, err)
	}

	if _, err := lib.GetLoose(ctx, "bob", "sha256:aa"); !errors.Is(err, assets.ErrNotFound) {
		t.Errorf("another owner reads the row: %v", err)
	}

	// A second put of a file already kept changes nothing.
	if err := lib.PutLoose(ctx, assets.Loose{Owner: "", Hash: "sha256:aa", Name: "Other", CreatedMs: 9}); err != nil {
		t.Fatal(err)
	}

	if got, _ = lib.GetLoose(
		ctx,
		"",
		"sha256:aa",
	); got.Name != "Harbour.mp4" || got.CreatedMs != 5 ||
		got.Kind != "video" {
		t.Errorf("a repeated put changed the row: %+v", got)
	}

	if err := lib.SetLooseName(ctx, "", "sha256:aa", "Pier.mp4"); err != nil {
		t.Fatal(err)
	}

	if err := lib.Reindex(ctx, "", "sha256:aa"); err != nil {
		t.Fatal(err)
	}

	if hits := assetSearchOf(t, s, "pier*"); len(hits) != 1 {
		t.Errorf("the library name is not searched: %v", hits)
	}

	orphans, err := s.Assets().Unreferenced(ctx)
	if err != nil || len(orphans) != 0 {
		t.Fatalf("a kept file is an orphan: %+v, %v", orphans, err)
	}

	if err := lib.RemoveLoose(ctx, "bob", "sha256:aa", 7); !errors.Is(err, assets.ErrNotFound) {
		t.Errorf("another owner removes the row: %v", err)
	}

	if err := lib.RemoveLoose(ctx, "", "sha256:aa", 7); err != nil {
		t.Fatal(err)
	}

	if list, _ := lib.ListLoose(ctx, ""); len(list) != 0 {
		t.Errorf("a removed row is listed: %+v", list)
	}

	if orphans, _ = s.Assets().Unreferenced(ctx); len(orphans) != 1 {
		t.Errorf("a removed file is not an orphan: %+v", orphans)
	}

	if err := lib.PutLoose(
		ctx,
		assets.Loose{Owner: "", Hash: "sha256:aa", Name: "Back.mp4", CreatedMs: 11},
	); err != nil {
		t.Fatal(err)
	}

	if got, err = lib.GetLoose(ctx, "", "sha256:aa"); err != nil || got.Name != "Back.mp4" || got.CreatedMs != 11 {
		t.Errorf("a removed file did not come back with the new put: %+v, %v", got, err)
	}
}
