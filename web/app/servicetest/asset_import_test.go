package servicetest

import (
	"context"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/asset"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

func importedHash(t *testing.T, res *service.AssetImportResult, err error) string {
	t.Helper()

	if err != nil || res.Failed != 0 || len(res.Assets) != 1 || res.Assets[0].Hash == "" {
		t.Fatalf("import = %+v, %v", res, err)
	}

	return res.Assets[0].Hash
}

func upload(name, body string) service.AssetUploadRequest {
	return service.AssetUploadRequest{FileName: name, Body: strings.NewReader(body), Size: -1}
}

// Epic 106 acceptance 1 and 3: with no project at all a file goes into the library, is listed with no project and
// reads as library only, and linking it to a project shows where it is used.
func TestAssetImportWithNoProjectIsLibraryOnlyUntilALinkNamesTheAllocation(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})
	ctx := m.as(ui)

	res, err := m.svc.AssetImport(ctx, service.AssetImportRequest{Paths: []string{m.write("loose.mp4", clipBytes)}})
	hash := importedHash(t, res, err)

	if !res.SaveToLibrary || res.Assets[0].Kind != "video" {
		t.Fatalf("result = %+v", res)
	}

	list, err := m.svc.AssetList(ctx, service.AssetListRequest{Section: "video"})
	if err != nil || len(list.Assets) != 1 || list.Assets[0].Hash != hash || list.Assets[0].Projects != 0 {
		t.Fatalf("list = %+v, %v", list, err)
	}

	got, err := m.svc.AssetGet(ctx, service.AssetRef{Hash: hash})
	if err != nil || !got.LibraryOnly || got.Allocations == nil || len(got.Allocations) != 0 ||
		!strings.Contains(got.Text, "library only") {
		t.Fatalf("detail = %+v, %v", got, err)
	}

	project := m.newProject("Launch Video")
	if _, err := m.svc.MediaImport(ctx, service.MediaImportRequest{
		ProjectID: project, Files: []service.ImportFile{{Hash: hash}},
	}); err != nil {
		t.Fatal(err)
	}

	got, err = m.svc.AssetGet(ctx, service.AssetRef{Hash: hash})
	if err != nil || got.LibraryOnly || len(got.Allocations) != 1 {
		t.Fatalf("detail after the link = %+v, %v", got, err)
	}

	a := got.Allocations[0]
	if a.ProjectID != project || a.ProjectName != "Launch Video" || a.TargetKind != asset.TargetTimeline ||
		a.TargetTitle == "" || len(got.Uses) != 1 || len(got.Uses[0].Allocations) != 1 {
		t.Errorf("allocation = %+v uses = %+v", a, got.Uses)
	}

	unlinked, err := m.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash, ProjectID: project})
	if err != nil || !unlinked.InLibrary || unlinked.Allocations != 0 {
		t.Fatalf("unlink = %+v, %v", unlinked, err)
	}

	got, err = m.svc.AssetGet(ctx, service.AssetRef{Hash: hash})
	if err != nil || !got.LibraryOnly {
		t.Fatalf("detail after the unlink = %+v, %v", got, err)
	}
}

// The library copy survives the emptying of the trash, and removing it from the library lets the bytes go.
func TestAssetImportKeptFileSurvivesTheEmptyingOfTheTrash(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})
	ctx := m.as(ui)

	res, err := m.svc.AssetImport(ctx, service.AssetImportRequest{Paths: []string{m.write("loose.mp4", clipBytes)}})
	hash := importedHash(t, res, err)

	admin := service.WithCaller(context.Background(), service.Caller{Actor: "key:a", Scopes: service.AllScopes})
	if _, err := m.svc.TrashEmpty(admin, service.TrashEmptyRequest{}); err != nil {
		t.Fatal(err)
	}

	if _, err := m.svc.AssetGet(ctx, service.AssetRef{Hash: hash}); err != nil || len(storeFiles(t, m.ws)) != 1 {
		t.Fatalf("the kept file is gone: %v, %v", err, storeFiles(t, m.ws))
	}

	if _, err := m.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash}); err != nil {
		t.Fatal(err)
	}

	if _, err := m.svc.AssetGet(ctx, service.AssetRef{Hash: hash}); err == nil {
		t.Fatal("a file removed from the library is still listed")
	}

	if _, err := m.svc.TrashEmpty(admin, service.TrashEmptyRequest{}); err != nil {
		t.Fatal(err)
	}

	if n := len(storeFiles(t, m.ws)); n != 0 {
		t.Errorf("the bytes of a removed file stayed: %d files", n)
	}
}

