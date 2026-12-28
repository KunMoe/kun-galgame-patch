package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type FileEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Files int    `json:"files,omitempty"`
	Items int    `json:"items,omitempty"`
}

// State is pending until the sweeper has read the file, unsupported when it is
// not a zip (a rar or 7z the forge has not normalized yet).
type Listing struct {
	State      string      `json:"state"`
	FileCount  int         `json:"file_count"`
	DirCount   int         `json:"dir_count"`
	TotalBytes int64       `json:"total_bytes"`
	Entries    []FileEntry `json:"entries"`
	Truncated  bool        `json:"truncated"`
}

// listFiles answers nil for a resource that is not public or not hosted here.
func (h *Handler) listFiles(ctx context.Context, resourceID int) (*Listing, error) {
	row, err := h.q.GetListing(ctx, resourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l := &Listing{State: row.State, Entries: []FileEntry{}}
	if row.State != "ready" {
		return l, nil
	}
	l.FileCount, l.DirCount, l.TotalBytes = *row.FileCount, *row.DirCount, *row.TotalBytes
	if err := json.Unmarshal(row.Entries, &l.Entries); err != nil {
		return nil, fmt.Errorf("listing of resource %d: %w", resourceID, err)
	}
	return l, nil
}
