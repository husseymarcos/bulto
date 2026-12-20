package productimages

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	stdraw "image/draw"
	"log/slog"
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
)

// OptimizeProductImage generates the 800px WebP thumbnail for one
// uploaded product photo on the public disk, recorded as the photo's
// thumb_path. The original stays untouched, so re-running the job is
// safe and idempotent.
type OptimizeProductImage struct {
	WorkspaceID    int64
	ProductImageID int64
}

func (OptimizeProductImage) JobName() string { return "optimize-product-image" }

const (
	thumbWidth  = 800
	webpQuality = 80
)

// WebPBackend reports whether gen2brain/webp loaded native libwebp
// ("native") or fell back to the pure-Go wasm2go engine ("wasm2go"),
// along with the loader error when falling back.
func WebPBackend() (string, error) {
	if err := webp.Dynamic(); err != nil {
		return "wasm2go", err
	}
	return "native", nil
}

var warnWebPFallbackOnce sync.Once

func warnIfWebPFallback(ctx context.Context) {
	if err := webp.Dynamic(); err != nil {
		warnWebPFallbackOnce.Do(func() {
			slog.WarnContext(ctx, "gen2brain/webp fell back to pure-Go wasm2go backend; ensure CGO_ENABLED=1 and native libwebp.so/libwebpdemux.so are installed", "err", err)
		})
	}
}

var errDecodeOriginal = errors.New("decode original")

func (j OptimizeProductImage) Handle(ctx context.Context) error {
	warnIfWebPFallback(ctx)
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
	thumbBytes, err := optimizeImage(data)
	if err != nil {
		if errors.Is(err, errDecodeOriginal) {
			// Bytes no decoder can read will never decode on a retry, so
			// fail the job permanently instead of bouncing back to the queue.
			return queue.Fail(err)
		}
		return err
	}
	thumbPath := ThumbPath(row)
	if err := storage.Use("public").Put(ctx, thumbPath, thumbBytes); err != nil {
		return fmt.Errorf("store %s: %w", thumbPath, err)
	}
	var updated int64
	err = db.Transaction(ctx, func(tx context.Context) error {
		var err error
		updated, err = model.Query[models.ProductImage]().WhereEq("id", row.ID).
			Update(tx, db.Values{"thumb_path": thumbPath})
		if err != nil || updated == 0 {
			return err
		}
		return models.BumpCatalogVersion(tx, j.WorkspaceID)
	})
	if err != nil {
		return err
	}
	if updated == 0 {
		_ = storage.Use("public").Delete(ctx, thumbPath)
	}
	return nil
}

func optimizeImage(data []byte) ([]byte, error) {
	if canPassthroughWebP(data, thumbWidth) {
		return data, nil
	}
	img, err := decodeImage(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errDecodeOriginal, err)
	}
	return encodeVariant(resizeToWidth(img, thumbWidth))
}

func isWebP(data []byte) bool {
	return len(data) >= 12 &&
		data[0] == 'R' && data[1] == 'I' && data[2] == 'F' && data[3] == 'F' &&
		data[8] == 'W' && data[9] == 'E' && data[10] == 'B' && data[11] == 'P'
}

