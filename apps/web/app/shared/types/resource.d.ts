// Matches apps/api/internal/platform/patch/model/model.go PatchResource.
interface PatchResource {
  id: number
  storage: string
  name: string
  model_name: string
  size: string
  type: string[]
  language: string[]
  platform: string[]
  note: string
  note_html: string
  blake3?: string
  s3_key?: string
  content?: string
  // Resolved absolute download URL for artifact-backed rows, filled by the
  // /link (and detail) endpoints after the access gates pass. Empty for legacy
  // rows (the FE builds those from content via resolveDownloadLinks).
  download_url?: string
  code?: string
  password?: string
  // Plain text, not markdown: the comment the author's original archive
  // carried, which the passwordless zip that replaced it cannot.
  archive_comment?: string
  // The file is encrypted and its password field does not open it.
  awaiting_password?: boolean
  like_count: number
  is_liked?: boolean
  // Per-resource subscription state (filled on GET /resource/:id for the
  // logged-in viewer). When true the user is notified on this resource's
  // file/link updates. Drives the "收藏资源" button.
  is_favorite?: boolean
  status?: number
  // 1-based position among the page's pinned resources; null = unpinned,
  // which the API shuffles on every read.
  display_order?: number | null
  download: number
  user_id?: number
  galgame_id: number
  created: string
  // `update_time` is the canonical 更改时间: creation time on insert, bumped
  // to now() only on a real re-edit (matches next-api update_time: new Date()).
  // `updated` is gorm autoUpdateTime — bumps on ANY row write (incl.
  // download/like increments), so it is NOT a reliable edit timestamp.
  update_time?: Date | string
  updated: string
  user: KunUser
  // Populated only by global resource lists (/api/v1/resource, /api/v1/home).
  patch?: PatchSummary | null
}

// A multipart upload started but not completed, persisted in localStorage per
// galgame (useResourceResumeUploads) so the publish modal can surface "you have
// unfinished uploads" across page reloads. The already-uploaded parts live in B2
// on the artifact side, so a resume only re-sends the missing ones. The browser
// can't read a file by path, so resuming needs the user to re-select it (matched
// by size+lastModified, so a moved/renamed file still resumes; any content edit
// changes size/mtime, keeping it the same version). name is display-only;
// progress is the last-known % so the resume list shows how far it got.
interface PatchPendingUpload {
  artifactUuid: string
  name: string
  size: number
  lastModified: number
  progress: number
  updatedAt: number
}

// Backwards-compat alias: `note_html` is now part of PatchResource itself.
type PatchResourceHtml = PatchResource

type HomeResource = PatchResource

// D11 + D12: the resource detail page receives a lightweight owning-patch card
// that is really just the enricher GalgameCard shape. We re-use GalgameCard
// rather than redefine it so the fields stay in lockstep with the backend.
interface PatchResourceDetail {
  resource: PatchResourceHtml
  patch: GalgameCard | null
  // Other resources of the same patch; topped up with random popular ones
  // from other patches when the same patch has < 5 (mirrors next-web).
  recommendations: PatchResource[]
}

// GET /upload/quota: the reader's own tier in bytes; daily_limit -1 = unlimited.
interface UploadQuota {
  max_file_size: number
  daily_limit: number
  used_today: number
}

// /admin/setting/upload, in whole GiB; daily_gib 0 = unlimited.
interface UploadTierSetting {
  max_file_gib: number
  daily_gib: number
}

interface AdminUploadTiers {
  tiers: Record<'user' | 'creator' | 'moderator' | 'admin', UploadTierSetting>
  max_file_cap_gib: number
}
