package service

import (
	"fmt"
	"strings"
)

// SoundEditText is the text of the result of a sound edit, the form the CLI prints and the MCP tool returns.
func SoundEditText(r *SoundEditResult) string { return withNote(soundEditBody(r)) }

func soundEditBody(r *SoundEditResult) string {
	state := "committed"

	switch {
	case !r.Applied && !r.DryRun:
		state = "nothing to commit"
	case r.DryRun:
		state = "dry run, would commit as"
	case r.Replayed:
		state = "replayed"
	}

	var b strings.Builder

	fmt.Fprintf(&b, "sound %s r%d %s (base r%d, %d operations) lint errors=%d warnings=%d",
		r.SoundID, r.Revision, state, r.BaseRevision, len(r.Effective), r.Lint.Errors, r.Lint.Warnings)

	if r.Description != "" {
		b.WriteString("\n" + r.Description)
	}

	if len(r.Created) > 0 {
		b.WriteString("\ncreated: " + strings.Join(r.Created, " "))
	}

	for _, f := range r.Findings {
		fmt.Fprintf(&b, "\n%s %s %s %s", f.Severity, f.Code, f.Item, f.Message)
	}

	return b.String()
}

// SoundStepText is the text of an undo or a redo of a sound.
func SoundStepText(r *SoundStepResult) string {
	text := fmt.Sprintf("%s of r%d: ", r.Kind, r.Step) + soundEditBody(&r.SoundEditResult)

	if len(r.Skipped) > 0 {
		skipped := make([]string, 0, len(r.Skipped))

		for i := range r.Skipped {
			s := &r.Skipped[i]
			skipped = append(skipped, fmt.Sprintf("%s %s %s", s.Reason, s.Primitive.Collection, s.Primitive.ID))
		}

		text += "\nskipped: " + strings.Join(skipped, "; ")
	}

	return withNote(text)
}

// SoundExportText is the text of a sound export: the file and, with ToLibrary, the Sound Asset it became.
func SoundExportText(r *SoundExportResult) string {
	text := r.Text + "\n" + r.Path

	if r.Asset != "" {
		text += "\nkept as the Sound Asset " + r.Asset
	}

	return text
}