// canPassthroughWebP reports whether data is a structurally valid,
// static, upright WebP whose width is already within maxWidth. Parsing
// the RIFF chunks directly avoids allocating a wasm2go linear memory
// just to inspect the header when native libwebp is unavailable.
func canPassthroughWebP(data []byte, maxWidth int) bool {
	if !isWebP(data) {
		return false
	}
	riffSize := binary.LittleEndian.Uint32(data[4:8])
	if riffSize < 4 || uint64(riffSize)+8 > uint64(len(data)) {
		return false
	}
	end := 8 + int(riffSize)
	var (
		w, h         int
		vp8xW, vp8xH int
		seenVP8X     bool
		hasBitstream bool
		hasEXIF      bool
	)
	for off := 12; off < end; {
		if off+8 > end {
			return false
		}
		fourcc := string(data[off : off+4])
		size := binary.LittleEndian.Uint32(data[off+4 : off+8])
		payloadStart := off + 8
		payloadEnd := payloadStart + int(size)
		if int(size) < 0 || payloadEnd > end {
			return false
		}
		payload := data[payloadStart:payloadEnd]
		switch fourcc {
		case "VP8 ":
			if len(payload) < 10 || payload[0]&1 != 0 || payload[3] != 0x9d || payload[4] != 0x01 || payload[5] != 0x2a {
				return false
			}
			w = int(binary.LittleEndian.Uint16(payload[6:8]) & 0x3fff)
			h = int(binary.LittleEndian.Uint16(payload[8:10]) & 0x3fff)
			if seenVP8X && (w != vp8xW || h != vp8xH) {
				return false
			}
			hasBitstream = true
		case "VP8L":
			if len(payload) < 5 || payload[0] != 0x2f {
				return false
			}
			bits := binary.LittleEndian.Uint32(payload[1:5])
			w = int(bits&0x3fff) + 1
			h = int((bits>>14)&0x3fff) + 1
			if seenVP8X && (w != vp8xW || h != vp8xH) {
				return false
			}
			hasBitstream = true
		case "VP8X":
			if seenVP8X || len(payload) != 10 {
				return false
			}
			if payload[0]&0x02 != 0 {
				// Animated WebP: decode first frame into a static thumbnail.
				return false
			}
			vp8xW = int(uint32(payload[4])|uint32(payload[5])<<8|uint32(payload[6])<<16) + 1
			vp8xH = int(uint32(payload[7])|uint32(payload[8])<<8|uint32(payload[9])<<16) + 1
			seenVP8X = true
		case "ANIM":
			return false
		case "EXIF":
			hasEXIF = true
		}
		off = payloadEnd + (int(size) & 1)
	}
	if !hasBitstream || w <= 0 || h <= 0 || w > maxWidth {
		return false
	}
	if hasEXIF {
		if exif, err := webp.DecodeExif(bytes.NewReader(data)); err == nil && exif.Orientation > 1 {
			return false
		}
	}
	return true
}

func decodeImage(data []byte) (image.Image, error) {
	if isWebP(data) {
		return webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err == nil {
		return img, nil
	}
	return webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
}

const maxCachedOpaqueAlpha = thumbWidth * thumbWidth

var (
	cachedOpaqueAlphaOnce sync.Once
	cachedOpaqueAlpha     []byte
)

// opaqueAlpha returns a read-only slice of n bytes all set to 0xff.
// Sizes up to thumbWidth*thumbWidth share a single lazily initialized
// buffer so unresized YCbCr420 encodes avoid allocating an alpha plane.
func opaqueAlpha(n int) []byte {
	if n <= maxCachedOpaqueAlpha {
		cachedOpaqueAlphaOnce.Do(func() {
			cachedOpaqueAlpha = bytes.Repeat([]byte{0xff}, maxCachedOpaqueAlpha)
		})
		return cachedOpaqueAlpha[:n:n]
	}
	return bytes.Repeat([]byte{0xff}, n)
}

// wrapYCbCr420ForWebP wraps an origin-bounded 4:2:0 YCbCr image as an
// opaque *image.NYCbCrA so gen2brain/webp takes its direct YUV420A
// encoding path without converting YCbCr -> RGBA -> YUV420.
func wrapYCbCr420ForWebP(yc *image.YCbCr) *image.NYCbCrA {
	if yc.SubsampleRatio != image.YCbCrSubsampleRatio420 || yc.Rect.Min != (image.Point{}) {
		return nil
	}
	w, h := yc.Rect.Dx(), yc.Rect.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	cw, ch := (w+1)/2, (h+1)/2
	if yc.YStride < w || len(yc.Y) < (h-1)*yc.YStride+w {
		return nil
	}
	if yc.CStride < cw || len(yc.Cb) < (ch-1)*yc.CStride+cw || len(yc.Cr) < (ch-1)*yc.CStride+cw {
		return nil
	}
	return &image.NYCbCrA{
		YCbCr:   *yc,
		A:       opaqueAlpha(w * h),
		AStride: w,
	}
}

func encodeVariant(img image.Image) ([]byte, error) {
	if yc, ok := img.(*image.YCbCr); ok {
		if ny := wrapYCbCr420ForWebP(yc); ny != nil {
			img = ny
		} else {
			// Non-420 YCbCr (e.g. 444, 422) or subimage: convert in
			// parallel row strips rather than letting the encoder
			// convert serially.
			img = toRGBA(img)
		}
	}
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: webpQuality}); err != nil {
		return nil, fmt.Errorf("encode webp: %w", err)
	}
	return buf.Bytes(), nil
}

