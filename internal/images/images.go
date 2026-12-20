package images

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	msql "github.com/discuitnet/discuit/internal/sql"
	"github.com/discuitnet/discuit/internal/uid"
	"github.com/gen2brain/jpegn"
	"golang.org/x/exp/slices"
	"golang.org/x/image/draw"

	// Register webp decoding for images pkg.
	_ "golang.org/x/image/webp"
)

var (
	// Global registered stores.
	stores []store

	// HMACKey is the key used to set the HMAC portion of an image's URL.
	HMACKey []byte

	// FullImageURL takes in a partial url (a pathname with a set of query
	// parameters) and it should return a more complete url. This variable may
	// be nil.
	FullImageURL = func(s string) string {
		return "/images/" + s
	}
)

func init() {
	if err := registerStore(newDiskStore()); err != nil {
		panic(err)
	}
}

var (
	ErrImageNotFound          = errors.New("image not found")
	ErrStoreNotRegistered     = errors.New("store not registered")
	ErrBadURL                 = errors.New("bad image request url")
	ErrImageFormatUnsupported = errors.New("image format not supported")
	ErrImageFitUnsupported    = errors.New("invalid image fit")
	ErrImageTooLarge          = errors.New("image dimensions exceed maximum allowed size")
)

func registerStore(s store) error {
	for _, store := range stores {
		if store.name() == s.name() {
			return fmt.Errorf("a store with the name %v is already registered", s.name())
		}
	}
	stores = append(stores, s)
	return nil
}

func matchStore(name string) store {
	for _, s := range stores {
		if s.name() == name {
			return s
		}
	}
	return nil
}

// A store saves images to a permanent location. Each store is identified by a
// name that must be unique to the running process.
type store interface {
	get(*ImageRecord) ([]byte, error)
	save(r *ImageRecord, image []byte) error
	delete(*ImageRecord) error
	name() string // The identifier of the store.
}

// ImageFormat represents the type of image.
type ImageFormat string

// List of image formats.
const (
	ImageFormatJPEG = ImageFormat("jpeg")
	ImageFormatWEBP = ImageFormat("webp")
	ImageFormatPNG  = ImageFormat("png")
)

// Valid reports whether f is supported by the image package.
func (f ImageFormat) Valid() bool {
	return slices.Contains([]ImageFormat{
		ImageFormatJPEG,
		ImageFormatWEBP,
		ImageFormatPNG,
	}, f)
}

func (f ImageFormat) Extension() string {
	return "." + string(f)
}

// RGB represents color values of range (0, 255). It implements sql.Scanner and
// driver.Valuer interfaces. Use a 12-byte binary database column type to store
// values of this type in SQL databases.
type RGB struct {
	Red   uint32 `json:"r"`
	Green uint32 `json:"g"`
	Blue  uint32 `json:"b"`
}

// String implements fmt.Stringer.
func (c RGB) String() string {
	return "rgb(" + strconv.Itoa(int(c.Red)) + "," + strconv.Itoa(int(c.Green)) + "," + strconv.Itoa(int(c.Blue)) + ")"
}

// MarshalText implements encoding.TextMarshaler.
func (c RGB) MarshalText() ([]byte, error) {
	return []byte(c.String()), nil
}

var errBadRGB = errors.New("unmarshalling images.RGB error")

