package activitypush

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"kun-galgame-patch-api/internal/platform/community/activitypush/sqlcgen"
)

type presentationClaim = sqlcgen.AnchorPresentationQueue

func refOf(c presentationClaim) anchorRef {
	return anchorRef{Kind: int32(c.AnchorKind), ID: c.AnchorID}
}

// presentationSent is what community last accepted per anchor
// (anchor_presentation_sent).
type presentationSent struct {
	AnchorKind int32
	AnchorID   string
	Revision   int64
	Removed    bool
}

func (s store) claimPresentations(ctx context.Context, limit int) ([]presentationClaim, error) {
	return s.q.ClaimPresentations(ctx, limit)
}

func (s store) presentationsSent(ctx context.Context, refs []anchorRef) (map[anchorRef]presentationSent, error) {
	out := make(map[anchorRef]presentationSent, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	kinds, ids := columns(refs)
	rows, err := s.q.ListPresentationsSent(ctx, sqlcgen.ListPresentationsSentParams{Kinds: kinds, Ids: ids})
	for _, r := range rows {
		a := anchorRef{Kind: int32(r.AnchorKind), ID: r.AnchorID}
		out[a] = presentationSent{AnchorKind: a.Kind, AnchorID: a.ID, Revision: r.Revision, Removed: r.Removed}
	}
	return out, err
}

// recordPresentations keeps the newest accepted revision per anchor, as record
// does for activities.
func (s store) recordPresentations(ctx context.Context, rows []presentationSent) error {
	if len(rows) == 0 {
		return nil
	}
	args := make([]sqlcgen.RecordPresentationSentParams, len(rows))
	for i, r := range rows {
		args[i] = sqlcgen.RecordPresentationSentParams{
			AnchorKind: int(r.AnchorKind), AnchorID: r.AnchorID, Revision: r.Revision, Removed: r.Removed,
		}
	}
	return each(s.q.RecordPresentationSent(ctx, args))
}

func (s store) ackPresentations(ctx context.Context, claims []presentationClaim) error {
	if len(claims) == 0 {
		return nil
	}
	args := make([]sqlcgen.AckPresentationParams, len(claims))
	for i, c := range claims {
		args[i] = sqlcgen.AckPresentationParams(c)
	}
	return each(s.q.AckPresentation(ctx, args))
}

// enqueuePresentations queues anchors the reconcile found drifted.
func (s store) enqueuePresentations(ctx context.Context, refs []anchorRef) error {
	refs = uniqueAnchors(refs)
	if len(refs) == 0 {
		return nil
	}
	kinds, ids := columns(refs)
	return s.q.EnqueuePresentations(ctx, sqlcgen.EnqueuePresentationsParams{Kinds: kinds, Ids: ids})
}

// enqueueUnpresented queues the anchors community holds no live presentation
// for. An anchor already waiting keeps its place.
func (s store) enqueueUnpresented(ctx context.Context, refs []anchorRef) (int, error) {
	sent, err := s.presentationsSent(ctx, refs)
	if err != nil {
		return 0, err
	}
	var missing []anchorRef
	for _, a := range uniqueAnchors(refs) {
		if prev, ok := sent[a]; !ok || prev.Removed {
			missing = append(missing, a)
		}
	}
	if len(missing) == 0 {
		return 0, nil
	}
	kinds, ids := columns(missing)
	n, err := s.q.EnqueueUnpresented(ctx, sqlcgen.EnqueueUnpresentedParams{Kinds: kinds, Ids: ids})
	return int(n), err
}

// columns are refs as the two parallel arrays the queries unnest.
func columns(refs []anchorRef) (kinds []int, ids []string) {
	for _, a := range refs {
		kinds = append(kinds, int(a.Kind))
		ids = append(ids, a.ID)
	}
	return kinds, ids
}

func uniqueAnchors(refs []anchorRef) []anchorRef {
	out := slices.SortedFunc(slices.Values(refs), func(a, b anchorRef) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), strings.Compare(a.ID, b.ID))
	})
	return slices.Compact(out)
}
