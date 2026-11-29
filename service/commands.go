package service

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	coreaudio "github.com/AlexGalhardo/stuarty/core/audio"
	"github.com/AlexGalhardo/stuarty/core/command"
	coreimage "github.com/AlexGalhardo/stuarty/core/image"
)

// CommandHelpRequest asks for one command or for the list of them.
type CommandHelpRequest struct {
	Name string `json:"name,omitempty"` // empty: list every public command
	// Domain is the domain whose commands are listed or explained: one of SDD-000 section 1.1, "video" when empty.
	// With no Name and no Domain the result also lists the domains (SDD-003 section 4.8).
	Domain string `json:"domain,omitempty"`
}

// DomainSummary is a domain in the discovery list: its description and how many edit operations it has.
type DomainSummary struct {
	Name       string `json:"name"`
	Summary    string `json:"summary"`
	Operations int    `json:"operations"`
}

// CommandSummary is a command in the list.
type CommandSummary struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Scope   string `json:"scope"` // "edit" | "media"
}

// CommandDetail is one command with its arguments.
type CommandDetail struct {
	CommandSummary
	Description string         `json:"description"`
	ArgsSchema  map[string]any `json:"args_schema"` // JSON Schema 2020-12 (SDD-002 section A.2)
	Example     map[string]any `json:"example"`     // a valid args value
	Errors      []string       `json:"errors"`
}

// CommandHelpResult is the list, or the detail of one command.
type CommandHelpResult struct {
	Commands []CommandSummary `json:"commands,omitempty"` // when Name is empty
	Command  *CommandDetail   `json:"command,omitempty"`  // when Name is set
	// Domains is every domain with its operation count, when neither Name nor Domain was asked.
	Domains []DomainSummary `json:"domains,omitempty"`
	Text    string          `json:"text"`
}

// CommandHelp lists the public commands of the build, or explains one. An
// internal command is as unknown as a name that does not exist (SDD-007
// section 5.4 rule 1).
func (s *svc) CommandHelp(ctx context.Context, req CommandHelpRequest) (*CommandHelpResult, error) {
	if _, err := s.authorize(ctx, "CommandHelp", ""); err != nil {
		return nil, err
	}

	reg, derr := s.registryOf(req.Domain)
	if derr != nil {
		return nil, derr
	}

	if req.Name == "" {
		if req.Domain == "" {
			return Discovery(s.reg), nil
		}

		return domainHelp(reg), nil
	}

	cmd, ok := reg.Get(req.Name)
	elsewhere := false

	if (!ok || cmd.Internal) && req.Domain == "" {
		// No domain asked: a name that exists in exactly one other domain is that domain's command.
		if other, c, found := uniqueInOtherDomain(s.reg, req.Name); found {
			reg, cmd, ok, elsewhere = other, c, true, true
		}
	}

	if !ok || cmd.Internal {
		return nil, unknownCommand(reg, req.Domain, req.Name)
	}

	text, err := reg.Help(req.Name)
	if err != nil {
		return nil, asError(err)
	}

	if elsewhere {
		// The caller did not name the domain, and an edit with this operation must (SDD-003 section 4.3).
		text = "Domain: " + reg.Domain() + ".\n\n" + text
	}

	schemaRaw, err := reg.Schema(req.Name)
	if err != nil {
		return nil, asError(err)
	}

	detail := &CommandDetail{
		CommandSummary: summaryOf(cmd), Description: cmd.Description, Errors: cmd.Errors,
		ArgsSchema: map[string]any{}, Example: map[string]any{},
	}

	if detail.Errors == nil {
		detail.Errors = []string{}
	}

	if json.Unmarshal(schemaRaw, &detail.ArgsSchema) != nil ||
		json.Unmarshal([]byte(cmd.Example), &detail.Example) != nil {
		return nil, internalError()
	}

	return &CommandHelpResult{Command: detail, Text: text}, nil
}

// commandListCap is the cap of the text of the list of one domain (SDD-003 section 3.10, "command help, list").
const commandListCap = 6400