// UnmarshalText implements encoding.TextUnmarshaler interface.
func (c *RGB) UnmarshalText(b []byte) error {
	s := string(b)
	if len(s) == 0 {
		return nil
	}
	if len(b) < 8 {
		return errBadRGB
	}
	if !(strings.HasPrefix(s, `rgb(`) && strings.HasSuffix(s, `)`)) {
		return errBadRGB
	}

	s = s[4 : len(s)-1]
	v := strings.Split(s, ",")
	for i := range v {
		v[i] = strings.TrimSpace(v[i])
	}

	if len(v) != 3 {
		return errBadRGB
	}
	red, err := strconv.Atoi(v[0])
	if err != nil {
		return errBadRGB
	}
	green, err := strconv.Atoi(v[1])
	if err != nil {
		return errBadRGB
	}
	blue, err := strconv.Atoi(v[2])
	if err != nil {
		return errBadRGB
	}
	if red < 0 || green < 0 || blue < 0 {
		return errBadRGB
	}

	c.Red = uint32(red)
	c.Green = uint32(green)
	c.Blue = uint32(blue)
	return nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *RGB) UnmarshalJSON(b []byte) error {
	if len(b) < 3 {
		return errBadRGB
	}
	if string(b) == "null" {
		return nil
	}
	if !(b[0] == '"' && b[len(b)-1] == '"') {
		return errBadRGB
	}
	return c.UnmarshalText(b[1 : len(b)-1])
}

// Scan implements sql.Scanner interface.
func (c *RGB) Scan(src any) error {
	b, ok := src.([]byte)
	if !ok {
		return errors.New("RGB scan source value is not a slice of bytes")
	}
	if len(b) < 12 {
		return errors.New("RGB scan source value is too short")
	}
	c.Red = binary.LittleEndian.Uint32(b)
	c.Green = binary.LittleEndian.Uint32(b[4:])
	c.Blue = binary.LittleEndian.Uint32(b[8:])
	return nil
}

// Value implements driver.Valuer interface.
func (c RGB) Value() (driver.Value, error) {
	b := make([]byte, 12)
	binary.LittleEndian.PutUint32(b, c.Red)
	binary.LittleEndian.PutUint32(b[4:], c.Green)
	binary.LittleEndian.PutUint32(b[8:], c.Blue)
	return b, nil
}

// ImageSize represents the size of an image.
type ImageSize struct {
	Width, Height int
}

// Zero returns true if either the width or the height is 0.
func (s ImageSize) Zero() bool {
	return s.Width == 0 || s.Height == 0
}

// String returns, for example, "400" if width and height are both 400px, and
// "400x600" if width is 400px and height is 600px.
func (s ImageSize) String() string {
	if s.Width == s.Height {
		return strconv.Itoa(s.Width)
	}
	return strconv.Itoa(s.Width) + "x" + strconv.Itoa(s.Height)
}

// MarshalText implements encoding.TextMarshaler interface. Output is the same
// as String method.
func (s ImageSize) MarshalText() ([]byte, error) {
	return []byte(s.String()), nil
}

var errInvalidImageSize = errors.New("invalid image size")

// UnmarshalText implements encoding.TextUnmarshaler interface.
func (s *ImageSize) UnmarshalText(text []byte) error {
	str := string(text)
	i := strings.Index(str, "x")
	if i == -1 {
		width, err := strconv.Atoi(str)
		if err != nil {
			return errInvalidImageSize
		}
		s.Width = width
		s.Height = width
		return nil
	}

	if len(str) < i+2 {
		return errInvalidImageSize
	}

	width, err := strconv.Atoi(str[:i])
	if err != nil {
		return errInvalidImageSize
	}
	height, err := strconv.Atoi(str[i+1:])
	if err != nil {
		return errInvalidImageSize
	}

	s.Width, s.Height = width, height
	return nil
}

// ImageFit denotes how an image is to be fitted into a rectangle.
type ImageFit string

// There are the valid ImageFit values.
const (
	// ImageFitCover covers the given container with the image. The resulting
	// image may be shrunken, enlarged, and/or cropped.
	ImageFitCover = ImageFit("cover")

	// ImageFitContain fits the image in the container without either enlarging
	// the image or cropping it.
	ImageFitContain = ImageFit("contain")

	ImageFitDefault = ImageFitContain
)

// Supported returns false if f is not supported by this package.
func (f ImageFit) Supported() bool {
	supported := []ImageFit{
		ImageFitCover,
		ImageFitContain,
	}
	return slices.Contains(supported, f)
}

