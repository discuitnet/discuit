package images

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"reflect"
	"testing"

	"github.com/discuitnet/discuit/internal/uid"
	"github.com/gen2brain/jpegn"
)

func init() {
	createFolders = false
}

func TestImageParamsFilename(t *testing.T) {
	zeroID := uid.From(0, 0)
	cases := []struct {
		params         request
		expectFilename string
	}{
		{
			params:         request{id: zeroID, size: ImageSize{300, 300}, fit: ImageFitContain, format: ImageFormatJPEG},
			expectFilename: "13f149e737ec4063fc1d37aee9beabc4b4bbf_300_contain.jpeg",
		},
		{
			params:         request{id: zeroID, size: ImageSize{300, 400}, fit: ImageFitCover, format: ImageFormatWEBP},
			expectFilename: "13f149e737ec4063fc1d37aee9beabc4b4bbf_300x400_cover.webp",
		},
		{
			params:         request{id: zeroID, format: ImageFormatJPEG},
			expectFilename: "13f149e737ec4063fc1d37aee9beabc4b4bbf.jpeg",
		},
		{
			params:         request{id: zeroID, format: ImageFormatWEBP, fit: "cover"},
			expectFilename: "13f149e737ec4063fc1d37aee9beabc4b4bbf.webp",
		},
	}
	for _, item := range cases {
		gotFilename := item.params.filename()
		if gotFilename != item.expectFilename {
			t.Errorf("expected filename %v, got %v", item.expectFilename, gotFilename)
		}
	}
}

func TestFromURL(t *testing.T) {
	zeroID := uid.From(0, 0)
	cases := []struct {
		url         string
		errExpected bool
		expectedErr error // not checked if nil
		expectReq   *request
	}{
		{
			"/images/000000000000000000000000.jpeg?size=300x300&fit=contain&sig=aGFoYQ",
			false,
			nil,
			&request{
				id:     zeroID,
				size:   ImageSize{300, 300},
				format: ImageFormatJPEG,
				fit:    ImageFitContain,
				hash:   []byte("haha"),
			},
		},
		{
			"/images/000000000000000000000000.what?size=300x300&fit=contain&sig=aGFoYQ",
			true,
			ErrImageFormatUnsupported,
			&request{
				id:     zeroID,
				size:   ImageSize{300, 300},
				format: "",
				fit:    ImageFitContain,
				hash:   []byte("haha"),
			},
		},
	}
	for _, item := range cases {
		u, _ := url.Parse(item.url)
		gotReq, err := fromURL(u)
		if err != nil {
			if !item.errExpected {
				t.Errorf("expected an error but got no error (url: %v): \"%v\"", item.url, err)
			}
			if item.expectedErr != nil && err != item.expectedErr {
				t.Errorf("expected error \"%v\" but got error \"%v\" (url: %v)", item.expectedErr, err, item.url)
			}
			continue
		} else {
			if item.errExpected {
				t.Errorf("not expected an error but got an error (url: %v)", item.url)
			}
		}
		if !reflect.DeepEqual(gotReq, item.expectReq) {
			t.Errorf("expect Request %v, got Request %v (url: %v)", item.expectReq, gotReq, item.url)
		}
	}
}

func TestRGBMarshal(t *testing.T) {
	cases := []struct {
		color      RGB
		expectJSON string
	}{
		{color: RGB{Red: 20, Green: 30, Blue: 40}, expectJSON: `"rgb(20,30,40)"`},
	}
	for _, item := range cases {
		gotJSON, err := json.Marshal(item.color)
		if err != nil {
			t.Errorf("marshalling RGB got error: %v", err)
		}
		if string(gotJSON) != item.expectJSON {
			t.Errorf("expected json '%v', got json '%v'", item.expectJSON, string(gotJSON))
		}
	}
}

func TestRGBUnmarshal(t *testing.T) {
	type d struct {
		Color RGB `json:"color"`
	}
	items := []struct {
		json      string
		expect    d
		expectErr bool
	}{
		{json: `{"color":"rgb(10,20,30)"}`, expect: d{RGB{Red: 10, Green: 20, Blue: 30}}},
		{json: `{"color":"rgb(10, 20, 30)"}`, expect: d{RGB{Red: 10, Green: 20, Blue: 30}}},
		{json: `{"color":"rgb(10, 20 , 30)"}`, expect: d{RGB{Red: 10, Green: 20, Blue: 30}}},
		{json: `{"color":"rgb( 0, 20 , 0 )"}`, expect: d{RGB{Red: 0, Green: 20, Blue: 0}}},
		{json: `{"color":""}`, expectErr: true},
		{json: `{"color":"rgb(,,)"}`, expectErr: true},
		{json: `{"color":"rg b(10,20,30)"}`, expectErr: true},
		{json: `{"color":null}`},
		{json: `{"color":""}`, expectErr: true},
	}
	for _, item := range items {
		var got d
		err := json.Unmarshal([]byte(item.json), &got)
		if !item.expectErr && err != nil {
			t.Errorf("error unmarshalling RGB ('%v'): %v", item.json, err)
		}
		if item.expectErr && err == nil {
			t.Errorf("expected error but not got none (json: '%v')", item.json)
		}
		if !reflect.DeepEqual(got, item.expect) {
			t.Errorf("unmarshalling RBG; expected '%v', got '%v'", item.expect.Color, got.Color)
		}
	}
}

