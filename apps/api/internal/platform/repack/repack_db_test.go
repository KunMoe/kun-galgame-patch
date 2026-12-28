package repack

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database/testdb"

	"kun-galgame-patch-api/pkg/artifactclient"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	testUser     = 1499999901
	testPatch    = 1499999901
	testResource = 1499999901
	srcUUID      = "00000000-0000-4000-8000-0000000000a1"
	newSrcUUID   = "00000000-0000-4000-8000-0000000000a2"
	repackUUID   = "00000000-0000-4000-8000-0000000000b1"
	repackUUID2  = "00000000-0000-4000-8000-0000000000b2"
	failingUUID  = "00000000-0000-4000-8000-0000000000f1"
)

// Runs only against the launcher-provided TEST_DATABASE_DSN, migrated through
// 050, with `go test -count=1 -p 1`.
func repackDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db := testdb.Open(t)
	clean := func() {
		testdb.Exec(t, db, `DELETE FROM patch WHERE id = $1`, testPatch)
		testdb.Exec(t, db, `DELETE FROM "user" WHERE id = $1`, testUser)
		testdb.Exec(t, db, `DELETE FROM patch_resource_repack_purge WHERE resource_id = $1`, testResource)
	}
	clean()
	t.Cleanup(clean)
	for _, q := range []string{
		`INSERT INTO "user" (id, updated) VALUES (1499999901, now())`,
		`INSERT INTO patch (id, vndb_id, user_id, updated) VALUES (1499999901, 'v-repack-test', 1499999901, now())`,
		`INSERT INTO patch_resource (id, storage, artifact_uuid, user_id, galgame_id, updated)
			VALUES (1499999901, 's3', '` + srcUUID + `', 1499999901, 1499999901, now())`,
	} {
		testdb.Exec(t, db, q)
	}
	return db
}

type anyOwner struct{}

func (anyOwner) RequireOwner(context.Context, string, int) error { return nil }

// artifacts is the artifact service as far as a repack touches it: every uuid
// is a ready public 42-byte file, and DELETE fails for failingUUID.
type artifacts struct {
	mu      sync.Mutex
	deleted []string
}

func (a *artifacts) client(t *testing.T) *artifactclient.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		uuid := strings.TrimPrefix(r.URL.Path, "/api/v1/artifacts/")
		if r.Method == http.MethodDelete {
			if uuid == failingUUID {
				w.WriteHeader(500)
				_, _ = w.Write([]byte(`{"code":50013,"message":"制品存储失败"}`))
				return
			}
			a.mu.Lock()
			a.deleted = append(a.deleted, uuid)
			a.mu.Unlock()
			_, _ = w.Write([]byte(`{"code":0,"message":"成功","data":{"uuid":"` + uuid + `","deleted":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"message":"成功","data":{"uuid":"` + uuid + `","name":"r.zip","file_size":42,"public":true,"status":1}}`))
	}))
	t.Cleanup(srv.Close)
	return artifactclient.New(artifactclient.Config{BaseURL: srv.URL, ClientID: "moyu", ClientSecret: "s"})
}

func request(artifact, source string) AttachRequest {
	return AttachRequest{
		ArtifactUUID: artifact, SourceArtifactUUID: source,
		Blake3: strings.Repeat("ab", 32), Bytes: 42, FileCount: 3, SourceBlake3: strings.Repeat("cd", 32),
	}
}

func queued(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	var out []string
	testdb.Read(t, db, &out, `SELECT artifact_uuid FROM patch_resource_repack_purge WHERE resource_id = $1 ORDER BY artifact_uuid`,
		testResource)
	return out
}

func attached(t *testing.T, db *pgxpool.Pool) string {
	t.Helper()
	var out string
	testdb.Read(t, db, &out, `SELECT artifact_uuid FROM patch_resource_repack WHERE resource_id = $1`, testResource)
	return out
}