// ImageContainSize returns the width and height of an image as it would fit
// into a box, while keeping the aspect ratio of the image as it was.
func ImageContainSize(imageWidth, imageHeight, boxWidth, boxHeight int) (int, int) {
	x, y, scale := float64(imageWidth), float64(imageHeight), 1.0
	if imageWidth > boxWidth {
		scale = float64(boxWidth) / float64(imageWidth)
		x = scale * float64(imageWidth)
		y = scale * float64(imageHeight)
	}
	if y > float64(boxHeight) {
		scale = float64(boxHeight) / y
		x = scale * x
		y = scale * y
	}
	return int(x), int(y)
}

// ImageCoverSize returns the cropped width and height of an image needed to
// match the aspect ratio of the given box.
func ImageCoverSize(imageWidth, imageHeight, boxWidth, boxHeight int) (int, int) {
	x, y := float64(imageWidth), float64(imageHeight)
	bw, bh := float64(boxWidth), float64(boxHeight)
	if x/y > bw/bh {
		return max(1, int(math.Round(y*bw/bh))), imageHeight
	}
	return imageWidth, max(1, int(math.Round(x*bh/bw)))
}

// AverageColor returns the average RGB color of img by averaging the colors of
// at most 10^4 pixels.
func AverageColor(img image.Image) RGB {
	width := img.Bounds().Dx()
	height := img.Bounds().Dy()

	xsteps, ysteps := int(math.Floor(float64(width)/100.0)), int(math.Floor(float64(height)/100.0))
	if xsteps <= 0 {
		xsteps = 1
	}
	if ysteps <= 0 {
		ysteps = 1
	}

	var r, g, b float64
	for i := 0; i < width; i += xsteps {
		for j := 0; j < height; j += ysteps {
			c := img.At(i, j)
			r2, g2, b2, _ := c.RGBA()
			r = (r + float64(r2)) / 2
			g = (g + float64(g2)) / 2
			b = (b + float64(b2)) / 2
		}
	}

	var c RGB
	x := r + g + b
	if x > 0 {
		c.Red = uint32(r / x * 255.0)
		c.Green = uint32(g / x * 255.0)
		c.Blue = uint32(b / x * 255.0)
	}
	return c
}

// request is an incoming request for an image.
type request struct {
	id     uid.ID    // ID of the image.
	size   ImageSize // If zero, return the image without altering size.
	fit    ImageFit
	format ImageFormat // Should never be empty.
	hash   []byte      // Incoming request hash value from the URL parameters.
}

func fromURL(u *url.URL) (_ *request, err error) {
	r := &request{}
	parts := strings.Split(u.Path, "/")
	if len(parts) == 0 {
		return nil, ErrBadURL
	}

	idStr, extension, found := strings.Cut(parts[len(parts)-1], ".")
	if !found {
		return nil, ErrBadURL
	}

	r.id, err = uid.FromString(idStr)
	if err != nil {
		return nil, ErrBadURL
	}

	if r.format = ImageFormat(extension); !r.format.Valid() {
		return nil, ErrImageFormatUnsupported
	}

	query := u.Query()
	if size := query.Get("size"); size != "" {
		if err = r.size.UnmarshalText([]byte(size)); err != nil {
			return nil, ErrBadURL
		}
	}

	r.fit = ImageFit(query.Get("fit"))
	if r.fit != "" && !r.fit.Supported() {
		return nil, ErrImageFitUnsupported
	}
	if !r.size.Zero() && r.fit == "" {
		return nil, errors.New("zero size requires a non-empty image fit")
	}

	r.hash, err = base64.RawURLEncoding.DecodeString(query.Get("sig"))
	if err != nil {
		return nil, ErrBadURL
	}
	return r, nil
}

// valid reports whether r has a valid signature.
func (r *request) valid() bool {
	return hmac.Equal(r.computeHash(), r.hash)
}

// computeHash returns the hash signature of r.
func (r *request) computeHash() []byte {
	hm := hmac.New(sha256.New, HMACKey)
	hm.Write(r.hashData())
	return hm.Sum(nil)
}

