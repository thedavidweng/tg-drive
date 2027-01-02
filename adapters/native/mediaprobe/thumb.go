package mediaprobe

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
)

func findSiblingCover(mediaPath string, wantVideoCover bool) (thumb, cover []byte, source string) {
	dir := filepath.Dir(mediaPath)
	stem := strings.TrimSuffix(filepath.Base(mediaPath), filepath.Ext(mediaPath))
	candidates := []string{
		stem + ".jpg",
		stem + ".jpeg",
		stem + ".png",
		"poster.jpg",
		"poster.jpeg",
		"poster.png",
		"cover.jpg",
		"cover.jpeg",
		"cover.png",
		"folder.jpg",
	}
	for _, name := range candidates {
		p := filepath.Join(dir, name)
		if p == mediaPath {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxEmbeddedImageReadBytes {
			continue
		}
		img, err := decodeImageFile(p)
		if err != nil {
			continue
		}
		t, err := encodeThumbImage(img)
		if err != nil || len(t) == 0 {
			continue
		}
		var c []byte
		if wantVideoCover {
			c, _ = encodeJPEGConstrained(img, MaxVideoCoverDimension, 1024*1024)
		}
		return t, c, p
	}
	return nil, nil, ""
}

func decodeImageFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	img, _, err := image.Decode(f)
	return img, err
}

func encodeThumbFromFile(path string) ([]byte, error) {
	img, err := decodeImageFile(path)
	if err != nil {
		return nil, err
	}
	return encodeThumbImage(img)
}

func encodeThumbBytes(raw []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	return encodeThumbImage(img)
}

func encodeThumbImage(img image.Image) ([]byte, error) {
	return encodeJPEGConstrained(img, MaxThumbDimension, MaxThumbBytes)
}

func encodeJPEGConstrained(img image.Image, maxDim, maxBytes int) ([]byte, error) {
	resized := resizeFit(img, maxDim)
	for _, q := range []int{85, 75, 60, 45, 30} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() <= maxBytes {
			return buf.Bytes(), nil
		}
	}
	return nil, errors.New("thumbnail exceeds size budget")
}

func resizeFit(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return src
	}
	if sw <= maxDim && sh <= maxDim {
		return src
	}
	var dw, dh int
	if sw >= sh {
		dw = maxDim
		dh = max(1, sh*maxDim/sw)
	} else {
		dh = maxDim
		dw = max(1, sw*maxDim/sh)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		sy := float64(y) * float64(sh-1) / float64(max(1, dh-1))
		y0 := int(sy)
		y1 := min(y0+1, sh-1)
		fy := sy - float64(y0)
		for x := range dw {
			sx := float64(x) * float64(sw-1) / float64(max(1, dw-1))
			x0 := int(sx)
			x1 := min(x0+1, sw-1)
			fx := sx - float64(x0)

			c00 := src.At(b.Min.X+x0, b.Min.Y+y0)
			c10 := src.At(b.Min.X+x1, b.Min.Y+y0)
			c01 := src.At(b.Min.X+x0, b.Min.Y+y1)
			c11 := src.At(b.Min.X+x1, b.Min.Y+y1)
			dst.SetRGBA(x, y, bilerpRGBA(c00, c10, c01, c11, fx, fy))
		}
	}
	return dst
}

func bilerpRGBA(c00, c10, c01, c11 color.Color, fx, fy float64) color.RGBA {
	r00, g00, b00, _ := c00.RGBA()
	r10, g10, b10, _ := c10.RGBA()
	r01, g01, b01, _ := c01.RGBA()
	r11, g11, b11, _ := c11.RGBA()
	mix := func(v00, v10, v01, v11 uint32) uint8 {
		top := float64(v00)*(1-fx) + float64(v10)*fx
		bot := float64(v01)*(1-fx) + float64(v11)*fx
		return uint8((top*(1-fy) + bot*fy) / 257.0)
	}
	return color.RGBA{
		R: mix(r00, r10, r01, r11),
		G: mix(g00, g10, g01, g11),
		B: mix(b00, b10, b01, b11),
		A: 255,
	}
}
