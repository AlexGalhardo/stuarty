// Package resources holds embedded translation catalogs for the Stuarty
// core, CLI, MCP, and desktop services.
package resources

import (
	"embed"
	"io/fs"
	"os"

	"github.com/AlexGalhardo/vukem/config"
)

//go:embed lang
var embedded embed.FS

// Lang returns the UI and domain message catalogs (en.json, pt-BR.json) for vukem.WithTranslations.
func Lang() fs.FS { return dirOrEmbedded("lang") }

func dirOrEmbedded(dir string) fs.FS {
	if production() {
		return embeddedDir(dir)
	}

	if info, err := os.Stat("resources/" + dir); err == nil && info.IsDir() {
		return os.DirFS("resources/" + dir)
	}

	return embeddedDir(dir)
}

func embeddedDir(dir string) fs.FS {
	sub, err := fs.Sub(embedded, dir)
	if err != nil {
		panic(err) // unreachable: the directory is embedded above
	}

	return sub
}

func production() bool {
	src, err := config.LoadSource(os.DirFS("."), os.LookupEnv, func(string) ([]byte, error) { return nil, nil })

	return err != nil || src.Env() == config.Production
}