func TestImageCoverSize(t *testing.T) {
	cases := []struct {
		imgW, imgH, boxW, boxH int
		wantW, wantH           int
	}{
		{400, 200, 100, 100, 200, 200}, // wider than box: crops width
		{200, 400, 100, 100, 200, 200}, // taller than box: crops height
		{400, 200, 200, 100, 400, 200}, // same aspect ratio: no crop
		{1000, 10, 1, 100, 1, 10},      // extreme ratio: clamps to >= 1
	}
	for _, tc := range cases {
		w, h := ImageCoverSize(tc.imgW, tc.imgH, tc.boxW, tc.boxH)
		if w != tc.wantW || h != tc.wantH {
			t.Errorf("ImageCoverSize(%d,%d,%d,%d) = (%d,%d), want (%d,%d)",
				tc.imgW, tc.imgH, tc.boxW, tc.boxH, w, h, tc.wantW, tc.wantH)
		}
	}
}

func TestConvertImage(t *testing.T) {
	// 400x200 image: red outer 100px strips, blue center 200x200 square.
	canvas := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 400; x++ {
			if x >= 100 && x < 300 {
				canvas.SetNRGBA(x, y, color.NRGBA{B: 255, A: 255})
			} else {
				canvas.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	src := buf.Bytes()

	cases := []struct {
		req          request
		wantW, wantH int
		wantFormat   string
	}{
		{request{size: ImageSize{100, 100}, fit: ImageFitCover, format: ImageFormatJPEG}, 100, 100, "jpeg"},
		{request{size: ImageSize{100, 100}, fit: ImageFitContain, format: ImageFormatPNG}, 100, 50, "png"},
	}
	for _, tc := range cases {
		out, err := convertImage(src, &tc.req)
		if err != nil {
			t.Fatalf("convertImage(%+v): %v", tc.req, err)
		}
		img, format, err := image.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("image.Decode: %v", err)
		}
		if format != tc.wantFormat || img.Bounds().Dx() != tc.wantW || img.Bounds().Dy() != tc.wantH {
			t.Errorf("got %s %dx%d, want %s %dx%d", format, img.Bounds().Dx(), img.Bounds().Dy(), tc.wantFormat, tc.wantW, tc.wantH)
		}
		if tc.req.fit == ImageFitCover {
			// Center crop should keep only the blue center square, discarding the red strips.
			r, _, b, _ := img.At(5, 50).RGBA()
			if r>>8 > 20 || b>>8 < 230 {
				t.Errorf("cover crop leaked outer strip at (5,50): r=%d b=%d", r>>8, b>>8)
			}
		}
	}

	if _, err := convertImage([]byte("invalid"), &request{format: ImageFormatJPEG}); err != ErrImageFormatUnsupported {
		t.Errorf("got %v, want ErrImageFormatUnsupported", err)
	}
	if _, err := convertImage(src, &request{format: ImageFormatWEBP}); err != ErrImageFormatUnsupported {
		t.Errorf("got %v, want ErrImageFormatUnsupported", err)
	}
}

func buildEXIFJPEG(t *testing.T, w, h int, bo binary.ByteOrder, orient uint16) []byte {
	t.Helper()
	var raw bytes.Buffer
	if err := jpegn.Encode(&raw, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	var tiff bytes.Buffer
	if bo == binary.LittleEndian {
		tiff.WriteString("II")
	} else {
		tiff.WriteString("MM")
	}
	binary.Write(&tiff, bo, uint16(42))
	binary.Write(&tiff, bo, uint32(8))
	binary.Write(&tiff, bo, uint16(1))
	binary.Write(&tiff, bo, uint16(0x0112))
	binary.Write(&tiff, bo, uint16(3))
	binary.Write(&tiff, bo, uint32(1))
	binary.Write(&tiff, bo, orient)
	binary.Write(&tiff, bo, uint16(0))

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(raw.Bytes()[:2])
	out.Write([]byte{0xFF, 0xE1})
	binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
	out.Write(payload)
	out.Write(raw.Bytes()[2:])
	return out.Bytes()
}

func TestReadJPEGOrientation(t *testing.T) {
	// Valid big-endian & little-endian orientations
	for _, bo := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		for orient := uint16(1); orient <= 8; orient++ {
			if got := readJPEGOrientation(buildEXIFJPEG(t, 20, 10, bo, orient)); got != int(orient) {
				t.Errorf("bo=%v orient=%d: got %d", bo, orient, got)
			}
		}
	}

	// Out-of-range orientation, missing EXIF, and malformed/truncated inputs must safely return 1.
	malformed := [][]byte{
		nil,
		{},
		{0xFF, 0xD8},
		{0x00, 0x00, 0x00, 0x00},
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x01}, // segLen < 2
		{0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF, 'E', 'x', 'i', 'f'},                                                // segLen past EOF
		buildEXIFJPEG(t, 20, 10, binary.BigEndian, 9),                                                           // invalid orientation value
		{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10, 'E', 'x', 'i', 'f', 0, 0, 'M', 'M', 0, 42, 0xFF, 0xFF, 0xFF, 0xFF}, // OOB IFD offset
	}
	for i, data := range malformed {
		if got := readJPEGOrientation(data); got != 1 {
			t.Errorf("malformed[%d]: got %d, want 1", i, got)
		}
	}
}