// domainHelp is the help of one domain: its list, and in the domain audio the options of the image tool, the two
// inside the cap of the list.
func domainHelp(reg *command.Registry) *CommandHelpResult {
	tail := ""
	if reg.Domain() == command.DomainAudio {
		tail = "\n\n" + soundOptionsHelp
	}

	res := commandList(reg, commandListCap-len(tail))
	if len(res.Commands) == 0 {
		res.Text = "No edit operations in the domain " + reg.Domain() + " yet."
	}

	res.Text += tail

	return res
}

// commandList lists the public commands of a registry, one line each. With a cap above zero, the text keeps the lines
// that fit and gives the names of the others on a last line, so every operation is still found (RF-116).
func commandList(reg *command.Registry, textCap int) *CommandHelpResult {
	res := &CommandHelpResult{Commands: []CommandSummary{}}
	lines := []string{}

	for _, c := range reg.List() {
		if c.Internal {
			continue
		}

		sum := summaryOf(c)
		res.Commands = append(res.Commands, sum)
		lines = append(lines, fmt.Sprintf("%s [%s] %s", sum.Name, sum.Scope, sum.Summary))
	}

	res.Text = strings.Join(lines, "\n")

	if textCap <= 0 || len(res.Text) <= textCap {
		return res
	}

	for keep := range slices.Backward(lines) {
		names := make([]string, 0, len(lines)-keep)
		for _, sum := range res.Commands[keep:] {
			names = append(names, sum.Name)
		}

		text := strings.Join(append(slices.Clone(lines[:keep]),
			"More, without a summary (ask for one by its name): "+strings.Join(names, ", ")), "\n")
		if len(text) <= textCap || keep == 0 {
			res.Text = text

			break
		}
	}

	return res
}

func summaryOf(c *command.Command) CommandSummary {
	return CommandSummary{Name: c.Name, Summary: c.Summary, Scope: string(c.Scope)}
}

// uniqueInOtherDomain finds a public command named name in the domains other than the timeline one, only when exactly
// one of them has it; an ambiguous name stays unknown, and the hint points at the domain parameter.
func uniqueInOtherDomain(video *command.Registry, name string) (*command.Registry, *command.Command, bool) {
	var (
		reg   *command.Registry
		found *command.Command
		n     int
	)

	for _, d := range command.Domains() {
		if d.Name == command.DomainVideo {
			continue
		}

		r, err := registryFor(video, d.Name)
		if err != nil {
			continue
		}

		if c, ok := r.Get(name); ok && !c.Internal {
			reg, found = r, c
			n++
		}
	}

	return reg, found, n == 1
}

// unknownCommand is E_UNKNOWN_COMMAND listing the public names only.
func unknownCommand(reg *command.Registry, domain, name string) *Error {
	known := make([]string, 0)

	for _, c := range reg.List() {
		if !c.Internal {
			known = append(known, c.Name)
		}
	}

	if len(known) == 0 {
		return newError(command.CodeUnknownCommand, "there is no command named %q.", name).
			withHint("this domain has no edit operations yet; command_help without a domain lists the domains").
			withDetail("known", known)
	}

	hint := "use one of the known commands: " + strings.Join(known, ", ")
	shown := known

	if len(known) > maxKnownListed {
		// The whole list is the list of command_help; an error that repeated it would pass its cap (SDD-003 section 3.10).
		shown = closestNames(known, name, maxKnownListed)
		hint = "command_help with no name lists every operation"

		// With no domain, command_help lists the timeline operations, not the ones of the domain that was asked.
		if domain != "" {
			hint = "command_help with domain=" + domain + " and no name lists every operation"
		}

		if len(shown) > 0 {
			hint = "the closest names are " + strings.Join(shown, ", ") + "; " + hint
		} else {
			shown = nameGroups(known)
			hint += "; the groups are " + strings.Join(shown, ", ")
		}
	}

	if domain == "" {
		hint += "; the operations of another domain are listed with the domain parameter (for example domain=image)"
	}

	return newError(command.CodeUnknownCommand, "there is no command named %q.", name).
		withHint("%s", hint).withDetail("known", shown)
}