func (r *request) hashData() []byte {
	id := r.id.String()
	size := r.size.String() // may be "0"
	fit := ""
	if !r.size.Zero() {
		fit = string(r.fit)
	}
	ext := r.format.Extension()
	return []byte(id + size + fit + ext)
}

// filename returns a string of the format "{FileHash}_300x400_contain.jpeg"
// used for storing images for caching purposes.
func (r *request) filename() string {
	_, s := idToFolder(r.id)
	if !r.size.Zero() {
		s += "_" + r.size.String()
		// ImageFit only makes sense if a size (other than that of the original
		// image) is specified.
		if r.fit == "" {
			s += "_" + string(ImageFitDefault)
		} else {
			s += "_" + string(r.fit)
		}
	}
	s += r.format.Extension()
	return s
}

// url returns a string of the format "{ID}.jpeg?size=300&fit=contain&sig={MAC}".
// If key is nil, the signature query parameter is omitted from the URL.
func (r *request) url() string {
	v := url.Values{}
	if !r.size.Zero() {
		v.Set("size", r.size.String())
		v.Set("fit", string(r.fit))
	}

	if HMACKey != nil {
		v.Set("sig", base64.RawURLEncoding.EncodeToString(r.computeHash()))
	}

	var search string
	if len(v) > 0 {
		search = "?" + v.Encode()
	}
	return r.id.String() + r.format.Extension() + search
}

func cacheFilepath(r *request) string {
	folder, _ := idToFolder(r.id)
	// Cache files are stored in the same directory as diskStore and alongside
	// the original image.
	return path.Join(filesRootFolder, folder, r.filename())
}

func getCachedImage(r *request) (image []byte, err error) {
	return os.ReadFile(cacheFilepath(r))
}

func putToCache(image []byte, r *request) error {
	return os.WriteFile(cacheFilepath(r), image, 0755)
}

func removeFromCache(image uid.ID) error {
	folder, filename := idToFolder(image)
	return filepath.Walk(path.Join(filesRootFolder, folder), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			log.Printf("skipping unwalkable directory: %v", err)
			return nil
		}
		if info.IsDir() {
			return nil
		}
		base := filepath.Base(path)
		if strings.HasPrefix(base, filename) && strings.Contains(base, "_") {
			log.Println("deleting cached image: ", path)
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("failed to delete cached image %s: %w", image, err)
			}
		}
		return nil
	})
}

// ClearCache removes all cached image files.
func ClearCache() error {
	return filepath.Walk(path.Join(filesRootFolder), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			log.Printf("skipping unwalkable directory: %v", err)
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if strings.Contains(filepath.Base(path), "_") {
			log.Println("deleting cached image: ", path)
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("failed to delete cached image: %w", err)
			}
		}
		return nil
	})
}

// getImage returns an image (after optionally transforming it) as per the
// options in r. Make sure to check whether the request has a valid signature by
// calling r.Valid before calling this function.
func getImage(ctx context.Context, db *sql.DB, r *request, cacheEnabled bool) ([]byte, error) {
	if cacheEnabled {
		if image, err := getCachedImage(r); err != nil {
			if !os.IsNotExist(err) {
				log.Printf("getCachedImage error: %v\n", err)
			}
			// Failed retreiving from cache, proceed.
		} else {
			return image, nil
		}
	}

	record, err := GetImageRecord(ctx, db, r.id)
	if err != nil {
		return nil, err
	}

	store := record.store()
	if store == nil {
		return nil, fmt.Errorf("image store %v is not found", record.StoreName)
	}

	image, err := store.get(record)
	if err != nil {
		return nil, err
	}

	shouldProcess := false
	if !r.size.Zero() {
		if r.size.Width >= record.Width && r.size.Height >= record.Height {
			// Either requesting the image in its original
			// size or a larger one. In either case, return
			// the image in its original size.
			r.size = ImageSize{}
		} else {
			shouldProcess = true
		}
	}
	if r.format != "" && r.format != record.Format {
		shouldProcess = true
	}

	if shouldProcess {
		image, err = defaultConverter.convert(ctx, image, r)
		if err == nil && cacheEnabled {
			if err := putToCache(image, r); err != nil {
				log.Printf("putToCache error: %v\n", err)
			}
		}
	}
	return image, err
}