// A file used only here is not kept in the library, and needs a project.
func TestAssetUploadUseOnlyHereIsNotKeptAndNeedsAProject(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})
	ctx := m.as(ui)
	no := false

	req := upload("a.mp4", clipBytes)
	req.SaveToLibrary = &no

	_, err := m.svc.AssetUpload(ctx, req)
	if e := serviceErr(err); e == nil || e.Code != command.CodeValidation || e.Path != "project_id" ||
		e.Details["reason"] != "project_required" {
		t.Fatalf("only here with no project = %v", err)
	}

	project := m.newProject("Only here")

	req = upload("a.mp4", clipBytes)
	req.SaveToLibrary, req.ProjectID = &no, project

	res, err := m.svc.AssetUpload(ctx, req)
	hash := importedHash(t, res, err)

	if res.SaveToLibrary || res.ProjectID != project {
		t.Fatalf("result = %+v", res)
	}

	if _, lerr := m.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash}); lerr == nil {
		t.Error("a file that is not kept in the library was removed from it")
	}

	if _, uerr := m.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash, ProjectID: project}); uerr != nil {
		t.Fatal(uerr)
	}

	list, err := m.svc.AssetList(ctx, service.AssetListRequest{})
	if err != nil || len(list.Assets) != 0 {
		t.Errorf("the library lists a file nobody keeps: %+v, %v", list, err)
	}

	keep := true

	req = upload("b.mp4", clipBytes+"b")
	req.SaveToLibrary, req.ProjectID = &keep, project

	kept, err := m.svc.AssetUpload(ctx, req)
	keptHash := importedHash(t, kept, err)

	if _, uerr := m.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: keptHash, ProjectID: project}); uerr != nil {
		t.Fatal(uerr)
	}

	if got, gerr := m.svc.AssetGet(ctx, service.AssetRef{Hash: keptHash}); gerr != nil || !got.LibraryOnly {
		t.Errorf("a kept file is gone after the unlink: %+v, %v", got, gerr)
	}
}

// Upload rules (SDD-011 section 14.13, SDD-007 T-184): the cap before a byte is kept, a name that is only a label,
// an empty body, and a file renamed in the library.
func TestAssetUploadBoundsTheBodyAndKeepsOnlyTheBaseName(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{limits: service.Limits{MaxImportBytes: 200}})
	ctx := m.as(ui)

	big := upload("big.mp4", strings.Repeat("x", 500))
	big.Size = 500

	if _, err := m.svc.AssetUpload(ctx, big); serviceErr(err) == nil || serviceErr(err).Code != "E_LIMIT_EXCEEDED" {
		t.Fatalf("a declared size over the cap = %v", err)
	}

	if _, err := m.svc.AssetUpload(ctx, upload("big.mp4", strings.Repeat("x", 500))); serviceErr(err) == nil ||
		serviceErr(err).Code != "E_LIMIT_EXCEEDED" {
		t.Fatalf("a body over the cap with no declared size = %v", err)
	}

	if _, err := m.svc.AssetUpload(ctx, upload("e.mp4", "")); serviceErr(err) == nil ||
		serviceErr(err).Code != "E_UNSUPPORTED_MEDIA" {
		t.Fatalf("an empty body = %v", err)
	}

	if n := len(storeFiles(t, m.ws)); n != 0 {
		t.Fatalf("a refused upload kept %d files", n)
	}

	res, err := m.svc.AssetUpload(ctx, upload(`..\..\..\etc/pass`+"\u202e"+`wd.mp4`, clipBytes))
	hash := importedHash(t, res, err)

	name := res.Assets[0].Name
	if strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, '\u202e') || !strings.HasSuffix(name, "wd.mp4") {
		t.Errorf("name = %q", name)
	}

	renamed, err := m.svc.AssetRename(ctx, service.AssetRenameRequest{Hash: hash, Name: "Intro"})
	if err != nil || renamed.Name != "Intro.mp4" {
		t.Fatalf("rename = %+v, %v", renamed, err)
	}

	found, err := m.svc.AssetList(ctx, service.AssetListRequest{Text: "intro"})
	if err != nil || len(found.Assets) != 1 || found.Assets[0].Name != "Intro.mp4" {
		t.Errorf("search for the new name = %+v, %v", found, err)
	}
}

