package servicetest

import (
	"context"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"
)

// SDD-007 T-184: a file sent to the library carries no path, stays under the cap and belongs to one owner.
func TestSecurity_T184_ALibraryUploadIsBoundedNamedSafelyAndOwned(t *testing.T) {
	m := newMediaEnv(t, mediaCfg{limits: service.Limits{MaxImportBytes: 200}})
	as := func(user string) context.Context {
		return service.WithCaller(context.Background(), service.Caller{
			Actor: "user:" + user, Scopes: service.AllScopes, OwnerUserID: user,
		})
	}
	alice, bob := as("alice"), as("bob")

	// The name is a label: the directory goes, the hidden characters go, the bytes land in the store by hash.
	res, err := m.svc.AssetUpload(alice, upload(`..\..\..\etc/passwd`+"\u202e"+`.mp4`, clipBytes))
	hash := importedHash(t, res, err)

	if name := res.Assets[0].Name; strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, '\u202e') {
		t.Errorf("the name keeps a path or a hidden character: %q", name)
	}

	if files := storeFiles(
		t,
		m.ws,
	); len(files) != 1 ||
		!strings.Contains(files[0], strings.TrimPrefix(hash, "sha256:")) {
		t.Errorf("the file is not in the store by its hash: %v", files)
	}

	// More bytes than the cap, declared or not: refused, and nothing more is kept.
	for _, req := range []service.AssetUploadRequest{
		{FileName: "a.mp4", Body: strings.NewReader(strings.Repeat("x", 500)), Size: 500},
		{FileName: "a.mp4", Body: strings.NewReader(strings.Repeat("x", 500)), Size: -1},
	} {
		if _, uerr := m.svc.AssetUpload(
			alice,
			req,
		); serviceErr(uerr) == nil ||
			serviceErr(uerr).Code != "E_LIMIT_EXCEEDED" {
			t.Errorf("a body over the cap = %v", uerr)
		}
	}

	if files := storeFiles(t, m.ws); len(files) != 1 {
		t.Errorf("a refused upload kept a file: %v", files)
	}

	// Another user reads, renames, unlinks and keeps nothing of it.
	if list, lerr := m.svc.AssetList(bob, service.AssetListRequest{}); lerr != nil || len(list.Assets) != 0 {
		t.Errorf("bob lists the file of alice: %+v, %v", list, lerr)
	}

	for name, call := range map[string]func() error{
		"get": func() error { _, e := m.svc.AssetGet(bob, service.AssetRef{Hash: hash}); return e },
		"rename": func() error {
			_, e := m.svc.AssetRename(bob, service.AssetRenameRequest{Hash: hash, Name: "x"})

			return e
		},
		"unlink": func() error { _, e := m.svc.AssetUnlink(bob, service.AssetUnlinkRequest{Hash: hash}); return e },
	} {
		if e := serviceErr(call()); e == nil || e.Code != command.CodeNotFound {
			t.Errorf("bob %s = %v, want E_NOT_FOUND", name, e)
		}
	}

	// A key limited to one project, and a key without the media scope, bring nothing into the library.
	project := m.newProject("limited")
	limited := service.WithCaller(context.Background(), service.Caller{
		Actor: "key:limited", Scopes: service.AllScopes, ProjectID: project,
	})
	readOnly := service.WithCaller(
		context.Background(),
		service.Caller{Actor: "key:r", Scopes: []string{service.ScopeRead}},
	)

	for name, ctx := range map[string]context.Context{"project key": limited, "read key": readOnly} {
		if _, uerr := m.svc.AssetUpload(ctx, upload("k.mp4", clipBytes)); uerr == nil {
			t.Errorf("%s uploaded into the library", name)
		}
	}
}
