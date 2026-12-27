package catalogimport_test

import (
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func reviewExists(t *testing.T, client *laraveltest.Client, id int64) bool {
	t.Helper()
	count, err := model.Query[models.ImportReview]().WhereEq("id", id).Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return count == 1
}

func storedFile(t *testing.T, client *laraveltest.Client, path string) bool {
	t.Helper()
	exists, err := storage.Exists(client.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return exists
}

// Upload's cleanup is scoped to the uploading member in their workspace:
// another member's review here and any review in another workspace survive
// an upload, and superseded files are deleted with their rows. The first
// upload, with zero predecessors, deletes nothing.
func TestUploadCleanupKeepsOtherMembersAndWorkspacesReviews(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()
	base := fmt.Sprintf("/admin/%d", workspace.ID)

	otherMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	uploadReviewFile(client.NewBrowser().ActingAs(otherMember.User), base, list.ID, "precios.csv", []byte(sampleSheet))
	otherReview := func() models.ImportReview {
		review, err := model.Query[models.ImportReview]().WhereEq("uploaded_by_member_id", otherMember.ID).Sole(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return review
	}()

	otherWorkspace := client.Create(factories.Workspace)
	otherAdmin := client.Create(factories.WorkspaceMember.Recycle(otherWorkspace).State(factories.Admin))
	otherList := client.Create(factories.PriceList.Recycle(otherWorkspace))
	uploadReviewFile(client.NewBrowser().ActingAs(otherAdmin.User), fmt.Sprintf("/admin/%d", otherWorkspace.ID),
		otherList.ID, "precios.csv", []byte(sampleSheet))
	foreignReview, err := model.Query[models.ImportReview]().WhereEq("workspace_id", otherWorkspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// First upload for this member: no predecessors, nothing deleted.
	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	own, err := model.Query[models.ImportReview]().WhereEq("workspace_id", workspace.ID).
		WhereEq("uploaded_by_member_id", otherMember.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if own.ID != otherReview.ID {
		t.Fatalf("first upload replaced another member's review: (%d) want (%d)", own.ID, otherReview.ID)
	}
	firstOwn, err := model.Query[models.ImportReview]().WhereEq("uploaded_by_member_id", admin.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Second upload replaces only this member's own previous review.
	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	if reviewExists(t, client, firstOwn.ID) {
		t.Fatal("own superseded review survived the second upload")
	}
	if storedFile(t, client, firstOwn.StoragePath) {
		t.Fatal("own superseded review's file is still stored")
	}
	if !reviewExists(t, client, otherReview.ID) {
		t.Fatal("another member's review in the same workspace was deleted")
	}
	if !storedFile(t, client, otherReview.StoragePath) {
		t.Fatal("another member's review file was deleted")
	}
	if !reviewExists(t, client, foreignReview.ID) {
		t.Fatal("another workspace's review was deleted")
	}
	if !storedFile(t, client, foreignReview.StoragePath) {
		t.Fatal("another workspace's review file was deleted")
	}
	count, err := model.Query[models.ImportReview]().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("%d reviews live, want 3 (new own, other member's, other workspace's)", count)
	}
}

// The old snapshot loop lost a race: two concurrent uploads could both read
// the same predecessors, create their own review, and each discard only the
// snapshot, leaving both new reviews live. Matching at delete time fixes
// that. This is the deterministic equivalent available in this harness: a
// stale review row is inserted after the live one (as the losing upload's
// Create landing mid-flight would leave it), then the next upload's cleanup
// must take both stale rows and leave exactly its own review. It covers the
// predicate-at-delete-time property, not parallel HTTP requests.
func TestUploadCleanupLeavesOneLiveReviewAfterInterleavedCreates(t *testing.T) {
	client, workspace, admin, list := setupImportTest(t)
	ctx := client.Context()
	base := fmt.Sprintf("/admin/%d", workspace.ID)

	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	live := soleReviewOf(t, client)

	stalePath := "imports/stale-interleaved.csv"
	if err := storage.Put(ctx, stalePath, []byte(sampleSheet)); err != nil {
		t.Fatal(err)
	}
	stale := models.ImportReview{
		WorkspaceID: workspace.ID, PriceListID: list.ID, UploadedByMemberID: admin.ID,
		Filename: "precios.csv", StoragePath: stalePath,
	}
	if err := model.Create(ctx, &stale); err != nil {
		t.Fatal(err)
	}

	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	survivor := soleReviewOf(t, client)
	if survivor.ID == live.ID || survivor.ID == stale.ID {
		t.Fatalf("survivor is a stale review (%d), want the new upload's", survivor.ID)
	}
	if storedFile(t, client, live.StoragePath) {
		t.Fatal("first superseded review's file is still stored")
	}
	if storedFile(t, client, stalePath) {
		t.Fatal("interleaved superseded review's file is still stored")
	}
}

// Error parity: an unreadable file is refused before anything is created or
// deleted, exactly as before — zero new review, and the live predecessor
// (row and file) survives.
func TestUploadErrorParityPredecessorSurvivesUnreadableFile(t *testing.T) {
	client, workspace, _, list := setupImportTest(t)
	base := fmt.Sprintf("/admin/%d", workspace.ID)

	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	live := soleReviewOf(t, client)

	uploadReviewFile(client, base, list.ID, "roto.csv", []byte("precio\n10\n")).AssertInvalid("file")
	if got := soleReviewOf(t, client); got.ID != live.ID {
		t.Fatalf("unreadable upload replaced the live review: (%d) want (%d)", got.ID, live.ID)
	}
	if !storedFile(t, client, live.StoragePath) {
		t.Fatal("unreadable upload deleted the live review's file")
	}
}

// Trip evidence through the QueryListener harness: replacing a superseded
// review touches import_reviews in exactly 2 trips — the INSERT and one
// DELETE ... RETURNING — with no SELECT pre-fetch. Before this change the
// same upload ran 2+N trips (SELECT, INSERT, one DELETE per predecessor).
func TestUploadReplacesSupersededReviewsInTwoTrips(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	client = client.ActingAs(admin.User)
	base := fmt.Sprintf("/admin/%d", workspace.ID)

	uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	first := soleReviewOf(t, client)

	queries := rec.record(func() {
		uploadReviewFile(client, base, list.ID, "precios.csv", []byte(sampleSheet))
	})
	second := soleReviewOf(t, client)
	if second.ID == first.ID {
		t.Fatal("second upload did not replace the first review")
	}

	// The upload follows its redirect to Show, whose review+list join also
	// touches import_reviews; the upload's own trips are its writes, and a
	// plain (unjoined) SELECT would be the old pre-fetch.
	var writes []string
	var plainSelects []string
	for _, q := range queries {
		lower := strings.ToLower(q.SQL)
		if !strings.Contains(lower, "import_reviews") {
			continue
		}
		switch {
		case strings.HasPrefix(lower, "insert"), strings.HasPrefix(lower, "delete"):
			writes = append(writes, q.SQL)
		case strings.HasPrefix(lower, "select") && !strings.Contains(lower, "join"):
			plainSelects = append(plainSelects, q.SQL)
		}
	}
	if len(plainSelects) != 0 {
		t.Fatalf("upload pre-fetched superseded reviews:\n%s", strings.Join(plainSelects, "\n"))
	}
	if len(writes) != 2 {
		t.Fatalf("second upload ran %d import_reviews write trips, want 2:\n%s", len(writes), strings.Join(writes, "\n"))
	}
	if !strings.Contains(strings.ToLower(writes[0]), "insert") {
		t.Fatalf("first import_reviews trip = %q, want the INSERT", writes[0])
	}
	lower := strings.ToLower(writes[1])
	if !strings.HasPrefix(lower, "delete") || !strings.Contains(lower, "returning") {
		t.Fatalf("second import_reviews trip = %q, want one DELETE ... RETURNING", writes[1])
	}
}
