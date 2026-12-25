package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/AlexGalhardo/stuarty/service"
	pub "github.com/AlexGalhardo/stuarty/service/publish"
)

// Plan 008 Step 3: ItemsForProjects and PublicationsForProjects return the exact same rows per project as the
// per-project Items and OfProject methods.
func TestBatchQueriesMatchPerProjectQueries(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st := openStore(t, newDir(t), Options{})

	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	nowMs := now.UnixMilli()

	// Create three projects: p1 has items and publications, p2 has items only, p3 is empty.
	for _, id := range []string{"prj_batch00001", "prj_batch00002", "prj_batch00003"} {
		if err := st.Productions().Create(ctx, service.ProductionHead{
			ID: id, Name: id, State: service.ProjectActive,
			CreatedMs: nowMs, UpdatedMs: nowMs, CreatedBy: "local:ui",
		}); err != nil {
			t.Fatal(err)
		}
	}

	itemsToCreate := []service.ItemRow{
		{
			ID: "itm_b1", ProjectID: "prj_batch00001", Kind: "brief", Title: "Brief",
			Position: 0, State: service.ProjectActive, Body: "b1",
			CreatedMs: nowMs, UpdatedMs: nowMs, CreatedBy: "local:ui",
		},
		{
			ID: "itm_b2", ProjectID: "prj_batch00001", Kind: "text", Title: "Script", TextKind: "script",
			Position: 1, State: service.ProjectActive, Body: "hello world",
			CreatedMs: nowMs, UpdatedMs: nowMs, CreatedBy: "local:ui",
		},
		{
			ID: "itm_b3", ProjectID: "prj_batch00002", Kind: "text", Title: "Copy", TextKind: "copy",
			Position: 0, State: service.ProjectActive, Body: "second project",
			CreatedMs: nowMs, UpdatedMs: nowMs, CreatedBy: "local:ui",
		},
	}

	for _, it := range itemsToCreate {
		if err := st.Productions().CreateItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}

	p := pub.Publication{
		ID: "pub_batch1", ProjectID: "prj_batch00001", Title: "Post 1", Text: "caption",
		CreatedAt: now, UpdatedAt: now, CreatedBy: "local:ui",
		Targets: []pub.Target{
			{
				ID: "tgt_b1", PublicationID: "pub_batch1", Position: 0, ConnectionID: "conn_1",
				Network: "youtube", Fields: pub.Fields{Title: "video"}, State: pub.TargetState("draft"),
				CreatedAt: now, UpdatedAt: now,
			},
		},
	}
	if err := st.Publications().Insert(ctx, &p); err != nil {
		t.Fatal(err)
	}

	type itemsBatcher interface {
		ItemsForProjects(ctx context.Context, projectIDs []string) (map[string][]service.ItemRow, error)
	}

	type pubsBatcher interface {
		PublicationsForProjects(ctx context.Context, projectIDs []string) (map[string][]pub.Publication, error)
	}

	ib, ok := st.Productions().(itemsBatcher)
	if !ok {
		t.Fatal("Productions() does not implement ItemsForProjects")
	}

	pb, ok := st.Publications().(pubsBatcher)
	if !ok {
		t.Fatal("Publications() does not implement PublicationsForProjects")
	}

	ids := []string{"prj_batch00001", "prj_batch00002", "prj_batch00003"}

	gotItems, err := ib.ItemsForProjects(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}

	gotPubs, err := pb.PublicationsForProjects(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range ids {
		wantItems, err := st.Productions().Items(ctx, id)
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(gotItems[id], wantItems) {
			t.Errorf("ItemsForProjects[%s] = %+v, want %+v", id, gotItems[id], wantItems)
		}

		wantPubs, err := st.Publications().OfProject(ctx, id)
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(gotPubs[id], wantPubs) {
			t.Errorf("PublicationsForProjects[%s] = %+v, want %+v", id, gotPubs[id], wantPubs)
		}
	}

	// Empty input returns empty maps without error.
	if empty, err := ib.ItemsForProjects(ctx, nil); err != nil || len(empty) != 0 {
		t.Errorf("empty ItemsForProjects = %v, %v", empty, err)
	}

	if empty, err := pb.PublicationsForProjects(ctx, nil); err != nil || len(empty) != 0 {
		t.Errorf("empty PublicationsForProjects = %v, %v", empty, err)
	}
}