// Each owner sees and changes only the library files of its own, and a key limited to one project, or without the
// media scope, cannot add to the library.
func TestAssetImportIsOwnedPerUserAndRefusedForAProjectKey(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})
	as := func(user string) context.Context {
		return service.WithCaller(context.Background(), service.Caller{
			Actor: "user:" + user, Scopes: service.AllScopes, OwnerUserID: user,
		})
	}
	alice, bob := as("alice"), as("bob")

	res, err := m.svc.AssetImport(alice, service.AssetImportRequest{Paths: []string{m.write("mine.mp4", clipBytes)}})
	hash := importedHash(t, res, err)

	if got, lerr := m.svc.AssetList(bob, service.AssetListRequest{}); lerr != nil || len(got.Assets) != 0 {
		t.Errorf("bob lists the file of alice: %+v, %v", got, lerr)
	}

	for name, call := range map[string]func() error{
		"get": func() error { _, e := m.svc.AssetGet(bob, service.AssetRef{Hash: hash}); return e },
		"rename": func() error {
			_, e := m.svc.AssetRename(bob, service.AssetRenameRequest{Hash: hash, Name: "x"})

			return e
		},
		"unlink": func() error { _, e := m.svc.AssetUnlink(bob, service.AssetUnlinkRequest{Hash: hash}); return e },
		"keep": func() error {
			_, e := m.svc.AssetImport(bob, service.AssetImportRequest{Hashes: []string{hash}})

			return e
		},
	} {
		if e := serviceErr(call()); e == nil || e.Code != command.CodeNotFound {
			t.Errorf("bob %s = %v, want E_NOT_FOUND", name, e)
		}
	}

	project := m.newProject("limited")
	key := service.WithCaller(context.Background(), service.Caller{
		Actor: "key:limited", Scopes: service.AllScopes, ProjectID: project,
	})

	if _, err := m.svc.AssetImport(
		key,
		service.AssetImportRequest{Paths: []string{m.write("k.mp4", clipBytes)}},
	); err == nil {
		t.Error("a key limited to one project imported into the library")
	}

	if _, err := m.svc.AssetUpload(key, upload("k.mp4", clipBytes)); err == nil {
		t.Error("a key limited to one project uploaded into the library")
	}

	// Naming its own project, the key may use a file there, but not keep a copy for the owner (epic 106 review).
	inProject := upload("p.mp4", clipBytes)
	inProject.ProjectID = project

	if _, err := m.svc.AssetUpload(key, inProject); serviceErr(err) == nil || serviceErr(err).Code != "E_FORBIDDEN" {
		t.Errorf("a key limited to one project kept a copy in the library: %v", err)
	}

	if _, err := m.svc.AssetImport(key, service.AssetImportRequest{
		Paths: []string{m.write("p2.mp4", clipBytes)}, ProjectID: project,
	}); serviceErr(err) == nil || serviceErr(err).Code != "E_FORBIDDEN" {
		t.Errorf("a key limited to one project kept a path in the library: %v", err)
	}

	no := false
	inProject = upload("p.mp4", clipBytes)
	inProject.ProjectID, inProject.SaveToLibrary = project, &no

	if res, err := m.svc.AssetUpload(key, inProject); err != nil || res.SaveToLibrary {
		t.Errorf("a key limited to one project could not use a file in its project only: %+v, %v", res, err)
	}

	if kept, _ := m.svc.AssetList(m.as(ui), service.AssetListRequest{}); kept != nil {
		for _, a := range kept.Assets {
			if a.Name == "p.mp4" && a.Projects == 0 {
				t.Errorf("the file of the project key is kept in the library: %+v", a)
			}
		}
	}

	readOnly := service.WithCaller(
		context.Background(),
		service.Caller{Actor: "key:r", Scopes: []string{service.ScopeRead}},
	)
	if _, err := m.svc.AssetUpload(readOnly, upload("r.mp4", clipBytes)); err == nil {
		t.Error("a read key uploaded")
	}
}

// A hash the caller already holds in a project is kept in the library by AssetImport, and stays after the project
// lets go of it.
func TestAssetImportKeepsAFileAProjectHolds(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})
	ctx := m.as(ui)
	project := m.newProject("Holds it")
	hash := m.importOne(project, m.write("held.mp4", clipBytes)).Assets[0].Hash

	res, err := m.svc.AssetImport(ctx, service.AssetImportRequest{Hashes: []string{hash}})
	if importedHash(t, res, err) != hash {
		t.Fatal("hash differs")
	}

	if _, err := m.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash, ProjectID: project}); err != nil {
		t.Fatal(err)
	}

	got, err := m.svc.AssetGet(ctx, service.AssetRef{Hash: hash})
	if err != nil || !got.LibraryOnly || got.Name != "held.mp4" {
		t.Fatalf("detail = %+v, %v", got, err)
	}
}

