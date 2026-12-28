package repository

import (
	"context"
	"strconv"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/admin/repository/sqlcgen"
	patchMerge "kun-galgame-patch-api/internal/platform/patch/merge"

	"github.com/jackc/pgx/v5"
)

type PurgePreviewCounts struct {
	UserExists          bool
	Comments            int64
	Resources           int64
	ResourceLikes       int64
	Contributes         int64
	ChatMemberships     int64
	ChatMessages        int64
	PrivateMessages     int64
	OwnedPatches        int64
	OwnedPatchResources int64
	MiscTraces          int64
}

// PurgePreview leaves Comments to the caller: they live in the community
// primitive, which counts one author's. It has no face that counts the likes one
// user gave, so those appear only in the purge's own report.
func (r *AdminRepository) PurgePreview(ctx context.Context, userID int, includeOwnedPatches bool) (*PurgePreviewCounts, error) {
	n, err := r.q.PreviewPurge(ctx, userID)
	if err != nil {
		return nil, err
	}
	c := &PurgePreviewCounts{
		UserExists: n.UserExists, Resources: n.Resources, ResourceLikes: n.ResourceLikes, Contributes: n.Contributes,
		ChatMemberships: n.ChatMemberships, ChatMessages: n.ChatMessages, PrivateMessages: n.PrivateMessages,
		OwnedPatches: n.OwnedPatches, MiscTraces: n.MiscTraces,
	}
	if includeOwnedPatches {
		c.OwnedPatchResources = n.OwnedPatchResources
	}
	return c, nil
}

func (r *AdminRepository) CollectUserArtifactUUIDs(ctx context.Context, userID int, includeOwnedPatches bool) ([]string, error) {
	return r.q.ListUserArtifactUUIDs(ctx, sqlcgen.ListUserArtifactUUIDsParams{
		UserID: userID, IncludeOwnedPatches: includeOwnedPatches,
	})
}

// PurgeUser with heirUID 0 has no fallback owner: a kept page goes to its
// earliest other publisher, and a page with none is deleted.
func (r *AdminRepository) PurgeUser(ctx context.Context, userID int, purgeOwnedPatches bool, heirUID int) (handedOver int64, err error) {
	err = database.InTx(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		touchedPatches, err := q.ListTouchedPatchIDs(ctx, userID)
		if err != nil {
			return err
		}
		likedResources, err := q.ListLikedResourceIDs(ctx, userID)
		if err != nil {
			return err
		}
		for _, step := range []func(context.Context, int) error{
			q.DeleteFrozenFollows, q.DeleteUserFileHistory, q.DeleteMessagesAboutUserResources,
		} {
			if err := step(ctx, userID); err != nil {
				return err
			}
		}
		if handedOver, err = settleOwnedPages(ctx, q, userID, purgeOwnedPatches, heirUID); err != nil {
			return err
		}
		if err := purgeMergeSnapshots(ctx, q, userID, purgeOwnedPatches, heirUID); err != nil {
			return err
		}
		for _, step := range []func(context.Context, int) error{
			q.DeletePermissionOverrides, q.DeleteHistoryControl, q.DeleteUser,
		} {
			if err := step(ctx, userID); err != nil {
				return err
			}
		}

		// favorite_count is deliberately not recounted here. Favourites live in
		// catalog folders since the 2026-09-07 cutover and the local counter is
		// kept by settleFavoriteSideEffects; recomputing it from the frozen
		// user_patch_favorite_relation rolled every affected game back to its
		// snapshot value and threw away every heart since.
		for _, id := range touchedPatches {
			if err := patchMerge.Recount(ctx, tx, id); err != nil {
				return err
			}
		}
		return q.RecountResourceLikes(ctx, likedResources)
	})
	return handedOver, err
}

func settleOwnedPages(ctx context.Context, q *sqlcgen.Queries, userID int, purge bool, heirUID int) (handedOver int64, err error) {
	if purge {
		for _, step := range []func(context.Context, int) error{
			q.DeleteMessagesAboutUserPages, q.DeleteMessagesAboutPageResources, q.DeleteUserPages,
		} {
			if err := step(ctx, userID); err != nil {
				return 0, err
			}
		}
		return 0, nil
	}
	if heirUID == 0 {
		pages, err := q.ListUnclaimablePages(ctx, userID)
		if err != nil {
			return 0, err
		}
		for _, step := range []func(context.Context, []int) error{
			q.DeleteMessagesAboutPages, q.DeleteMessagesAboutResourcesOn, q.DeletePages,
		} {
			if err := step(ctx, pages); err != nil {
				return 0, err
			}
		}
	}
	return q.HandOverPages(ctx, sqlcgen.HandOverPagesParams{UserID: userID, HeirID: heirUID})
}

// purgeMergeSnapshots takes the purged user's rows out of the merge records.
// Their pages follow the purge: snapshots of pages it deletes go, so an undo
// cannot bring a purged page back; pages it hands over name the heir.
func purgeMergeSnapshots(ctx context.Context, q *sqlcgen.Queries, userID int, ownedPagesToo bool, heirUID int) error {
	uid := strconv.Itoa(userID)
	if err := q.DeleteUserMergeSnapshots(ctx, uid); err != nil {
		return err
	}
	if ownedPagesToo {
		return q.DeletePageMergeSnapshots(ctx, uid)
	}
	return q.HandOverMergeSnapshots(ctx, sqlcgen.HandOverMergeSnapshotsParams{UserID: uid, HeirID: heirUID})
}