// maxKnownListed is the most names an unknown-command error repeats.
const maxKnownListed = 20

// closestNames are the names that share the group of the asked name (the part before the dot), or that contain what
// follows its dot: at most limit of them, those that start most like the asked name first, so that a group larger
// than the limit does not lose the name that was meant.
func closestNames(known []string, asked string, limit int) []string {
	group, rest, _ := strings.Cut(asked, ".")
	out := []string{}

	for _, k := range known {
		kg, kr, _ := strings.Cut(k, ".")

		if (group != "" && kg == group) || (rest != "" && strings.Contains(kr, rest)) ||
			(rest == "" && group != "" && strings.Contains(k, group)) {
			out = append(out, k)
		}
	}

	slices.SortStableFunc(out, func(a, b string) int {
		return cmp.Compare(sharedPrefix(b, asked), sharedPrefix(a, asked))
	})

	return out[:min(limit, len(out))]
}

// sharedPrefix is how many bytes a and b have in common from their start.
func sharedPrefix(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}

	return n
}

// nameGroups are the groups of the names ("track.*"), each once.
func nameGroups(known []string) []string {
	out := []string{}

	for _, k := range known {
		g, _, ok := strings.Cut(k, ".")
		if !ok {
			g = k
		} else {
			g += ".*"
		}

		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}

	return out
}

// Discovery is the first discovery call: command_help with no name and no domain. It lists the operations of the
// timeline registry, then one line per domain and the structured member (SDD-003 section 4.8). It needs no store, so
// the budget check of NFR-020 measures it without a workspace.
func Discovery(video *command.Registry) *CommandHelpResult {
	res := commandList(video, 0)

	var b strings.Builder

	b.WriteString(res.Text)
	b.WriteString("\n\nDomains (command_help domain=<name> lists the operations of one):")

	for _, d := range command.Domains() {
		reg, _ := registryFor(video, d.Name)
		n := 0

		for _, c := range reg.List() {
			if !c.Internal {
				n++
			}
		}

		res.Domains = append(res.Domains, DomainSummary{Name: d.Name, Summary: d.Summary, Operations: n})
		fmt.Fprintf(&b, "\n%s: %s", d.Name, d.Summary)

		if n > 0 {
			fmt.Fprintf(&b, " (%d operations)", n)
		}
	}

	res.Text = b.String()

	return res
}

// registryOf is the registry of a domain: the timeline's for video (the default), the image documents' for image,
// and an empty one for a domain that has no edit commands yet.
func (s *svc) registryOf(domain string) (*command.Registry, *Error) {
	return registryFor(s.reg, domain)
}

func registryFor(video *command.Registry, domain string) (*command.Registry, *Error) {
	switch domain {
	case "", command.DomainVideo:
		return video, nil
	case command.DomainImage:
		return coreimage.Registry(), nil
	case command.DomainAudio:
		return coreaudio.Registry(), nil
	}

	if !command.KnownDomain(domain) {
		return nil, newError(command.CodeValidation, "the domain %q is not one of the domains of the product.", domain).
			withPath("domain").withHint("use one of %s", strings.Join(command.DomainNames(), ", "))
	}

	return command.NewRegistry(domain), nil
}

// soundOptionsHelp documents the member `options` of the image tool with domain=audio (SDD-003 section 2.5.2). It is
// here, and not in the tool definition, because the budget of NFR-020 has no room for a member each.
const soundOptionsHelp = "The image tool with domain=audio takes `options`, an object (HTTP and the CLI carry these as " +
	"members; others are refused by name):\n" +
	"create: project_id, sample_rate (48000 or 44100), wait_ms, id (your own, local mode).\n" +
	"list: project_id, cursor, limit.\n" +
	"export: bit_depth (wav 16, 24, 32; flac 16, 24), bitrate_kbps (mp3, aac, opus), vbr_quality (mp3, 0 best to 9), " +
	"title, artist, album, date, comment, to_library (also keep the file as a Sound Asset).\n" +
	"analyze: series (one point per 100 ms), from and until (the part of the series, in samples), fx_id (the response " +
	"of that EQ)."
