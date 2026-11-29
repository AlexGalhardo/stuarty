package connection

import "encoding/json"

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

// Preset is text about a creative MCP server a person may connect: what the documentation confirms and
// nothing more. It sets no command, no secret and no tool, and nothing is looked up on the search path
// to offer it (SDD-014 section 14.4).
type Preset struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Homepage   string   `json:"homepage"`
	Repository string   `json:"repository"`
	License    string   `json:"license"`
	Transports []string `json:"transports"`
	// HTTPShape is the shape of the address of the server over http, with the port left to the person.
	HTTPShape string `json:"http_shape"`
	// Confirmed says that the documentation read confirms that the product serves MCP.
	Confirmed bool `json:"confirmed"`
	// Source is the page the facts come from, and Read the day it was read.
	Source string `json:"source"`
	Read   string `json:"read"`
}

// Presets lists the presets (SDD-014 section 14.4).
func Presets() []Preset {
	return []Preset{
		{
			ID: "openpencil", Name: "OpenPencil", Homepage: "https://github.com/ZSeven-W/openpencil",
			Repository: "https://github.com/ZSeven-W/openpencil", License: "MIT",
			Transports: []string{TransportHTTP, TransportStdio}, HTTPShape: "http://127.0.0.1:<port>/mcp",
			Confirmed: true, Source: "https://github.com/ZSeven-W/openpencil (README)", Read: "2026-11-28",
		},
		{
			ID: "artcraft", Name: "ArtCraft", Homepage: "https://getartcraft.com/",
			Repository: "https://github.com/storytold/artcraft", License: "MIT OR Apache-2.0",
			Confirmed: false, Source: "https://github.com/storytold/artcraft (README, AGENTS.md)", Read: "2026-11-29",
		},
		{
			ID: "custom", Name: "Custom MCP server", Transports: []string{TransportHTTP, TransportStdio},
			Confirmed: true, Source: "https://modelcontextprotocol.io/specification/2025-11-25/", Read: "2026-11-28",
		},
	}
}

// PresetByID returns a preset.
func PresetByID(id string) (Preset, bool) {
	list := Presets()
	for i := range list {
		if list[i].ID == id {
			return list[i], true
		}
	}

	return Preset{}, false
}