type convertRequest struct {
	request  *request
	image    []byte
	response chan convertResponse
	ctx      context.Context
}

type convertResponse struct {
	image []byte
	err   error
}

// In order to limit the number of parallel image conversion jobs.
type converter struct {
	incoming chan convertRequest
	done     chan struct{}
}

var defaultConverter = newConverter()

func newConverter() *converter {
	c := &converter{
		incoming: make(chan convertRequest),
		done:     make(chan struct{}),
	}
	go c.work()
	return c
}

// work keeps running until c.done is closed.
func (c *converter) work() {
	const workersCount = 2
	wg := sync.WaitGroup{}
	wg.Add(workersCount)
	for i := 0; i < workersCount; i++ {
		go func() {
			c.digest()
			wg.Done()
		}()
	}
	wg.Wait()
}

func (c *converter) digest() {
	for {
		select {
		case req := <-c.incoming:
			select {
			case <-req.ctx.Done():
				continue
			default:
			}

			image, err := convertImage(req.image, req.request)
			select {
			case req.response <- convertResponse{image: image, err: err}:
			case <-req.ctx.Done():
				continue
			case <-c.done:
				return
			}
		case <-c.done:
			return
		}
	}
}

var errConverterClosed = errors.New("converter is closed")

func (c *converter) convert(ctx context.Context, image []byte, r *request) ([]byte, error) {
	t0 := time.Now()
	req := convertRequest{
		image:    image,
		request:  r,
		ctx:      ctx,
		response: make(chan convertResponse),
	}

	select {
	case c.incoming <- req:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errConverterClosed
	}

	select {
	case res := <-req.response:
		if time.Since(t0) > time.Millisecond*300 {
			// Make note of requests that take too long.
			log.Printf("converter.convert (id: %v) took %v (format: %v, size: %v, fit: %v)\n", r.id, time.Since(t0), r.format, r.size, r.fit)
		}
		return res.image, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errConverterClosed
	}
}

// close returns all running go-routines processing images.
func (c *converter) close() {
	close(c.done)
}

const (
	defaultJPEGQuality = 75
	maxImageDimension  = 16384
	maxImagePixels     = 50_000_000
)

func convertImage(data []byte, r *request) ([]byte, error) {
	img, format, err := decodeImage(data)
	if err != nil {
		return nil, err
	}
	if r.format != "" {
		format = r.format
	}
	if format != ImageFormatJPEG && format != ImageFormatPNG {
		return nil, ErrImageFormatUnsupported
	}
	if !r.size.Zero() {
		img, err = resizeImage(img, r.size.Width, r.size.Height, r.fit)
		if err != nil {
			return nil, err
		}
	}
	return encodeImage(img, format)
}

// If width or height is zero the image is returned as it was.
func resizeImage(src image.Image, width, height int, fit ImageFit) (image.Image, error) {
	if width == 0 || height == 0 {
		return src, nil
	}

	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()

	var dst *image.RGBA
	var cropRect image.Rectangle
	switch fit {
	case ImageFitCover:
		cw, ch := ImageCoverSize(srcW, srcH, width, height)
		x0 := sb.Min.X + (srcW-cw)/2
		y0 := sb.Min.Y + (srcH-ch)/2
		cropRect = image.Rect(x0, y0, x0+cw, y0+ch)
		dst = image.NewRGBA(image.Rect(0, 0, width, height))
	case ImageFitContain:
		w, h := ImageContainSize(srcW, srcH, width, height)
		if w == srcW && h == srcH {
			return src, nil
		}
		cropRect = sb
		dst = image.NewRGBA(image.Rect(0, 0, max(1, w), max(1, h)))
	default:
		return nil, errors.New("unknown image fit")
	}

	scaleImage(dst, src, cropRect)
	return dst, nil
}

type sampleWindow struct {
	start   int
	weights []float32
}

