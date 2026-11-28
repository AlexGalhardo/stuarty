package assets_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/AlexGalhardo/stuarty/service/assets"
)

// The files kept with no project, in memory: one row per owner and hash.
func (m *memStore) loose() map[string]*assets.Loose {
	if m.kept == nil {
		m.kept = map[string]*assets.Loose{}
	}

	return m.kept
}

func (m *memStore) PutLoose(_ context.Context, row assets.Loose) error {
	key := row.Owner + "|" + row.Hash
	if _, ok := m.loose()[key]; ok && !m.removed[key] {
		return nil
	}

	delete(m.removed, key)

	r := row
	m.loose()[key] = &r

	return nil
}

func (m *memStore) ListLoose(_ context.Context, owner string) ([]assets.Loose, error) {
	var out []assets.Loose

	for key, r := range m.loose() {
		if r.Owner == owner && !m.removed[key] {
			out = append(out, *r)
		}
	}

	slices.SortFunc(out, func(a, b assets.Loose) int { return strings.Compare(a.Hash, b.Hash) })

	return out, nil
}

func (m *memStore) GetLoose(_ context.Context, owner, hash string) (assets.Loose, error) {
	key := owner + "|" + hash
	if r, ok := m.loose()[key]; ok && !m.removed[key] {
		return *r, nil
	}

	return assets.Loose{}, assets.ErrNotFound
}

func (m *memStore) SetLooseName(_ context.Context, owner, hash, name string) error {
	if r, ok := m.loose()[owner+"|"+hash]; ok {
		r.Name = name
	}

	return nil
}

func (m *memStore) RemoveLoose(ctx context.Context, owner, hash string, _ int64) error {
	if _, err := m.GetLoose(ctx, owner, hash); err != nil {
		return err
	}

	if m.removed == nil {
		m.removed = map[string]bool{}
	}

	m.removed[owner+"|"+hash] = true

	return nil
}

func TestLooseRowsBelongToTheirOwner(t *testing.T) {
	ctx := context.Background()
	st := newStore()

	if err := st.PutLoose(ctx, assets.Loose{Owner: "a", Hash: "sha256:1", Name: "one"}); err != nil {
		t.Fatal(err)
	}

	if _, err := st.GetLoose(ctx, "b", "sha256:1"); !errors.Is(err, assets.ErrNotFound) {
		t.Fatalf("another owner reads the row: %v", err)
	}

	if err := st.RemoveLoose(ctx, "b", "sha256:1", 1); !errors.Is(err, assets.ErrNotFound) {
		t.Fatalf("another owner removes the row: %v", err)
	}

	if err := st.RemoveLoose(ctx, "a", "sha256:1", 1); err != nil {
		t.Fatal(err)
	}

	if list, _ := st.ListLoose(ctx, "a"); len(list) != 0 {
		t.Fatalf("a removed row is listed: %+v", list)
	}
}
