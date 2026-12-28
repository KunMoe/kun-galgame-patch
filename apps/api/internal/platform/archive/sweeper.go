package archive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"kun-galgame-patch-api/internal/platform/archive/sqlcgen"
	"kun-galgame-patch-api/pkg/artifactclient"
	"kun-galgame-patch-api/pkg/ziprange"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	perFileTimeout = 30 * time.Second
	sweepBatch     = 100
)

type Sweeper struct {
	q    *sqlcgen.Queries
	art  *artifactclient.Client
	http *http.Client
}

func NewSweeper(pool *pgxpool.Pool, art *artifactclient.Client) *Sweeper {
	return &Sweeper{q: sqlcgen.New(pool), art: art, http: &http.Client{}}
}

func (s *Sweeper) Configured() bool {
	return s != nil && s.art != nil && s.art.Configured()
}

type Summary struct {
	Ready, Unsupported, Failed, Deleted int
}

func (s *Sweeper) Run(ctx context.Context) (Summary, error) {
	var sum Summary
	if !s.Configured() {
		return sum, nil
	}
	uuids, err := s.q.ListUnlistedArtifacts(ctx, sweepBatch)
	if err != nil {
		return sum, err
	}
	for _, uuid := range uuids {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		res := s.readOne(ctx, uuid)
		if err := s.upsert(ctx, uuid, res); err != nil {
			if ctx.Err() != nil {
				return sum, ctx.Err()
			}
			sum.Failed++
			continue
		}
		switch res.state {
		case "ready":
			sum.Ready++
		case "unsupported":
			sum.Unsupported++
		default:
			sum.Failed++
		}
	}
	deleted, err := s.q.DeleteOrphanListings(ctx)
	sum.Deleted = int(deleted)
	return sum, err
}

type readResult struct {
	state   string
	listing ziprange.Listing
	errText string
}

func (s *Sweeper) readOne(parent context.Context, uuid string) readResult {
	ctx, cancel := context.WithTimeout(parent, perFileTimeout)
	defer cancel()
	dl, err := s.art.Download(ctx, uuid)
	if err != nil {
		return readResult{state: "failed", errText: err.Error()}
	}
	listing, err := ziprange.List(ctx, s.http, dl.Url)
	if errors.Is(err, ziprange.ErrUnsupported) {
		return readResult{state: "unsupported", errText: err.Error()}
	}
	if err != nil {
		return readResult{state: "failed", errText: err.Error()}
	}
	return readResult{state: "ready", listing: listing}
}

func (s *Sweeper) upsert(ctx context.Context, uuid string, res readResult) error {
	entries := res.listing.Entries
	if entries == nil {
		entries = []ziprange.Entry{}
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	l := res.listing
	return s.q.PutListing(ctx, sqlcgen.PutListingParams{
		ArtifactUUID: uuid, State: res.state, Entries: raw, FileCount: l.FileCount, DirCount: l.DirCount,
		TotalBytes: l.TotalBytes, Error: res.errText,
	})
}