func catmullRom(t float64) float64 {
	t = math.Abs(t)
	switch {
	case t >= 2:
		return 0
	case t < 1:
		return (1.5*t-2.5)*t*t + 1
	default:
		return ((-0.5*t+2.5)*t-4)*t + 2
	}
}

func buildCatmullRomWindows(srcLen, dstLen int) (windows []sampleWindow, maxWindow int) {
	scale := float64(srcLen) / float64(dstLen)
	halfWidth, filterScale := 2.0, 1.0
	if scale > 1 {
		halfWidth *= scale
		filterScale = 1.0 / scale
	}

	windows = make([]sampleWindow, dstLen)
	allWeights := make([]float32, 0, dstLen*(int(math.Ceil(2*halfWidth))+2))

	for dstPos := range windows {
		center := (float64(dstPos)+0.5)*scale - 0.5
		left := max(0, int(math.Floor(center-halfWidth)))
		right := min(srcLen, int(math.Ceil(center+halfWidth)))
		weightsStart := len(allWeights)

		var weightSum float64
		for srcPos := left; srcPos < right; srcPos++ {
			weight := catmullRom((center - float64(srcPos)) * filterScale)
			allWeights = append(allWeights, float32(weight))
			weightSum += weight
		}
		windowWeights := allWeights[weightsStart:]
		if weightSum != 0 {
			invWeightSum := float32(1.0 / weightSum)
			for i := range windowWeights {
				windowWeights[i] *= invWeightSum
			}
		}

		windows[dstPos] = sampleWindow{start: left, weights: windowWeights}
		maxWindow = max(maxWindow, len(windowWeights))
	}
	return windows, maxWindow
}

// scaleImage scales the image using a custom Catmull-Rom filter. It uses a
// small row-window ring buffer that allows the Catmull-Rom filter to build the
// output row-by-row.
func scaleImage(dst *image.RGBA, src image.Image, cropRect image.Rectangle) {
	dstWidth, dstHeight := dst.Bounds().Dx(), dst.Bounds().Dy()
	srcWidth, srcHeight := cropRect.Dx(), cropRect.Dy()

	xWindows, _ := buildCatmullRomWindows(srcWidth, dstWidth)
	yWindows, maxVerticalWindow := buildCatmullRomWindows(srcHeight, dstHeight)

	windowRows := max(1, maxVerticalWindow)
	rowLen := dstWidth * 4
	rowBuffer := make([]float32, windowRows*rowLen)
	blendedRow := make([]float32, rowLen)
	srcScanline := image.NewRGBA(image.Rect(0, 0, srcWidth, 1))

	nextSrcRow := 0
	for dstY, yWin := range yWindows {
		for ; nextSrcRow < yWin.start+len(yWin.weights); nextSrcRow++ {
			draw.Draw(srcScanline, srcScanline.Bounds(), src, image.Pt(cropRect.Min.X, cropRect.Min.Y+nextSrcRow), draw.Src)
			ringOffset := (nextSrcRow % windowRows) * rowLen
			scaledRow := rowBuffer[ringOffset : ringOffset+rowLen]
			for dstX, xWin := range xWindows {
				var r, g, b, a float32
				srcStart := xWin.start * 4
				for i, weight := range xWin.weights {
					srcOffset := srcStart + i*4
					r += float32(srcScanline.Pix[srcOffset+0]) * weight
					g += float32(srcScanline.Pix[srcOffset+1]) * weight
					b += float32(srcScanline.Pix[srcOffset+2]) * weight
					a += float32(srcScanline.Pix[srcOffset+3]) * weight
				}
				dstOffset := dstX * 4
				scaledRow[dstOffset+0] = r
				scaledRow[dstOffset+1] = g
				scaledRow[dstOffset+2] = b
				scaledRow[dstOffset+3] = a
			}
		}

		clear(blendedRow)
		for i, weight := range yWin.weights {
			ringOffset := ((yWin.start + i) % windowRows) * rowLen
			for ch, val := range rowBuffer[ringOffset : ringOffset+rowLen] {
				blendedRow[ch] += val * weight
			}
		}

		dstRow := dst.Pix[dstY*dst.Stride : dstY*dst.Stride+rowLen]
		for ch, val := range blendedRow {
			dstRow[ch] = uint8(min(255, max(0, val+0.5)))
		}
	}
}