// resizeToWidth downscales src to maxWidth pixels wide, preserving aspect
// ratio. Large reductions first halve the image with 2x2 box averages
// (a cheap tent prefilter) until the remaining scale factor is at most 2x,
// so the kernel scale never visits a wide source footprint per output
// pixel on a phone-sized original. Reductions that halved finish with
// CatmullRom, the kernel used previously; small direct reductions finish
// with the cheaper BiLinear tent kernel. Output dimensions are identical
// to a direct scale.
//
// When the source is a 420 YCbCr image (a decoded JPEG photo) and
// halving is required, the first halving is fused with the RGBA
// conversion: the full-resolution RGBA image is never materialized.
// The fused result is byte-identical to halveImage(toRGBA(src)).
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
	var rgba *image.RGBA
	halved := false
	if yc, ok := src.(*image.YCbCr); ok &&
		yc.SubsampleRatio == image.YCbCrSubsampleRatio420 &&
		bounds.Min == (image.Point{}) && width > 2*targetW {
		rgba = halveYCbCr420(yc)
		halved = true
	} else {
		rgba = toRGBA(src)
	}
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

// ycbcrToRGB converts one YCbCr pixel to RGB with the same integer
// arithmetic as color.YCbCrToRGB (and image/internal/imageutil's
// inlined copy): yy1 is y*0x10101 and cb1/cr1 are the chroma values
// minus 128. The clamp idiom maps out-of-range results to 0 or 255
// with no branches on the value itself.
func ycbcrToRGB(yy1, cb1, cr1 int32) (uint8, uint8, uint8) {
	r := yy1 + 91881*cr1
	if uint32(r)&0xff000000 == 0 {
		r >>= 16
	} else {
		r = ^(r >> 31)
	}
	g := yy1 - 22554*cb1 - 46802*cr1
	if uint32(g)&0xff000000 == 0 {
		g >>= 16
	} else {
		g = ^(g >> 31)
	}
	b := yy1 + 116130*cb1
	if uint32(b)&0xff000000 == 0 {
		b >>= 16
	} else {
		b = ^(b >> 31)
	}
	return uint8(r), uint8(g), uint8(b)
}

