package assets

import (
	"context"
	"errors"

	"github.com/AlexGalhardo/stuarty/core/asset"
)

// ErrNotFound is returned by Store.Get for a hash with no library row.
var ErrNotFound = errors.New("assets: no library row")

// Row is the library side of one asset of one owner (SDD-005 section 5.5.1).
type Row struct {
	Owner       string
	Hash        string
	Origin      asset.Origin
	Description string
	Reusable    bool
	SoundKind   string   // music, voice or effect; empty when not set (SDD-011 section 14.12)
	Tags        []string // normalized, sorted
	CreatedBy   string
	CreatedMs   int64
	UpdatedMs   int64
}

// Store is the persistence the library needs. Inside a transaction it is bound to it. The library side belongs
// to an owner (the user in network mode, the empty string in local mode): every method reads and writes the rows
// of that owner only, so two users who hold the same bytes never see each other's record (VV-254).
type Store interface {
	// Get returns the row of a hash; ErrNotFound when there is none.
	Get(ctx context.Context, owner, hash string) (Row, error)
	// GetMany returns the rows that exist among the hashes.
	GetMany(ctx context.Context, owner string, hashes []string) (map[string]Row, error)
	// Put writes the row and its tags, replacing the ones there, and refreshes the search row of the hash. The owner is row.Owner.
	Put(ctx context.Context, row Row) error
	// Reindex refreshes the search row of a hash for an owner: the names the owner's projects know it by, its tags and its origin text.
	Reindex(ctx context.Context, owner, hash string) error
	// Search returns the hashes of the owner whose search row matches the expression made by asset.SearchQuery.
	Search(ctx context.Context, owner, match string) (map[string]bool, error)
	LooseStore
}

// Loose is a file an owner keeps in the library with no project: a row of library_assets (SDD-005 section 5.5.2).
type Loose struct {
	Owner     string
	Hash      string
	Name      string
	Kind      string // image, video, audio or lut; empty until the ingest says
	CreatedMs int64
}

// LooseStore is the persistence of the files kept with no project. Like Store, every method reads and writes the
// rows of one owner only.
type LooseStore interface {
	// PutLoose keeps a file: a new row, or the row of a file the owner had removed, which comes back with the new
	// name and time. A file already kept keeps its row.
	PutLoose(ctx context.Context, row Loose) error
	// ListLoose returns the files the owner keeps, oldest first.
	ListLoose(ctx context.Context, owner string) ([]Loose, error)
	// GetLoose returns a kept file; ErrNotFound when the owner does not keep the hash.
	GetLoose(ctx context.Context, owner, hash string) (Loose, error)
	// SetLooseName changes the display name of a kept file; it does nothing when the owner does not keep it.
	SetLooseName(ctx context.Context, owner, hash, name string) error
	// RemoveLoose stops keeping a file at atMs; ErrNotFound when the owner does not keep the hash.
	RemoveLoose(ctx context.Context, owner, hash string, atMs int64) error
}