// ImageOptions hold optional arguments to SaveImage.
type ImageOptions struct {
	Width, Height int
	Format        ImageFormat
	Fit           ImageFit
	AltText       string
}

// SaveImage saves the provided image in the image store with the name storeName
// and creates a row in the images table. The argument opts can be nil, in which
// case default values are used.
func SaveImage(ctx context.Context, db *sql.DB, storeName string, file []byte, opts *ImageOptions) (*ImageRecord, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil
	}

	id, err := SaveImageTx(ctx, tx, storeName, file, opts)
	if err != nil {
		if err := tx.Rollback(); err != nil {
			log.Println("images.SaveImage rollback error: ", err)
		}
		return nil, err
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}

	return GetImageRecord(ctx, db, id)
}

// If SkipProcessing is set to true, images are saved as is, without compressing
// nor changing their size or format. Warning: This may lead to inadvertently
// storing (and leaking) image metadata.
var SkipProcessing = false

func SaveImageTx(ctx context.Context, tx *sql.Tx, storeName string, file []byte, opts *ImageOptions) (uid.ID, error) {
	if opts == nil {
		opts = &ImageOptions{
			Format: ImageFormatJPEG,
		}
	}

	var img []byte
	var decodedImg image.Image
	var err error
	if SkipProcessing {
		img = file
		_, format, err := image.DecodeConfig(bytes.NewReader(img))
		if err != nil || !ImageFormat(format).Valid() {
			return uid.ID{}, ErrImageFormatUnsupported
		}
		opts.Format = ImageFormat(format)

		decodedImg, _, err = decodeImage(img)
		if err != nil {
			return uid.ID{}, err
		}
		if opts.Width != 0 && opts.Height != 0 {
			resized, err := resizeImage(decodedImg, opts.Width, opts.Height, opts.Fit)
			if err != nil {
				return uid.ID{}, err
			}
			if resized != decodedImg {
				decodedImg = resized
				img, err = encodeImage(decodedImg, opts.Format)
				if err != nil {
					return uid.ID{}, err
				}
			}
		}
	} else {
		var srcFormat ImageFormat
		decodedImg, srcFormat, err = decodeImage(file)
		if err != nil {
			return uid.ID{}, err
		}
		format := opts.Format
		if format == "" {
			format = srcFormat
		}
		if format != ImageFormatJPEG && format != ImageFormatPNG {
			return uid.ID{}, ErrImageFormatUnsupported
		}
		decodedImg, err = resizeImage(decodedImg, opts.Width, opts.Height, opts.Fit)
		if err != nil {
			return uid.ID{}, err
		}
		img, err = encodeImage(decodedImg, format)
		if err != nil {
			return uid.ID{}, err
		}
	}

	store := matchStore(storeName)
	if store == nil {
		return uid.ID{}, ErrStoreNotRegistered
	}

	width, height := decodedImg.Bounds().Dx(), decodedImg.Bounds().Dy()
	averageColor := AverageColor(decodedImg)

	id := uid.New()
	query, args := msql.BuildInsertQuery("images", []msql.ColumnValue{
		{Name: "id", Value: id},
		{Name: "store_name", Value: storeName},
		{Name: "format", Value: opts.Format},
		{Name: "width", Value: width},
		{Name: "height", Value: height},
		{Name: "size", Value: len(img)},
		{Name: "upload_size", Value: len(file)},
		{Name: "average_color", Value: averageColor},
	})

	if _, err = tx.ExecContext(ctx, query, args...); err != nil {
		return uid.ID{}, err
	}

	if err = store.save(&ImageRecord{
		ID:        id,
		StoreName: storeName,
		Format:    opts.Format,
	}, img); err != nil {
		return uid.ID{}, fmt.Errorf("error saving image: %v", err)
	}

	return id, nil
}