// halveYCbCr420 converts a 420 YCbCr image whose bounds start at the
// origin to RGBA and halves it in a single pass, sharing each chroma
// sample across its 2x2 block. The result is byte-identical to
// halveImage(toRGBA(src)): interior blocks average four converted
// pixels with (sum+2)>>2, edge blocks average the pixels that exist
// with (sum+n/2)/n, matching halveImage's two paths. Alpha is 255
// throughout because YCbCr is opaque. Callers must apply the
// preconditions (420, origin bounds); resizeToWidth does.
func halveYCbCr420(src *image.YCbCr) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := (w+1)/2, (h+1)/2
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	evenW := w - w%2
	evenH := h - h%2
	forRowRange(dh, dw*dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dpix := dst.Pix[y*dst.Stride:]
			sy0 := 2 * y
			if sy0 < evenH {
				yTop := src.Y[sy0*src.YStride : sy0*src.YStride+w]
				yBot := src.Y[(sy0+1)*src.YStride : (sy0+1)*src.YStride+w]
				cbRow := src.Cb[y*src.CStride:]
				crRow := src.Cr[y*src.CStride:]
				for bx := 0; bx < evenW/2; bx++ {
					cb1 := int32(cbRow[bx]) - 128
					cr1 := int32(crRow[bx]) - 128
					sx := 2 * bx
					r0, g0, b0 := ycbcrToRGB(int32(yTop[sx])*0x10101, cb1, cr1)
					r1, g1, b1 := ycbcrToRGB(int32(yTop[sx+1])*0x10101, cb1, cr1)
					r2, g2, b2 := ycbcrToRGB(int32(yBot[sx])*0x10101, cb1, cr1)
					r3, g3, b3 := ycbcrToRGB(int32(yBot[sx+1])*0x10101, cb1, cr1)
					di := bx * 4
					dpix[di+0] = uint8((uint32(r0) + uint32(r1) + uint32(r2) + uint32(r3) + 2) >> 2)
					dpix[di+1] = uint8((uint32(g0) + uint32(g1) + uint32(g2) + uint32(g3) + 2) >> 2)
					dpix[di+2] = uint8((uint32(b0) + uint32(b1) + uint32(b2) + uint32(b3) + 2) >> 2)
					dpix[di+3] = 255
				}
			}
			// Edge blocks the fast path did not cover (odd width or
			// height): average the converted pixels that exist.
			for x := 0; x < dw; x++ {
				sx0 := 2 * x
				if sy0 < evenH && sx0 < evenW {
					continue
				}
				sx1 := sx0 + 2
				if sx1 > w {
					sx1 = w
				}
				sy1 := sy0 + 2
				if sy1 > h {
					sy1 = h
				}
				var sr, sg, sb uint32
				var n uint32
				for sy := sy0; sy < sy1; sy++ {
					yi := sy*src.YStride + sx0
					ci := (sy/2)*src.CStride + sx0/2
					for sx := sx0; sx < sx1; sx++ {
						r, g, b := ycbcrToRGB(int32(src.Y[yi])*0x10101,
							int32(src.Cb[ci])-128, int32(src.Cr[ci])-128)
						sr += uint32(r)
						sg += uint32(g)
						sb += uint32(b)
						n++
						yi++
						if sx%2 == 1 {
							ci++
						}
					}
				}
				half := n / 2
				di := x * 4
				dpix[di+0] = uint8((sr + half) / n)
				dpix[di+1] = uint8((sg + half) / n)
				dpix[di+2] = uint8((sb + half) / n)
				dpix[di+3] = 255
			}
		}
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
// The vertical pass accumulates tap-major (one contributor row at a
// time across the whole row) instead of gathering strided pixels per
// output pixel; each output pixel still adds its taps in the same
// order, so the floating-point results are identical. Every tap
// product keeps the library's explicit float64 conversion: without
// it the compiler may fuse multiply-add into an FMA (arm64, or amd64
// with GOAMD64=v3), changing rounding and breaking bit-identity.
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
		acc := make([][4]float64, dw)
		for y := y0; y < y1; y++ {
			s := vertical.sources[y]
			clear(acc)
			for _, c := range vertical.contribs[s.i:s.j] {
				w := c.weight
				srcRow := tmp[int(c.coord)*dw:]
				for x := 0; x < dw; x++ {
					p := &srcRow[x]
					acc[x][0] += float64(p[0] * w)
					acc[x][1] += float64(p[1] * w)
					acc[x][2] += float64(p[2] * w)
					acc[x][3] += float64(p[3] * w)
				}
			}
			d := dst.PixOffset(dst.Rect.Min.X, dst.Rect.Min.Y+y)
			for x := 0; x < dw; x++ {
				pr, pg, pb, pa := acc[x][0], acc[x][1], acc[x][2], acc[x][3]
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
