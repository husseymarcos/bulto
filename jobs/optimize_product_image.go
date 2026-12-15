package jobs

import (
	"bytes"
	"context"
	"fmt"
	"image"
	stdraw "image/draw"
	"math"
	"runtime"
	"sync"

	"github.com/gen2brain/webp"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"app/models"
	"app/productimages"
)

// OptimizeProductImage generates WebP variants for one uploaded product photo
// on the public disk: an 800px variant recorded as thumb_path and a 320px
// variant stored next to it as {id}-small.webp for catalog grids. Originals
// stay untouched, so re-running the job is safe and idempotent.
type OptimizeProductImage struct {
	WorkspaceID    int64
	ProductImageID int64
}

const (
	thumbWidth  = 800
	smallWidth  = 320
	webpQuality = 80
)

func (j OptimizeProductImage) Handle(ctx context.Context) error {
	row, err := model.Find[models.ProductImage](ctx, j.ProductImageID)
	if err != nil {
		return err
	}
	if row.WorkspaceID != j.WorkspaceID {
		return fmt.Errorf("product image %d does not belong to workspace %d", row.ID, j.WorkspaceID)
	}
	data, err := storage.Use("public").GetWithLimit(ctx, row.StoragePath, 32<<20)
	if err != nil {
		return fmt.Errorf("read original: %w", err)
	}
	img, err := decodeImage(data)
	if err != nil {
		// Bytes no decoder can read will never decode on a retry, so
		// fail the job permanently instead of bouncing back to the queue.
		return queue.Fail(fmt.Errorf("decode original: %w", err))
	}
	thumbPath := productimages.ThumbPath(row)
	smallPath := productimages.SmallPath(row)
	// Derive the small variant from the already-reduced thumb image instead
	// of scaling the full original twice. When the original fits within
	// thumbWidth, resizeToWidth returns it unchanged and the small variant
	// is scaled from the original exactly as before.
	thumb := resizeToWidth(img, thumbWidth)
	if err := storeVariant(ctx, thumbPath, thumb); err != nil {
		return err
	}
	if err := storeVariant(ctx, smallPath, resizeToWidth(thumb, smallWidth)); err != nil {
		return err
	}
	var updated int64
	err = db.Transaction(ctx, func(tx context.Context) error {
		var err error
		updated, err = model.Query[models.ProductImage]().WhereEq("id", row.ID).
			Update(tx, db.Values{"thumb_path": thumbPath})
		return err
	})
	if err != nil {
		return err
	}
	if updated == 0 {
		// The photo was deleted while variants were generated;
		// do not resurrect its files.
		disk := storage.Use("public")
		_ = disk.Delete(ctx, thumbPath)
		_ = disk.Delete(ctx, smallPath)
	}
	return nil
}

func decodeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err == nil {
		return img, nil
	}
	return webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
}

func storeVariant(ctx context.Context, storagePath string, img image.Image) error {
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: webpQuality}); err != nil {
		return fmt.Errorf("encode %s: %w", storagePath, err)
	}
	if err := storage.Use("public").Put(ctx, storagePath, buf.Bytes()); err != nil {
		return fmt.Errorf("store %s: %w", storagePath, err)
	}
	return nil
}

// resizeToWidth downscales src to maxWidth pixels wide, preserving aspect
// ratio. Large reductions first halve the image with 2x2 box averages
// (a cheap tent prefilter) until the remaining scale factor is at most 2x,
// so the kernel scale never visits a wide source footprint per output
// pixel on a phone-sized original. Reductions that halved finish with
// CatmullRom, the kernel used previously; small direct reductions finish
// with the cheaper BiLinear tent kernel. Output dimensions are identical
// to a direct scale.
func resizeToWidth(src image.Image, maxWidth int) image.Image {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= maxWidth || width == 0 {
		return src
	}
	targetW := maxWidth
	targetH := height * maxWidth / width
	if targetH < 1 {
		targetH = 1
	}
	rgba := toRGBA(src)
	halved := false
	for rgba.Bounds().Dx() > 2*targetW {
		rgba = halveImage(rgba)
		halved = true
	}
	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	if halved {
		scaleRGBA(dst, rgba, catmullRomKernel)
	} else {
		scaleRGBA(dst, rgba, biLinearKernel)
	}
	return dst
}

func toRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	if b.Dx()*b.Dy() < parallelMinPixels {
		stdraw.Draw(dst, dst.Bounds(), src, b.Min, stdraw.Src)
		return dst
	}
	// Converting row strips of the same 1:1 Draw yields identical pixels.
	forRowRange(b.Dy(), b.Dx()*b.Dy(), func(y0, y1 int) {
		strip := dst.SubImage(image.Rect(0, y0, b.Dx(), y1)).(*image.RGBA)
		stdraw.Draw(strip, strip.Bounds(), src, image.Pt(b.Min.X, b.Min.Y+y0), stdraw.Src)
	})
	return dst
}

// halveImage reduces an RGBA image by 2x in each dimension by averaging
// each 2x2 block (edge blocks average the pixels that exist).
func halveImage(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := (sw+1)/2, (sh+1)/2
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if b.Min.X == 0 && b.Min.Y == 0 && sw%2 == 0 && sh%2 == 0 {
		// Fast path for the common decoded-photo shape: every block has
		// exactly four pixels, so no bounds checks or sample counting.
		// Destination rows are independent, so strips stay byte-identical.
		forRowRange(dh, dw*dh, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				top := (2 * y) * src.Stride
				bot := top + src.Stride
				for x := 0; x < dw; x++ {
					i0 := top + 8*x
					i1 := i0 + 4
					i2 := bot + 8*x
					i3 := i2 + 4
					di := dst.PixOffset(x, y)
					for c := 0; c < 4; c++ {
						sum := uint32(src.Pix[i0+c]) + uint32(src.Pix[i1+c]) +
							uint32(src.Pix[i2+c]) + uint32(src.Pix[i3+c])
						dst.Pix[di+c] = uint8((sum + 2) >> 2)
					}
				}
			}
		})
		return dst
	}
	halveRows(dst, src, dw, dh)
	return dst
}

func halveRows(dst, src *image.RGBA, dw, dh int) {
	b := src.Bounds()
	forRowRange(dh, dw*dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy := b.Min.Y + 2*y
			yEnd := sy + 2
			if yEnd > b.Max.Y {
				yEnd = b.Max.Y
			}
			for x := 0; x < dw; x++ {
				sx := b.Min.X + 2*x
				xEnd := sx + 2
				if xEnd > b.Max.X {
					xEnd = b.Max.X
				}
				var sum [4]uint32
				var n uint32
				for yy := sy; yy < yEnd; yy++ {
					row := src.PixOffset(sx, yy)
					for xx := sx; xx < xEnd; xx++ {
						i := row + (xx-sx)*4
						sum[0] += uint32(src.Pix[i+0])
						sum[1] += uint32(src.Pix[i+1])
						sum[2] += uint32(src.Pix[i+2])
						sum[3] += uint32(src.Pix[i+3])
						n++
					}
				}
				di := dst.PixOffset(x, y)
				for c := 0; c < 4; c++ {
					dst.Pix[di+c] = uint8((sum[c] + n/2) / n)
				}
			}
		}
	})
}

// parallelMinPixels is the work size below which splitting rows across
// goroutines costs more than it saves.
const parallelMinPixels = 1 << 18

func forRowRange(rows, work int, fn func(y0, y1 int)) {
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if workers <= 1 || work < parallelMinPixels || rows < 2*workers {
		fn(0, rows)
		return
	}
	chunk := (rows + workers - 1) / workers
	var wg sync.WaitGroup
	for lo := 0; lo < rows; lo += chunk {
		hi := lo + chunk
		if hi > rows {
			hi = rows
		}
		wg.Add(1)
		go func(lo, hi int) {
			defer wg.Done()
			fn(lo, hi)
		}(lo, hi)
	}
	wg.Wait()
}

// scaleKernel is a symmetric separable kernel, matching the two kernels
// golang.org/x/image/draw applied here before.
type scaleKernel struct {
	support float64
	at      func(t float64) float64
}

var (
	biLinearKernel   = scaleKernel{1, func(t float64) float64 { return 1 - t }}
	catmullRomKernel = scaleKernel{2, func(t float64) float64 {
		if t < 1 {
			return float64((1.5*t-2.5)*t*t) + 1
		}
		return float64(((-0.5*t+2.5)*t-4)*t) + 2
	}}
)

type kernelContrib struct {
	coord  int32
	weight float64
}

type kernelSource struct {
	i, j               int32
	invTotalWeight     float64
	invTotalWeightFFFF float64
}

type kernelDistrib struct {
	sources  []kernelSource
	contribs []kernelContrib
}

