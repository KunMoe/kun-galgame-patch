package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/markdown"
	"kun-galgame-patch-api/pkg/jsonb"
	"kun-galgame-patch-api/pkg/userclient"
)

type PatchSummary struct {
	ID                  int              `json:"id"`
	VndbID              string           `json:"vndb_id"`
	Banner              string           `json:"banner"`
	EffectiveBannerHash string           `json:"effective_banner_hash"`
	Name                PatchSummaryName `json:"name"`
}

type PatchSummaryName struct {
	EnUs        string `json:"en-us"`
	JaJp        string `json:"ja-jp"`
	ZhCn        string `json:"zh-cn"`
	ZhTw        string `json:"zh-tw"`
	DisplayName string `json:"display_name,omitempty"`
	Latin       string `json:"latin,omitempty"`
}

func renderNote(src string) string {
	if src == "" {
		return ""
	}
	return markdown.MustRender(src)
}

type JSONArray = jsonb.Strings

// LocalOnlyIDBase starts the id band for a page catalog cannot name. Every
// other page id IS a catalog work id (migration 037). A page is parked here
// because leaving it on a small integer means catalog eventually mints a work
// with that number and the two collide in silence. The 27 the renumber parked
// were all settled onto real works by cmd/settle-local-pages.
const LocalOnlyIDBase = 1_500_000_000

func IsLocalOnly(patchID int) bool { return patchID >= LocalOnlyIDBase }

type Patch struct {
	ID                 int       `json:"id"`
	VndbID             string    `json:"vndb_id"`
	BangumiID          *int      `json:"bangumi_id"`
	Status             int       `json:"status"`
	Download           int       `json:"download"`
	View               int       `json:"view"`
	ResourceUpdateTime time.Time `json:"resource_update_time"`
	Type               JSONArray `json:"type"`
	Language           JSONArray `json:"language"`
	Platform           JSONArray `json:"platform"`
	FavoriteCount      int       `json:"favorite_count"`
	ContributeCount    int       `json:"contribute_count"`
	CommentCount       int       `json:"comment_count"`
	ResourceCount      int       `json:"resource_count"`

	// Catalog's display verdict for this work, mirrored by the changes cron
	// (migration 032). NULL means not yet mirrored, and NULL PASSES the gate.
	//
	// Read-only (`->`): a writable field here would let any Save of a Patch
	// built without loading this column blank a mirrored verdict back to NULL.
	// The flag also binds db.Model(&Patch{}).UpdateColumn, which drops the
	// assignment and runs nothing, so the cron writes it with raw SQL.
	ContentLimit *string `json:"-"`

	// Stamped by the same cron while catalog has the work deleted (051), and
	// read-only for the same reason.
	CatalogDeletedAt     *time.Time `json:"-"`
	CatalogDeletedReason *string    `json:"-"`

	IsStub bool `json:"-"`

	Published bool `json:"-"`

	CreatorID *int `json:"-"`

	ReleaseDate *time.Time `json:"release_date"`

	UserID  int       `json:"user_id"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`

	User *PatchUser `json:"user,omitempty"`
}

type PatchUser struct {
	ID              int                   `json:"id"`
	Name            string                `json:"name"`
	Avatar          string                `json:"avatar"`
	AvatarImageHash string                `json:"avatar_image_hash"`
	Roles           []string              `json:"roles,omitempty"`
	SiteRoles       []string              `json:"site_roles,omitempty"`
	Cosmetics       *userclient.Cosmetics `json:"cosmetics,omitempty"`
}

func NewPatchUser(b *userclient.Brief) *PatchUser {
	if b == nil {
		return nil
	}
	return &PatchUser{
		ID:              int(b.ID),
		Name:            b.Name,
		Avatar:          b.Avatar,
		AvatarImageHash: b.AvatarImageHash,
		Roles:           b.Roles,
		SiteRoles:       b.SiteRoles,
		Cosmetics:       b.Cosmetics,
	}
}

func RenderResourceNotes(rs []PatchResource) {
	for i := range rs {
		rs[i].NoteHTML = renderNote(rs[i].Note)
	}
}

func StripResourceSecrets(rs []PatchResource) {
	for i := range rs {
		rs[i].Content = ""
		rs[i].S3Key = ""
		rs[i].Code = ""
		rs[i].Password = ""
		rs[i].ArchiveComment = ""
	}
}

