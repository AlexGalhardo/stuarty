package audio

import (
	"strconv"

	"github.com/AlexGalhardo/stuarty/core/command"
)

// BatchResult is the outcome of a batch: the new document, what each operation applied, and the net change.
type BatchResult struct {
	Doc       *Document
	Effective []map[string]any // one entry per operation, in order
	Inverse   []command.Primitive
	Diff      []command.Change
}

// NoOp reports whether the batch left the document as it was: nothing to commit.
func (b BatchResult) NoOp() bool { return len(b.Diff) == 0 && len(b.Inverse) == 0 }

// ApplyBatch applies the operations in order, each to the document the previous one produced, on one private
// copy. If one fails the whole batch fails with that error and op_index set, and doc is untouched. It is pure:
// the same document, operations and environment give the same result.
func ApplyBatch(doc *Document, ops []command.Operation, env Env) (BatchResult, error) {
	if len(ops) == 0 {
		return BatchResult{}, command.Errorf(command.CodeValidation, "The batch has no operations.").
			WithPath("ops").WithHint("Send at least one operation.")
	}

	if len(ops) > MaxOps {
		return BatchResult{}, command.Errorf(command.CodeLimit, "The batch has %d operations; the limit is %d.", len(ops), MaxOps).
			WithPath("ops").
			WithHint("Send the operations in more than one batch.")
	}

	reg := Registry()
	work := Clone(doc)
	cenv := env.command()
	effective := make([]map[string]any, 0, len(ops))

	for i, op := range ops {
		eff, err := reg.ApplyIn(work, op, cenv)
		if err == nil {
			Normalize(work)
			err = firstViolation(op.Op, work)
		}

		if err != nil {
			e := *command.AsError(err)
			idx := i
			e.OpIndex = &idx

			return BatchResult{}, &e
		}

		effective = append(effective, eff)
	}

	res := BatchResult{Doc: work, Effective: effective}
	res.Diff, res.Inverse = Compare(doc, work)

	return res, nil
}

// firstViolation turns the first way in which an operation left the document invalid into the error of the
// batch: the commands check what they can name, and this catches the rest.
func firstViolation(op string, d *Document) error {
	vs := Validate(d)
	if len(vs) == 0 {
		return nil
	}

	v := vs[0]
	code := command.CodeValidation

	switch v.Code {
	case "limit":
		code = command.CodeLimit
	case "overlap":
		code = command.CodeOverlap
	case "source":
		code = command.CodeOutOfSource
	}

	e := command.Errorf(code, "The result of %s would be invalid: %s.", op, v.Message).
		WithHint("Change the arguments so that the sound stays inside the limits of the document.").
		WithPath(v.Path)
	if v.Object != "" {
		e = e.WithDetail("object", v.Object)
	}

	return e.WithDetail("violations", len(vs))
}

// Revert is the batch that turns the current document into target (SDD-026 section 4): Doc is target, Diff the
// net change and Inverse the primitives that turn target back into current, so the batch is undone like any
// other. The inputs are not modified. A revert to a document equal to the current one is a no-op.
func Revert(current, target *Document) BatchResult {
	work := Clone(target)
	diff, inverse := Compare(current, work)

	return BatchResult{Doc: work, Diff: diff, Inverse: inverse}
}

// Rebuild returns the document that came before a run of revisions (SDD-005 section 12.4). current is the
// document after them and inverses holds the stored inverse of each revision, newest first. A primitive that does
// not apply means the log and the document disagree, which is an error, never a partial document.
func Rebuild(current *Document, inverses [][]command.Primitive) (*Document, error) {
	var prims []command.Primitive

	for _, inv := range inverses {
		prims = append(prims, inv...)
	}

	res, skipped := ApplyPrimitives(current, prims, nil)
	if len(skipped) > 0 {
		s := skipped[0]

		return nil, &rebuildError{s}
	}

	return res.Doc, nil
}

type rebuildError struct{ s command.Skipped }

func (e *rebuildError) Error() string {
	return "primitive " + strconv.Itoa(
		e.s.PrimitiveIndex,
	) + " (" + e.s.Primitive.Type + " " + e.s.Primitive.Collection + " " +
		e.s.Primitive.ID + ") was skipped: " + e.s.Reason
}