func DeleteImagesTx(ctx context.Context, tx *sql.Tx, db *sql.DB, images ...uid.ID) error {
	records, err := GetImageRecords(ctx, db, images...)
	if err != nil {
		return err
	}

	for _, record := range records {
		if err := record.store().delete(record); err != nil {
			return err
		}
	}

	// Attempt to remove images from cache. Continue even on failure.
	for _, image := range images {
		if err := removeFromCache(image); err != nil {
			log.Printf("error removing images from cache on image id %v", err)
		}
	}

	args := make([]any, len(images))
	for i := range images {
		args[i] = images[i]
	}

	_, err = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM images WHERE id IN %s", msql.InClauseQuestionMarks(len(images))), args...)
	return err
}

func decodeImage(buf []byte) (image.Image, ImageFormat, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(buf))
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, "", ErrImageFormatUnsupported
		}
		return nil, "", err
	}
	if !ImageFormat(format).Valid() {
		return nil, "", ErrImageFormatUnsupported
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDimension || cfg.Height > maxImageDimension || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, "", ErrImageTooLarge
	}

	var img image.Image
	if ImageFormat(format) == ImageFormatJPEG {
		img, err = jpegn.Decode(bytes.NewReader(buf))
	} else {
		img, _, err = image.Decode(bytes.NewReader(buf))
	}
	if err != nil {
		if errors.Is(err, image.ErrFormat) {
			return nil, "", ErrImageFormatUnsupported
		}
		return nil, "", err
	}
	if ImageFormat(format) == ImageFormatJPEG {
		if orient := readJPEGOrientation(buf); orient > 1 {
			img = applyOrientation(img, orient)
		}
	}
	return img, ImageFormat(format), nil
}

// readJPEGOrientation returns the EXIF orientation tag (1..8) from a JPEG, or 1 if absent/invalid.
func readJPEGOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+1 < len(data); {
		if data[i] != 0xFF {
			return 1
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			return 1
		}
		marker := data[i]
		i++
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if i+2 > len(data) {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 && segLen >= 16 && bytes.Equal(data[i+2:i+8], []byte("Exif\x00\x00")) {
			return parseTIFFOrientation(data[i+8 : i+segLen])
		}
		i += segLen
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return 1
	}
	ifdOff := uint64(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > uint64(len(tiff)) {
		return 1
	}
	n := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	for j := 0; j < n; j++ {
		off := int(ifdOff) + 2 + j*12
		if off < 0 || off+12 > len(tiff) {
			return 1
		}
		if bo.Uint16(tiff[off:off+2]) == 0x0112 {
			if v := int(bo.Uint16(tiff[off+8 : off+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

func applyOrientation(src image.Image, orient int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dstW, dstH := w, h
	if orient >= 5 && orient <= 8 {
		dstW, dstH = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			switch orient {
			case 2:
				dst.Set(w-1-x, y, c)
			case 3:
				dst.Set(w-1-x, h-1-y, c)
			case 4:
				dst.Set(x, h-1-y, c)
			case 5:
				dst.Set(y, x, c)
			case 6:
				dst.Set(h-1-y, x, c)
			case 7:
				dst.Set(h-1-y, w-1-x, c)
			case 8:
				dst.Set(y, w-1-x, c)
			}
		}
	}
	return dst
}

func encodeImage(img image.Image, format ImageFormat) ([]byte, error) {
	var buf bytes.Buffer
	switch format {
	case ImageFormatJPEG:
		if o, ok := img.(interface{ Opaque() bool }); !ok || !o.Opaque() {
			b := img.Bounds()
			flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
			draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
			draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over)
			img = flat
		}
		if err := jpegn.Encode(&buf, img, &jpegn.EncodeOptions{Quality: defaultJPEGQuality}); err != nil {
			return nil, err
		}
	case ImageFormatPNG:
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
	default:
		return nil, ErrImageFormatUnsupported
	}
	return buf.Bytes(), nil
}