type PatchResource struct {
	ID                    int       `json:"id"`
	Storage               string    `json:"storage"`
	Name                  string    `json:"name"`
	ModelName             string    `json:"model_name"`
	LocalizationGroupName string    `json:"localization_group_name"`
	Size                  string    `json:"size"`
	Code                  string    `json:"code"`
	Password              string    `json:"password"`
	Note                  string    `json:"note"`
	ArchiveComment        string    `json:"archive_comment"`
	Blake3                string    `json:"blake3"`
	S3Key                 string    `json:"s3_key"`
	ArtifactUUID          string    `json:"-"` // every resource list once served it, and the uuid alone could delete the file via /upload/abort
	Content               string    `json:"content"`
	Type                  JSONArray `json:"type"`
	Language              JSONArray `json:"language"`
	Platform              JSONArray `json:"platform"`
	Download              int       `json:"download"`
	Status                int       `json:"status"`
	DisplayOrder          *int      `json:"display_order"`
	UpdateTime            time.Time `json:"update_time"`
	LikeCount             int       `json:"like_count"`
	UserID                int       `json:"user_id"`
	GalgameID             int       `json:"galgame_id"`
	Created               time.Time `json:"created"`
	Updated               time.Time `json:"updated"`

	User *PatchUser `json:"user,omitempty"`

	NoteHTML string `json:"note_html"`

	DownloadURL string `json:"download_url,omitempty"`

	Patch *PatchSummary `json:"patch,omitempty"`

	IsLiked bool `json:"is_liked"`

	IsFavorite bool `json:"is_favorite"`

	AwaitingPassword bool `json:"awaiting_password"`
}

type PatchComment struct {
	ID         int       `json:"id"`
	Content    string    `json:"content"`
	Edit       string    `json:"edit"`
	LikeCount  int       `json:"like_count"`
	Status     int       `json:"status"`
	ParentID   *int      `json:"parent_id"`
	ResourceID *int      `json:"resource_id,omitempty"`
	UserID     int       `json:"user_id"`
	GalgameID  int       `json:"galgame_id"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`

	User    *PatchUser     `json:"user,omitempty"`
	Replies []PatchComment `json:"reply"`

	IsLiked bool `json:"is_liked"`

	ContentHTML string `json:"content_html"`

	Patch *PatchSummary `json:"patch,omitempty"`
}

type PatchLink struct {
	ID        int       `json:"id"`
	GalgameID int       `json:"galgame_id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

type UserPatchContributeRelation struct {
	ID        int       `json:"id"`
	UserID    int       `json:"user_id"`
	GalgameID int       `json:"galgame_id"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

type UserPatchCommentLikeRelation struct {
	ID        int       `json:"id"`
	UserID    int       `json:"user_id"`
	CommentID int       `json:"comment_id"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

type UserPatchResourceLikeRelation struct {
	ID         int       `json:"id"`
	UserID     int       `json:"user_id"`
	ResourceID int       `json:"resource_id"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
}

type UserPatchResourceFavoriteRelation struct {
	ID         int       `json:"id"`
	UserID     int       `json:"user_id"`
	ResourceID int       `json:"resource_id"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
}

type PatchResourceFileHistory struct {
	ID              int64     `json:"id"`
	ResourceID      int       `json:"resource_id"`
	OldStorage      string    `json:"old_storage"`
	OldS3Key        string    `json:"old_s3_key"`
	OldArtifactUUID string    `json:"old_artifact_uuid"`
	OldBlake3       string    `json:"old_blake3"`
	OldSize         string    `json:"old_size"`
	OldContent      string    `json:"old_content"`
	Reason          string    `json:"reason"`
	ActorID         int       `json:"actor_id"`
	ActorRole       int       `json:"actor_role"`
	CreatedAt       time.Time `json:"created_at"`
}

type ResourceFieldChange struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type ResourceChangeList []ResourceFieldChange

func (c *ResourceChangeList) Scan(value any) error {
	if value == nil {
		*c = ResourceChangeList{}
		return nil
	}
	var bytes []byte
	switch v := value.(type) {
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return fmt.Errorf("failed to unmarshal ResourceChangeList: %v", value)
	}
	if len(bytes) == 0 || string(bytes) == "null" {
		*c = ResourceChangeList{}
		return nil
	}
	return json.Unmarshal(bytes, c)
}

func (c ResourceChangeList) Value() (driver.Value, error) {
	if c == nil {
		return "[]", nil
	}
	return json.Marshal(c)
}

type PatchResourceRevision struct {
	ID         int64              `json:"id"`
	ResourceID int                `json:"resource_id"`
	Action     string             `json:"action"`
	Changes    ResourceChangeList `json:"changes"`
	Reason     string             `json:"reason"`
	ActorID    int                `json:"actor_id"`
	ActorRole  int                `json:"actor_role"`
	CreatedAt  time.Time          `json:"created_at"`
}
