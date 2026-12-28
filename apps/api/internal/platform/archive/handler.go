package archive

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/infrastructure/httpapi"
	"kun-galgame-patch-api/internal/platform/archive/sqlcgen"
	"kun-galgame-patch-api/internal/platform/galgame/filter"
	patchRepo "kun-galgame-patch-api/internal/platform/patch/repository"
	"kun-galgame-patch-api/pkg/artifactclient"
	apperrors "kun-galgame-patch-api/pkg/errors"
	"kun-galgame-patch-api/pkg/ziprange"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
)

const (
	fileContentTimeout = 3 * time.Minute
	fileContentPolicy  = "default-src 'none'; style-src 'unsafe-inline'; sandbox"
)

var errArchiveRead = apperrors.New(50200, "读取文件失败，请稍后再试", http.StatusBadGateway)

type Handler struct {
	q       *sqlcgen.Queries
	patches *patchRepo.PatchRepository
	art     *artifactclient.Client
	opener  *ziprange.Opener
}

func NewHandler(db database.Conn, patches *patchRepo.PatchRepository, art *artifactclient.Client) *Handler {
	return &Handler{q: sqlcgen.New(db), patches: patches, art: art, opener: ziprange.NewOpener(http.DefaultClient, 64<<20)}
}

// refuseHidden applies the resource page's own gate: the work must be listable
// under the reader's content limit; listFiles and GetListedFile add that the
// resource is public and hosted.
func (h *Handler) refuseHidden(ctx context.Context, id int, contentLimit string) error {
	var w database.Where
	w.And(`patch.id = (SELECT galgame_id FROM patch_resource WHERE id = ?)`, id)
	patchRepo.WhereListable(&w, contentLimit)
	n, err := h.patches.CountPatches(ctx, w)
	if err != nil {
		return err
	}
	if n == 0 {
		return apperrors.ErrNotFound("resource not found")
	}
	return nil
}

type filesInput struct {
	httpapi.PathID
	filter.Audience
	Full bool `query:"full" doc:"List every file instead of an outline"`
}

type filesAnswer struct {
	Listing *Listing `json:"listing"`
	Preview []Kind   `json:"preview"`
}

func (h *Handler) Files(ctx context.Context, in *filesInput) (*filesAnswer, error) {
	if err := h.refuseHidden(ctx, in.ID, in.Limited()); err != nil {
		return nil, err
	}
	listing, err := h.listFiles(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if listing != nil && !in.Full {
		listing.Outline()
	}
	return &filesAnswer{Listing: listing, Preview: Kinds}, nil
}

type fileContentInput struct {
	httpapi.PathID
	filter.Audience
	Path string `query:"path" required:"true" doc:"The file's path inside the archive"`
}

type fileContent struct {
	ContentType         string `header:"Content-Type"`
	ContentLength       int64  `header:"Content-Length"`
	ContentDisposition  string `header:"Content-Disposition"`
	ContentTypeOptions  string `header:"X-Content-Type-Options"`
	ContentPolicy       string `header:"Content-Security-Policy"`
	CacheControl        string `header:"Cache-Control"`
	ContentWasTruncated string `header:"X-Content-Truncated"`
	Body                func(huma.Context)
}

func (h *Handler) FileContent(ctx context.Context, in *fileContentInput) (*fileContent, error) {
	kind, mediaType, ok := Lookup(in.Path)
	if !ok {
		return nil, apperrors.ErrBadRequest("该类型的文件不支持在线查看")
	}
	if err := h.refuseHidden(ctx, in.ID, in.Limited()); err != nil {
		return nil, err
	}
	src, err := h.q.GetListedFile(ctx, sqlcgen.GetListedFileParams{ID: in.ID, Path: in.Path})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound("文件不存在")
	}
	if err != nil {
		return nil, err
	}
	if src.Size > kind.MaxBytes && !kind.Truncate {
		return nil, apperrors.ErrBadRequest("文件太大，无法在线查看")
	}

	ctx, cancel := context.WithTimeout(ctx, fileContentTimeout)
	content, refused := h.open(ctx, src, in.Path, kind.MaxBytes)
	if refused != nil {
		cancel()
		return nil, refused
	}
	out := &fileContent{
		ContentType:        mediaType,
		ContentLength:      content.Size,
		ContentDisposition: inlineDisposition(in.Path),
		ContentTypeOptions: "nosniff",
		ContentPolicy:      fileContentPolicy,
		CacheControl:       "private, max-age=3600",
	}
	if kind.Key != "save" {
		out.Body = func(hc huma.Context) {
			defer cancel()
			defer content.Close()
			if _, err := io.Copy(hc.BodyWriter(), content); err != nil {
				slog.Debug("archive file copy ended early", "path", in.Path, "error", err)
			}
		}
		return out, nil
	}

	defer cancel()
	data, err := io.ReadAll(content)
	_ = content.Close()
	if err != nil {
		slog.Warn("archive file read failed", "path", in.Path, "error", err)
		return nil, errArchiveRead
	}
	text, err := decodeSave(in.Path, data)
	if err != nil {
		return nil, apperrors.ErrBadRequest("无法解析这个存档")
	}
	if len(text) > saveTextLimit {
		text = text[:saveTextLimit]
		out.ContentWasTruncated = "true"
	}
	out.ContentLength = int64(len(text))
	out.Body = func(hc huma.Context) { _, _ = hc.BodyWriter().Write(text) }
	return out, nil
}

func (h *Handler) open(ctx context.Context, src sqlcgen.GetListedFileRow, name string, limit int64) (*ziprange.Content, *apperrors.AppError) {
	if h.art == nil || !h.art.Configured() {
		return nil, apperrors.New(50300, "站内文件服务暂不可用", http.StatusServiceUnavailable)
	}
	dl, err := h.art.Download(ctx, src.ArtifactUUID)
	if err != nil {
		slog.Warn("archive file download url failed", "uuid", src.ArtifactUUID, "error", err)
		return nil, errArchiveRead
	}
	content, err := h.opener.Open(ctx, src.ArtifactUUID, dl.Url, name, limit)
	switch {
	case err == nil:
		return content, nil
	case errors.Is(err, ziprange.ErrNotFound):
		return nil, apperrors.ErrNotFound("文件不存在")
	case errors.Is(err, ziprange.ErrUnsupported):
		return nil, apperrors.ErrBadRequest("该文件无法在线查看")
	default:
		slog.Warn("archive file read failed", "path", name, "error", err)
		return nil, errArchiveRead
	}
}

func inlineDisposition(name string) string {
	if v := mime.FormatMediaType("inline", map[string]string{"filename": path.Base(name)}); v != "" {
		return v
	}
	return "inline"
}