// newKernelDistrib mirrors x/image/draw's kernel distribution: which source
// pixels contribute to each destination pixel or row, and with what weight.
func newKernelDistrib(k scaleKernel, dw, sw int) kernelDistrib {
	scale := float64(sw) / float64(dw)
	halfWidth, kernelArgScale := k.support, 1.0
	if scale > 1 {
		halfWidth *= scale
		kernelArgScale = 1 / scale
	}
	n := 0
	sources := make([]kernelSource, dw)
	for x := range sources {
		center := float64((float64(x)+0.5)*scale) - 0.5
		i := int32(math.Floor(center - halfWidth))
		if i < 0 {
			i = 0
		}
		j := int32(math.Ceil(center + halfWidth))
		if j > int32(sw) {
			j = int32(sw)
			if j < i {
				j = i
			}
		}
		sources[x] = kernelSource{i: i, j: j, invTotalWeight: center}
		n += int(j - i)
	}
	contribs := make([]kernelContrib, 0, n)
	for idx, b := range sources {
		totalWeight := 0.0
		l := int32(len(contribs))
		for coord := b.i; coord < b.j; coord++ {
			t := (b.invTotalWeight - float64(coord)) * kernelArgScale
			if t < 0 {
				t = -t
			}
			if t >= k.support {
				continue
			}
			weight := k.at(t)
			if weight == 0 {
				continue
			}
			totalWeight += weight
			contribs = append(contribs, kernelContrib{coord, weight})
		}
		totalWeight = 1 / totalWeight
		sources[idx] = kernelSource{
			i:                  l,
			j:                  int32(len(contribs)),
			invTotalWeight:     totalWeight,
			invTotalWeightFFFF: totalWeight / 0xffff,
		}
	}
	return kernelDistrib{sources, contribs}
}

func ftou(f float64) uint16 {
	i := int32(float64(0xffff*f) + 0.5)
	if i > 0xffff {
		return 0xffff
	}
	if i > 0 {
		return uint16(i)
	}
	return 0
}

// scaleRGBA scales src into dst with a separable kernel (the Src operation
// x/image/draw performed here). Both passes run in row strips; per-pixel
// contribution order is unchanged, so pixels match the library exactly.
func scaleRGBA(dst, src *image.RGBA, k scaleKernel) {
	sr := src.Bounds()
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	sw, sh := sr.Dx(), sr.Dy()
	horizontal := newKernelDistrib(k, dw, sw)
	vertical := newKernelDistrib(k, dh, sh)
	tmp := make([][4]float64, dw*sh)
	baseX := (sr.Min.X - src.Rect.Min.X) * 4
	forRowRange(sh, sw*sh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			t := y * dw
			row := (sr.Min.Y+y-src.Rect.Min.Y)*src.Stride + baseX
			for _, s := range horizontal.sources {
				var pr, pg, pb, pa float64
				for _, c := range horizontal.contribs[s.i:s.j] {
					pi := row + int(c.coord)*4
					pr += float64(float64(uint32(src.Pix[pi+0])*0x101) * c.weight)
					pg += float64(float64(uint32(src.Pix[pi+1])*0x101) * c.weight)
					pb += float64(float64(uint32(src.Pix[pi+2])*0x101) * c.weight)
					pa += float64(float64(uint32(src.Pix[pi+3])*0x101) * c.weight)
				}
				tmp[t] = [4]float64{
					pr * s.invTotalWeightFFFF,
					pg * s.invTotalWeightFFFF,
					pb * s.invTotalWeightFFFF,
					pa * s.invTotalWeightFFFF,
				}
				t++
			}
		}
	})
	forRowRange(dh, dw*dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			s := vertical.sources[y]
			d := dst.PixOffset(dst.Rect.Min.X, dst.Rect.Min.Y+y)
			for x := 0; x < dw; x++ {
				var pr, pg, pb, pa float64
				for _, c := range vertical.contribs[s.i:s.j] {
					p := &tmp[int(c.coord)*dw+x]
					pr += float64(p[0] * c.weight)
					pg += float64(p[1] * c.weight)
					pb += float64(p[2] * c.weight)
					pa += float64(p[3] * c.weight)
				}
				if pr > pa {
					pr = pa
				}
				if pg > pa {
					pg = pa
				}
				if pb > pa {
					pb = pa
				}
				dst.Pix[d+0] = uint8(ftou(pr*s.invTotalWeight) >> 8)
				dst.Pix[d+1] = uint8(ftou(pg*s.invTotalWeight) >> 8)
				dst.Pix[d+2] = uint8(ftou(pb*s.invTotalWeight) >> 8)
				dst.Pix[d+3] = uint8(ftou(pa*s.invTotalWeight) >> 8)
				d += 4
			}
		}
	})
}
