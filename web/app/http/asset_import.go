package httpapi

import (
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/asset"
	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/service"

	"github.com/AlexGalhardo/vukem/web"
)

// The routes of SDD-011 section 14.13: bring a file into the library with no project, and take one out. Each
// handler binds, calls one Service method and returns.

type assetImportIn struct {
	Paths         []string           `json:"paths,omitempty"           doc:"Absolute paths on the machine of the server; at most 50 files with the hashes."`
	Hashes        []string           `json:"hashes,omitempty"          doc:"Hashes of files you already hold in a project: they are kept in the library."`
	SaveToLibrary *bool              `json:"save_to_library,omitempty" doc:"Keep the files in the library (default true); false needs a project_id."`
	ProjectID     string             `json:"project_id,omitempty"      doc:"Also use the files in this project."`
	TimelineID    string             `json:"timeline_id,omitempty"     doc:"The timeline of the project; required when the project has several."`
	WaitMS        int                `json:"wait_ms,omitempty"         doc:"0 to 25000: hold the call until the files are ready."`
	DryRun        any                `json:"dry_run,omitempty"`
	Origin        *asset.Origin      `json:"origin,omitempty"          doc:"Where the files came from: kind imported (default), generated, fetched_by_agent or rendered_externally."`
	Info          *service.AssetInfo `json:"info,omitempty"            doc:"Tags, the reuse mark, a description and the sound kind for the files of the call."`
}

type assetUnlinkIn struct {
	assetRefIn
	ProjectID string `json:"project_id,omitempty" doc:"The project to take the file out of; leave it out to remove the file from the library."`
}

type libraryFileIn struct {
	assetRefIn
	Width string `json:"width,omitempty" doc:"160, 320 (default) or 640."`
}

func (h *apiHandler) registerAssetImport() {
	register(h, "assets.import", h.assetImport)
	register(h, "assets.upload", h.assetUpload)
	register(h, "assets.unlink", h.assetUnlink)
	// The picture, the proxy and the peaks of a file of the library by its hash, for a file no project holds.
	register(h, "assets.thumbnail", func(c *web.Ctx, in libraryFileIn) (noIn, error) {
		return h.serveAsset(c, "thumbnail", "", in.Hash, in.Width)
	})
	register(h, "assets.proxy", func(c *web.Ctx, in assetRefIn) (noIn, error) {
		return h.serveAsset(c, "proxy", "", in.Hash, "")
	})
	register(h, "assets.peaks", func(c *web.Ctx, in assetRefIn) (noIn, error) {
		return h.serveAsset(c, "peaks", "", in.Hash, "")
	})
}

func (h *apiHandler) assetImport(c *web.Ctx, in assetImportIn) (service.AssetImportResult, error) {
	dryRun, err := readDryRun(c, in.DryRun)
	if err != nil {
		return service.AssetImportResult{}, err
	}

	res, err := h.Service.AssetImport(c.Context(), service.AssetImportRequest{
		Paths: in.Paths, Hashes: in.Hashes, SaveToLibrary: in.SaveToLibrary, ProjectID: in.ProjectID,
		TimelineID: in.TimelineID, WaitMS: in.WaitMS, DryRun: dryRun, Origin: in.Origin, Info: in.Info,
	})

	return deref(res), err
}

// assetUpload is POST /assets/upload (SDD-011 section 14.13): the file is one multipart part named file, or the
// whole body with ?file_name=, and every other member is a query parameter. The route binds no input, so the
// framework never parses the body; the router limit is replaced by the one of an upload and the Service reads at
// most STUARTY_MAX_IMPORT_BYTES into the content store.
func (h *apiHandler) assetUpload(c *web.Ctx, _ noIn) (service.AssetImportResult, error) {
	const maxUploadBodyBytes int64 = 8 << 30 // the Service enforces the exact STUARTY_MAX_IMPORT_BYTES

	r := c.Request()
	web.LimitBody(c.Writer(), r, maxUploadBodyBytes+1)

	q := func(name string) string { return c.Query(name) }

	wait := 0

	if raw := q("wait_ms"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return service.AssetImportResult{}, &service.Error{
				Code: command.CodeValidation, Path: "wait_ms",
				Message: "wait_ms must be a whole number of 0 or more.",
			}
		}

		wait = n
	}

	var save *bool

	switch raw := q("save_to_library"); raw {
	case "":
	case "true", "false":
		v := raw == "true"
		save = &v
	default:
		return service.AssetImportResult{}, &service.Error{
			Code: command.CodeValidation, Path: "save_to_library",
			Message: "save_to_library must be true or false.",
		}
	}

	dryRun, err := readDryRun(c, nil)
	if err != nil {
		return service.AssetImportResult{}, err
	}

	body, size, fileName, err := extractStandaloneUploadBody(r, q("file_name"))
	if err != nil {
		return service.AssetImportResult{}, err
	}

	res, err := h.Service.AssetUpload(c.Context(), service.AssetUploadRequest{
		FileName: fileName, Body: body, Size: size, SaveToLibrary: save, ProjectID: q("project_id"),
		TimelineID: q("timeline_id"), WaitMS: wait, DryRun: dryRun,
	})

	return deref(res), err
}

func (h *apiHandler) assetUnlink(c *web.Ctx, in assetUnlinkIn) (service.AssetUnlinkResult, error) {
	res, err := h.Service.AssetUnlink(c.Context(), service.AssetUnlinkRequest{Hash: in.Hash, ProjectID: in.ProjectID})

	return deref(res), err
}
