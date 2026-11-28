package servicetest

import (
	"context"
	"testing"

	"github.com/AlexGalhardo/stuarty/service"
)

// A file the library keeps with no project has its picture and its proxy served by hash, so the library can show it
// (SDD-011 section 14.13, epic 106 review). Only a caller that holds the file reads them.
func TestOpenFileServesAKeptFileByItsHashToItsOwnerOnly(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{})
	as := func(user string) context.Context {
		return service.WithCaller(context.Background(), service.Caller{
			Actor: "user:" + user, Scopes: service.AllScopes, OwnerUserID: user,
		})
	}
	alice, bob := as("alice"), as("bob")

	res, err := m.svc.AssetImport(alice, service.AssetImportRequest{
		Paths: []string{m.write("loose.mp4", clipBytes)}, WaitMS: 10000,
	})
	hash := importedHash(t, res, err)

	if res.Assets[0].State != "ready" {
		t.Fatalf("the file is %s, want ready", res.Assets[0].State)
	}

	for _, kind := range []string{"proxy", "thumbnail"} {
		f, ferr := m.svc.OpenFile(alice, service.FileRef{Kind: kind, ID: hash})
		if ferr != nil || f.Path == "" || f.ETag == "" {
			t.Errorf("%s of a kept file = %+v, %v", kind, f, ferr)
		}
	}

	if _, ferr := m.svc.OpenFile(bob, service.FileRef{Kind: "proxy", ID: hash}); serviceErr(ferr) == nil ||
		serviceErr(ferr).Code != "E_NOT_FOUND" {
		t.Errorf("another owner reads the proxy: %v", ferr)
	}

	if _, ferr := m.svc.OpenFile(alice, service.FileRef{Kind: "chunks", ID: hash}); serviceErr(ferr) == nil ||
		serviceErr(ferr).Code != "E_VALIDATION" {
		t.Errorf("a kind the library does not serve = %v", ferr)
	}

	// A key limited to one project holds only the files of that project.
	project := m.newProject("other")
	key := service.WithCaller(context.Background(), service.Caller{
		Actor: "key:limited", Scopes: service.AllScopes, ProjectID: project, OwnerUserID: "alice",
	})

	if _, ferr := m.svc.OpenFile(key, service.FileRef{Kind: "proxy", ID: hash}); serviceErr(ferr) == nil {
		t.Error("a key limited to another project reads the proxy of a kept file")
	}
}
