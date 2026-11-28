package routes

import (
	"regexp"

	"github.com/AlexGalhardo/vukem/errs"
	"github.com/AlexGalhardo/vukem/inertia"
	"github.com/AlexGalhardo/vukem/router"
	"github.com/AlexGalhardo/vukem/web"
)

var soundID = regexp.MustCompile(`^aud_[0-9a-hjkmnp-tv-z]{10}$`)

// soundPages installs the two pages of the Sound Editor (SDD-026 section 11): the list of documents and the
// editor of one. The pages read and change the document through /api/v1/audio-docs, so a handler only names the
// page (and the id, after checking its shape). /edit-sound?asset=<hash> opens the editor on a Sound Asset.
func soundPages(r *router.Router) {
	r.Get("/edit-sound", func(c *web.Ctx) error {
		return inertia.Render(c, "EditSound/Index", inertia.Props{})
	}).Name("edit_sound.index")

	r.Get("/edit-sound/{audio_id}", func(c *web.Ctx) error {
		id := c.Param("audio_id")
		if !soundID.MatchString(id) {
			return errs.ErrNotFound
		}

		return inertia.Render(c, "EditSound/Show", inertia.Props{"audioId": id})
	}).Name("edit_sound.show")
}