func TestJPEGOrientation(t *testing.T) {
	// Orientation 6 (90° CW) and 8 (90° CCW) swap width/height; 3 (180°) keeps them.
	for _, tc := range []struct {
		orient       uint16
		wantW, wantH int
	}{
		{3, 20, 10},
		{6, 10, 20},
		{8, 10, 20},
	} {
		img, _, err := decodeImage(buildEXIFJPEG(t, 20, 10, binary.BigEndian, tc.orient))
		if err != nil {
			t.Fatalf("decodeImage(orient=%d): %v", tc.orient, err)
		}
		if img.Bounds().Dx() != tc.wantW || img.Bounds().Dy() != tc.wantH {
			t.Errorf("orient=%d: got %dx%d, want %dx%d", tc.orient, img.Bounds().Dx(), img.Bounds().Dy(), tc.wantW, tc.wantH)
		}
	}
}

func TestDecodeImageMaxDimensions(t *testing.T) {
	makePNGHeader := func(w, h uint32) []byte {
		var buf bytes.Buffer
		buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
		binary.Write(&buf, binary.BigEndian, uint32(13)) // IHDR length
		var ihdr bytes.Buffer
		ihdr.WriteString("IHDR")
		binary.Write(&ihdr, binary.BigEndian, w)
		binary.Write(&ihdr, binary.BigEndian, h)
		ihdr.Write([]byte{8, 2, 0, 0, 0}) // 8-bit RGB
		buf.Write(ihdr.Bytes())
		binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(ihdr.Bytes()))
		return buf.Bytes()
	}

	for _, tc := range []struct {
		name string
		w, h uint32
	}{
		{"width exceeds max side", maxImageDimension + 1, 10},
		{"height exceeds max side", 10, maxImageDimension + 1},
		{"pixels exceed 50MP", 10000, 10000},
	} {
		if _, _, err := decodeImage(makePNGHeader(tc.w, tc.h)); err != ErrImageTooLarge {
			t.Errorf("%s (%dx%d): got %v, want ErrImageTooLarge", tc.name, tc.w, tc.h, err)
		}
	}
}

func TestScaleImage(t *testing.T) {
	// 1. Solid NRGBA with 50% alpha -> premultiplied RGBA should average accurately.
	nrgba := image.NewNRGBA(image.Rect(0, 0, 100, 75))
	for y := 0; y < 75; y++ {
		for x := 0; x < 100; x++ {
			nrgba.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, 33, 25))
	scaleImage(dst, nrgba, nrgba.Bounds())
	got := dst.RGBAAt(16, 12)
	// Premultiplied: 200*128/255 ≈ 100, 100*128/255 ≈ 50, 50*128/255 ≈ 25, A = 128.
	if got.R < 98 || got.R > 102 || got.G < 48 || got.G > 52 || got.B < 23 || got.B > 27 || got.A < 126 || got.A > 130 {
		t.Errorf("NRGBA downscale got %+v, want ~{100 50 25 128}", got)
	}

	// 2. Cropped downscale on RGBA: left half red, right half green; crop right half only.
	rgba := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			if x < 50 {
				rgba.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
			} else {
				rgba.SetRGBA(x, y, color.RGBA{G: 255, A: 255})
			}
		}
	}
	dstCrop := image.NewRGBA(image.Rect(0, 0, 17, 17))
	scaleImage(dstCrop, rgba, image.Rect(50, 0, 100, 100))
	if c := dstCrop.RGBAAt(0, 0); c.R != 0 || c.G != 255 || c.A != 255 {
		t.Errorf("cropped RGBA downscale leaked red: got %+v", c)
	}

	// 3. Upscale fallback (ApproxBiLinear).
	small := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			small.SetRGBA(x, y, color.RGBA{B: 200, A: 255})
		}
	}
	dstUp := image.NewRGBA(image.Rect(0, 0, 30, 30))
	scaleImage(dstUp, small, small.Bounds())
	if c := dstUp.RGBAAt(15, 15); c.B != 200 || c.A != 255 {
		t.Errorf("upscale got %+v, want {0 0 200 255}", c)
	}
}
