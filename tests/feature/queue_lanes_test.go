package feature_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"

	"app/catalogimport"
	"app/database/factories"
	"app/models"
	"app/productimages"
	"app/tests"
)

func laneJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 16), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type laneJobRow struct {
	Queue string
}

// TestQueueLanesKeepImportsAndMailAheadOfPhotos dispatches photo jobs first,
// then an import and a mail, and steps a priority worker one job at a time:
// mail runs first, then the import, then the photos (including one left on
// the pre-lanes `default` queue, as a job queued before this deploy would
// be). Without the lanes, every job shared one FIFO queue and the mail and
// the import waited behind all the photo work queued before them.
func TestQueueLanesKeepImportsAndMailAheadOfPhotos(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"QUEUE_CONNECTION": "database",
		"MAIL_QUEUE":       "mail",
	}))
	ctx := client.Context()

	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace))

	photo := func() models.ProductImage {
		image := client.Create(factories.ProductImage.Recycle(product))
		if err := storage.Use("public").Put(ctx, image.StoragePath, laneJPEG(t)); err != nil {
			t.Fatal(err)
		}
		return image
	}
	photos := []models.ProductImage{photo(), photo(), photo()}
	for _, img := range photos[:2] {
		if _, err := queue.Dispatch(ctx, productimages.OptimizeProductImage{
			WorkspaceID: workspace.ID, ProductImageID: img.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// A job queued before the lanes existed sits on `default`.
	if _, err := queue.OnQueue("default").Dispatch(ctx, productimages.OptimizeProductImage{
		WorkspaceID: workspace.ID, ProductImageID: photos[2].ID,
	}); err != nil {
		t.Fatal(err)
	}

	const importCSV = "sku,name,description,category,stock_status,active,tier_label,units_per_pack,min_packs,price\n" +
		"A-1,Taza,Desc,Bazar,in_stock,true,Unidad,1,1,\"100,00\"\n" +
		"A-2,Plato,Desc,Bazar,in_stock,true,Unidad,1,1,\"200,00\"\n"
	if err := storage.Put(ctx, "imports/lanes.csv", []byte(importCSV)); err != nil {
		t.Fatal(err)
	}
	imp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "lanes.csv", StoragePath: "imports/lanes.csv", Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &imp); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.Dispatch(ctx, catalogimport.ImportCatalog{ImportID: imp.ID}); err != nil {
		t.Fatal(err)
	}
	if err := mail.To(mail.Addr("taylor@example.com")).Queue(ctx, mail.Message{
		Subject: "Hola", Text: "lane probe",
	}); err != nil {
		t.Fatal(err)
	}

	queued := func() map[string]int {
		rows, err := db.Table("jobs").Select("queue").Get[laneJobRow](ctx)
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]int{}
		for _, row := range rows {
			counts[row.Queue]++
		}
		return counts
	}
	if got, want := queued(), map[string]int{"images": 2, "imports": 1, "mail": 1, "default": 1}; len(got) != len(want) || got["images"] != 2 || got["imports"] != 1 || got["mail"] != 1 || got["default"] != 1 {
		t.Fatalf("queued lanes = %v, want %v", got, want)
	}

	thumbOf := func(id int64) *string {
		img, err := model.Find[models.ProductImage](ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return img.ThumbPath
	}
	statusOf := func() models.ImportStatus {
		got, err := model.Find[models.CatalogImport](ctx, imp.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Status
	}
	step := func() {
		client.Command("queue:work --queue=mail,imports,images,default --concurrency=1 --max-jobs=1 --stop-when-empty --sleep=1").
			AssertSuccessful()
	}

	// 1. Mail first, ahead of the photos queued before it.
	step()
	if got := queued(); got["mail"] != 0 {
		t.Fatalf("after step 1 queues = %v, want mail drained", got)
	}
	if statusOf() != models.ImportQueued {
		t.Fatalf("after step 1 import = %q, want still queued", statusOf())
	}
	for _, img := range photos {
		if thumbOf(img.ID) != nil {
			t.Fatalf("after step 1 photo %d already optimized, want untouched", img.ID)
		}
	}

	// 2. Then the import.
	step()
	if statusOf() != models.ImportCompleted {
		t.Fatalf("after step 2 import = %q, want completed", statusOf())
	}
	for _, img := range photos {
		if thumbOf(img.ID) != nil {
			t.Fatalf("after step 2 photo %d already optimized, want untouched", img.ID)
		}
	}

	// 3-5. Then the photos, images lane first, legacy default last.
	for stepNo, img := range photos {
		step()
		if thumbOf(img.ID) == nil {
			t.Fatalf("after step %d photo %d has no thumbnail", stepNo+3, img.ID)
		}
	}

	if got := queued(); len(got) != 0 {
		t.Fatalf("queues after draining = %v, want empty", got)
	}
	client.AssertDatabaseCount("failed_jobs", 0)
}