// An image imported into an image document is kept in the library only when the person said so, and the
// allocation of the file names the image that uses it.
func TestImageImportFileKeepsACopyInTheLibraryWhenAsked(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{ingest: pictureIngest(64, 48)})
	ctx := m.as(ui)
	keep, only := true, false

	only1 := pngBytes(t, 64, 48)

	here, err := m.svc.ImageImportFile(ctx, service.ImageImportFileRequest{
		SaveToLibrary: &only,
		FileName:      "here.png", Body: strings.NewReader(string(only1)), Size: -1,
	})
	if err != nil {
		t.Fatal(err)
	}

	if list, lerr := m.svc.AssetList(ctx, service.AssetListRequest{}); lerr != nil || len(list.Assets) != 0 {
		t.Fatalf("a file used only here is listed: %+v, %v", list, lerr)
	}

	other := pngBytes(t, 64, 49)

	kept, err := m.svc.ImageImportFile(ctx, service.ImageImportFileRequest{
		SaveToLibrary: &keep, Name: "Cover",
		FileName: "kept.png", Body: strings.NewReader(string(other)), Size: -1,
	})
	if err != nil {
		t.Fatal(err)
	}

	list, err := m.svc.AssetList(ctx, service.AssetListRequest{Section: "visual"})
	if err != nil || len(list.Assets) != 1 || list.Assets[0].Hash != kept.Hash || here.Hash == kept.Hash {
		t.Fatalf("list = %+v, %v", list, err)
	}

	got, err := m.svc.AssetGet(ctx, service.AssetRef{Hash: kept.Hash})
	if err != nil || got.LibraryOnly || len(got.Allocations) != 1 ||
		got.Allocations[0].TargetKind != asset.TargetImage || got.Allocations[0].TargetID != kept.ImageID ||
		got.Allocations[0].ProjectID != "" {
		t.Fatalf("detail = %+v, %v", got, err)
	}

	// A key limited to one project reaches no image, so the detail it reads names none (epic 106 review).
	project := m.newProject("Holds the cover")
	if _, ierr := m.svc.MediaImport(ctx, service.MediaImportRequest{
		ProjectID: project, Files: []service.ImportFile{{Hash: kept.Hash}},
	}); ierr != nil {
		t.Fatal(ierr)
	}

	key := service.WithCaller(context.Background(), service.Caller{
		Actor: "key:limited", Scopes: service.AllScopes, ProjectID: project,
	})

	limited, err := m.svc.AssetGet(key, service.AssetRef{Hash: kept.Hash})
	if err != nil {
		t.Fatal(err)
	}

	for _, a := range limited.Allocations {
		if a.TargetKind == asset.TargetImage {
			t.Errorf("a key limited to one project is told of the image %s %q", a.TargetID, a.TargetTitle)
		}
	}

	if strings.Contains(limited.Text, kept.ImageID) {
		t.Errorf("the text names the image to a project key: %s", limited.Text)
	}
}

// A file that went into the document of a project (its ingest ended) leaves the project, and the library, when it
// is unlinked: the file used only here is not kept anywhere else.
func TestAssetUnlinkTakesAnAddedFileOutOfTheProject(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})
	ctx := m.as(ui)
	project := m.newProject("Added")
	no := false

	req := upload("added.mp4", clipBytes)
	req.SaveToLibrary, req.ProjectID, req.WaitMS = &no, project, 10000

	res, err := m.svc.AssetUpload(ctx, req)
	hash := importedHash(t, res, err)

	if res.Assets[0].State != "ready" {
		t.Fatalf("the file is %s, want ready and in the document", res.Assets[0].State)
	}

	unlinked, uerr := m.svc.AssetUnlink(ctx, service.AssetUnlinkRequest{Hash: hash, ProjectID: project})
	if uerr != nil || unlinked.InLibrary || unlinked.Allocations != 0 {
		t.Fatalf("unlink = %+v, %v", unlinked, uerr)
	}

	if list, lerr := m.svc.AssetList(ctx, service.AssetListRequest{}); lerr != nil || len(list.Assets) != 0 {
		t.Errorf("the library still lists it: %+v, %v", list, lerr)
	}
}
