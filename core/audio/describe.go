package audio

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/AlexGalhardo/stuarty/core/command"
	"github.com/AlexGalhardo/stuarty/core/lint"
)

// The budget of the text view (SDD-026 section 9): the whole text, and what the findings keep of it.
const (
	DescribeBudget   = 4000
	DescribeFindings = 800
	maxQuoted        = 60 // the characters of a name kept on one line of a view
)

func oneLine(s string, limit int) string {
	r := []rune(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}

		return c
	}, s))

	if len(r) > limit {
		return string(r[:limit]) + "..."
	}

	return string(r)
}

// quote is the compact form of an untrusted name on one line of a view (SDD-007 section 8.2).
func quote(s string) string { return command.Compact(oneLine(s, len(s)), maxQuoted) }

// Describe is the text view of an audio document: a header, one line per track with its clips, effects and
// envelopes, the master, the markers, then the findings of the lint, inside DescribeBudget characters. Positions
// are seconds and samples. The names are untrusted: they are quoted in the compact form and the view starts with
// the note that says so.
func Describe(d *Document, revision int64, findings []lint.Finding) string {
	tracks, clips := Counts(d)
	head := fmt.Sprintf("%s\nsound %s r%d %s rate %d duration %s tracks=%d clips=%d", command.UntrustedNote,
		d.ID, revision, quote(d.Name), d.SampleRate, Seconds(d.SampleRate, Duration(d)), tracks, clips)

	var fl []string

	for _, f := range findings {
		fl = append(fl, fmt.Sprintf("%s %s %s %s", f.Severity, f.Code, f.Item, oneLine(f.Message, 200)))
	}

	findingText := ""
	if len(fl) > 0 {
		findingText = "findings:\n" + strings.Join(fl, "\n")
	}

	if len(findingText) > DescribeFindings && len(head)+len(findingText) > DescribeBudget {
		findingText = findingText[:max(DescribeFindings, DescribeBudget-len(head)-DescribeFindings)] + "\n..."
	}

	var lines []string

	for i := range d.Tracks {
		lines = append(lines, describeTrack(d, &d.Tracks[i])...)
	}

	lines = append(lines, describeMaster(d)...)

	for _, m := range d.Markers {
		kind := "marker"
		if m.Chapter {
			kind = "chapter"
		}

		lines = append(lines, fmt.Sprintf("%s %s %s at %s", m.ID, kind, quote(m.Name), Seconds(d.SampleRate, m.At)))
	}

	room := DescribeBudget - len(head) - len(findingText) - 2
	body, left := fit(lines, room)

	out := head
	if body != "" {
		out += "\n" + body
	}

	if left > 0 {
		out += fmt.Sprintf("\n... and %d more lines", left)
	}

	if findingText != "" {
		out += "\n" + findingText
	}

	return out
}

func fit(lines []string, room int) (string, int) {
	var b strings.Builder

	for i, l := range lines {
		if b.Len()+len(l)+1 > room {
			return strings.TrimRight(b.String(), "\n"), len(lines) - i
		}

		b.WriteString(l)
		b.WriteByte('\n')
	}

	return strings.TrimRight(b.String(), "\n"), 0
}

func describeTrack(d *Document, t *Track) []string {
	var flags []string

	if t.Mute {
		flags = append(flags, "muted")
	}

	if t.Solo {
		flags = append(flags, "solo")
	}

	if t.Locked {
		flags = append(flags, "locked")
	}

	out := []string{fmt.Sprintf("%s track %s %s gain %.1f dB pan %d%s clips=%d", t.ID, t.Kind, quote(t.Name), t.GainDB,
		t.Pan, flagText(flags), len(t.Clips))}

	if len(t.Volume) > 0 {
		out = append(out, fmt.Sprintf("  volume envelope %d points", len(t.Volume)))
	}

	if len(t.PanEnv) > 0 {
		out = append(out, fmt.Sprintf("  pan envelope %d points", len(t.PanEnv)))
	}

	for _, f := range t.Fx {
		out = append(out, "  "+describeFx(f))
	}

	cs := slices.Clone(t.Clips)
	slices.SortStableFunc(cs, func(a, b Clip) int { return cmpInt64(a.Start, b.Start) })

	for _, c := range cs {
		name := d.Assets[c.Asset].Name
		out = append(out, fmt.Sprintf("  %s clip %s -> %s (%d samples) %s from %s gain %.1f dB speed %d%s",
			c.ID, Seconds(d.SampleRate, c.Start), Seconds(d.SampleRate, c.End()), c.Length, quote(name),
			Seconds(d.SampleRate, c.SourceIn), c.GainDB, c.Speed, clipFlags(c)))
	}

	return out
}

func flagText(flags []string) string {
	if len(flags) == 0 {
		return ""
	}

	return " " + strings.Join(flags, ",")
}

func clipFlags(c Clip) string {
	var parts []string

	if c.FadeIn > 0 {
		parts = append(parts, fmt.Sprintf("fade_in %d", c.FadeIn))
	}

	if c.FadeOut > 0 {
		parts = append(parts, fmt.Sprintf("fade_out %d", c.FadeOut))
	}

	if c.Reverse {
		parts = append(parts, "reversed")
	}

	if len(parts) == 0 {
		return ""
	}

	return " " + strings.Join(parts, " ")
}

func describeFx(f Fx) string {
	state := "on"
	if !f.Enabled {
		state = "off"
	}

	var ps []string

	for _, name := range slices.Sorted(mapKeys(f.Params)) {
		ps = append(ps, fmt.Sprintf("%s=%v", name, f.Params[name]))
	}

	return fmt.Sprintf("%s fx %s %s %s", f.ID, f.Kind, state, strings.Join(ps, " "))
}

func mapKeys(m map[string]float64) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func describeMaster(d *Document) []string {
	target := "none"
	if d.Master.TargetLUFS != nil {
		target = fmt.Sprintf("%.1f LUFS", *d.Master.TargetLUFS)
	}

	out := []string{fmt.Sprintf("master gain %.1f dB target %s ceiling %.1f dBTP", d.Master.GainDB, target,
		d.Master.CeilingDB)}

	for _, f := range d.Master.Fx {
		out = append(out, "  "+describeFx(f))
	}

	return out
}