func TestRepackLifecycle(t *testing.T) {
	db := repackDB(t)
	art := &artifacts{}
	svc := New(db, art.client(t), anyOwner{})
	ctx := context.Background()

	if _, err := svc.Attach(ctx, testResource, testUser, request(repackUUID, newSrcUUID)); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("attach against a stale source: %v, want ErrSourceChanged", err)
	}
	first, err := svc.Attach(ctx, testResource, testUser, request(repackUUID, srcUUID))
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.Attach(ctx, testResource, testUser, request(repackUUID, srcUUID))
	if err != nil || !again.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("replayed attach: %v, created_at %v -> %v; want a no-op", err, first.CreatedAt, again.CreatedAt)
	}

	testdb.Exec(t, db, `UPDATE patch_resource SET name = 'renamed', artifact_uuid = artifact_uuid WHERE id = $1`,
		testResource)
	if got := attached(t, db); got != repackUUID {
		t.Fatalf("an edit that kept the file dropped the repack (now %q)", got)
	}

	if _, err := svc.Attach(ctx, testResource, testUser, request(repackUUID2, srcUUID)); err != nil {
		t.Fatal(err)
	}
	if got := queued(t, db); len(got) != 1 || got[0] != repackUUID {
		t.Fatalf("superseded repack queued = %v, want [%s]", got, repackUUID)
	}
	if _, err := svc.Attach(ctx, testResource, testUser, request(repackUUID, srcUUID)); !errors.Is(err, ErrArtifactUnusable) {
		t.Fatalf("re-attaching an artifact queued for deletion: %v, want ErrArtifactUnusable", err)
	}

	testdb.Exec(t, db, `UPDATE patch_resource SET artifact_uuid = $1 WHERE id = $2`, newSrcUUID, testResource)
	if got := attached(t, db); got != "" {
		t.Fatalf("replacing the file left repack %q attached", got)
	}
	if got := queued(t, db); len(got) != 2 {
		t.Fatalf("queued after file replace = %v, want both repacks", got)
	}

	if n, err := svc.Purge(ctx); err != nil || n != 2 {
		t.Fatalf("purge = %d, %v", n, err)
	}
	if got := queued(t, db); len(got) != 0 || len(art.deleted) != 2 {
		t.Fatalf("after purge: queued %v, deleted %v", got, art.deleted)
	}
}

// A page delete reaches the resource by FK cascade, which no Go write path
// sees; the repack's artifact must be queued all the same.
func TestCascadeQueuesTheRepack(t *testing.T) {
	db := repackDB(t)
	svc := New(db, (&artifacts{}).client(t), anyOwner{})
	ctx := context.Background()

	if _, err := svc.Attach(ctx, testResource, testUser, request(failingUUID, srcUUID)); err != nil {
		t.Fatal(err)
	}
	testdb.Exec(t, db, `DELETE FROM patch WHERE id = $1`, testPatch)
	if got := queued(t, db); len(got) != 1 || got[0] != failingUUID {
		t.Fatalf("queued after page delete = %v", got)
	}

	if n, err := svc.Purge(ctx); err == nil || n != 0 {
		t.Fatalf("purge of a failing delete = %d, %v; want the failure reported", n, err)
	}
	var row struct {
		Attempts int
		Later    bool
	}
	testdb.Read(t, db, &row, `SELECT attempts, next_attempt_at > now() AS later FROM patch_resource_repack_purge WHERE artifact_uuid = $1`,
		failingUUID)
	if row.Attempts != 1 || !row.Later {
		t.Fatalf("failed purge row = %+v, want one attempt and a later retry", row)
	}
	if n, err := svc.Purge(ctx); err != nil || n != 0 {
		t.Fatalf("purge before the retry is due = %d, %v; want nothing tried", n, err)
	}
}

func TestWithdraw(t *testing.T) {
	db := repackDB(t)
	svc := New(db, (&artifacts{}).client(t), anyOwner{})
	ctx := context.Background()

	if _, err := svc.Attach(ctx, testResource, testUser, request(repackUUID, srcUUID)); err != nil {
		t.Fatal(err)
	}
	if deleted, err := svc.Withdraw(ctx, testResource); err != nil || !deleted {
		t.Fatalf("withdraw = %v, %v", deleted, err)
	}
	if deleted, err := svc.Withdraw(ctx, testResource); err != nil || deleted {
		t.Fatalf("second withdraw = %v, %v; want nothing left to delete", deleted, err)
	}
	if got := queued(t, db); len(got) != 1 || got[0] != repackUUID {
		t.Fatalf("queued after withdraw = %v", got)
	}

	testdb.Exec(t, db, `UPDATE patch_resource SET status = 2 WHERE id = $1`, testResource)
	if _, err := svc.Attach(ctx, testResource, testUser, request(repackUUID2, srcUUID)); !errors.Is(err, ErrResourceNotFound) {
		t.Fatalf("attach to a hidden resource: %v, want ErrResourceNotFound", err)
	}
}

func TestNoRepackForANormalizedFile(t *testing.T) {
	db := repackDB(t)
	svc := New(db, (&artifacts{}).client(t), anyOwner{})
	testdb.Exec(t, db, `INSERT INTO patch_resource_normalize (source_artifact_uuid, resource_id, state, artifact_uuid)
		VALUES ($1, $2, 'done', $3)`, newSrcUUID, testResource, srcUUID)
	if _, err := svc.Attach(context.Background(), testResource, testUser, request(repackUUID, srcUUID)); !errors.Is(err, ErrArtifactUnusable) {
		t.Fatalf("attach to a normalized file: %v, want ErrArtifactUnusable", err)
	}
}
