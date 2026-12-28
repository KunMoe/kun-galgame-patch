package dto

type AdminPaginationRequest struct {
	Page   int    `query:"page" required:"true" minimum:"1"`
	Limit  int    `query:"limit" required:"true" minimum:"1" maximum:"100"`
	Search string `query:"search" maxLength:"300"`
	Status string `query:"status" enum:"all,pending,approved"`
}

type AdminUpdateCommentRequest struct {
	Content string `json:"content" minLength:"1" maxLength:"10007"`
}

type AdminUpdateResourceRequest struct {
	Note string `json:"note" required:"false" maxLength:"10007"`
}

type AdminSettingBoolRequest struct {
	Enabled bool `json:"enabled" required:"false"`
}

// AdminDlsiteSetting is the DLsite purchase entry: LinkTemplate carries
// {workno} and is used until infra mints the work's short link; CouponURL is
// the standing coupon page shown while no campaign runs. Empty turns either off.
type AdminDlsiteSetting struct {
	LinkTemplate string `json:"link_template" required:"false" maxLength:"512"`
	CouponURL    string `json:"coupon_url" required:"false" maxLength:"512"`
}

type AdminStatsRequest struct {
	Days int `query:"days" required:"true" minimum:"1"`
}

type AdminStatsResponse struct {
	NewUser          int64 `json:"new_user"`
	NewActiveUser    int64 `json:"new_active_user"`
	NewGalgame       int64 `json:"new_galgame"`
	NewPatchResource int64 `json:"new_resource"`
}

type AdminStatsSumResponse struct {
	UserCount          int64 `json:"user_count"`
	GalgameCount       int64 `json:"galgame_count"`
	PatchResourceCount int64 `json:"resource_count"`
}

type PurgeUserRequest struct {
	PurgeOwnedPatches bool `json:"purge_owned_patches" required:"false"`
}

type UserPurgePreview struct {
	UserID          int    `json:"user_id"`
	UserExists      bool   `json:"user_exists"`
	Comments        int64  `json:"comments"`
	Resources       int64  `json:"resources"`
	ResourceLikes   int64  `json:"resource_likes"`
	Contributes     int64  `json:"contributes"`
	Following       *int64 `json:"following,omitempty"`
	Followers       *int64 `json:"followers,omitempty"`
	ChatMemberships int64  `json:"chat_memberships"`
	ChatMessages    int64  `json:"chat_messages"`
	PrivateMessages int64  `json:"private_messages"`
	OwnedPatches    int64  `json:"owned_patches"`

	OwnedPatchResources int64 `json:"owned_patch_resources"`

	MiscTraces int64 `json:"misc_traces"`

	// Read, never deleted — see AdminService.catalogFolders for why a purge
	// preview counts something the purge does not touch.
	CatalogFolders     int64  `json:"catalog_folders"`
	CatalogFolderItems int64  `json:"catalog_folder_items"`
	CatalogFolderError string `json:"catalog_folder_error,omitempty"`
}

type UserPurgeResult struct {
	UserID            int   `json:"user_id"`
	UserRowDeleted    bool  `json:"user_row_deleted"`
	SessionsRevoked   int   `json:"sessions_revoked"`
	CommentsPurged    int64 `json:"comments_purged"`
	PatchesHandedOver int64 `json:"patches_handed_over"`
	// Warning is set when the comments were purged upstream but the local purge
	// did not complete; running the purge again finishes it.
	Warning string `json:"warning,omitempty"`
}
