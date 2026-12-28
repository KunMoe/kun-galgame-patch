package history

import (
	"context"
	"errors"
	"testing"
	"time"

	"kun-galgame-patch-api/pkg/catalogv2"
	"kun-galgame-patch-api/pkg/upstream"
)

type fakeCatalog struct {
	Catalog
	privacy   catalogv2.BrowsingHistoryPrivacy
	recordErr error
}

func (f fakeCatalog) BrowsingHistoryPrivacy(context.Context, string) (catalogv2.BrowsingHistoryPrivacy, error) {
	return f.privacy, nil
}

func (f fakeCatalog) RecordWorkView(context.Context, string, int64) error { return f.recordErr }

func TestResourcesShowNothingOnceTheAccountSwitchedOffElsewhere(t *testing.T) {
	svc := NewService(nil, fakeCatalog{privacy: catalogv2.BrowsingHistoryPrivacy{BrowsingHistory: "off"}}, nil, nil, nil)
	page, err := svc.Resources(context.Background(), 7, "tok", "sfw", "")
	if err != nil {
		t.Fatalf("Resources: %v", err)
	}
	if page.Items == nil || len(page.Items) != 0 || page.NextCursor != "" {
		t.Fatalf("page = %+v, want an empty list", page)
	}
}

func TestRecordWorkTreatsAWorkNoLongerLiveAsRecorded(t *testing.T) {
	gone := &upstream.Error{Service: "catalog", Kind: upstream.NotFound, Status: 404, Code: "NOT_FOUND"}
	if err := NewService(nil, fakeCatalog{recordErr: gone}, nil, nil, nil).
		RecordWork(context.Background(), "tok", 58); err != nil {
		t.Fatalf("RecordWork on a 404 = %v, want nil", err)
	}
	down := &upstream.Error{Service: "catalog", Kind: upstream.Unavailable, Status: 503}
	if err := NewService(nil, fakeCatalog{recordErr: down}, nil, nil, nil).
		RecordWork(context.Background(), "tok", 58); !errors.Is(err, down) {
		t.Fatalf("RecordWork on a 503 = %v, want the failure", err)
	}
}

func TestCursorRoundTrips(t *testing.T) {
	at, id, ok := parseCursor(formatCursor(time.UnixMicro(1764230400123456), 42))
	if !ok || id != 42 || at.UnixMicro() != 1764230400123456 {
		t.Fatalf("round trip = %v %d %v", at, id, ok)
	}
	for _, bad := range []string{"", "123", "x_1", "1_x", "1_0"} {
		if _, _, ok := parseCursor(bad); ok {
			t.Errorf("parseCursor(%q) accepted", bad)
		}
	}
}
