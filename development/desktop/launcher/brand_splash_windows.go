//go:build windows

package main

import (
	"bytes"
	_ "embed"
	"image/png"
	"runtime"
	"sync"
	"unsafe"
)

//go:embed assets/brand-splash.png
var inferionSplashBrandPNG []byte

var inferionBrandStretch = splashGDI.NewProc("StretchDIBits")
var inferionBrandOnce sync.Once
var inferionBrandBGRA []byte

type inferionBitmapHeader struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	ClrUsed, ClrImportant        uint32
}

func drawInferionSplashBrand(dc uintptr) bool {
	const width, height = 420, 145
	inferionBrandOnce.Do(func() {
		img, err := png.Decode(bytes.NewReader(inferionSplashBrandPNG))
		if err != nil || img.Bounds().Dx() != width || img.Bounds().Dy() != height {
			return
		}
		pixels := make([]byte, width*height*4)
		bounds := img.Bounds()
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
				i := (y*width + x) * 4
				pixels[i], pixels[i+1], pixels[i+2] = byte(b>>8), byte(g>>8), byte(r>>8)
			}
		}
		inferionBrandBGRA = pixels
	})
	if len(inferionBrandBGRA) == 0 {
		return false
	}
	header := inferionBitmapHeader{
		Size:  uint32(unsafe.Sizeof(inferionBitmapHeader{})),
		Width: width, Height: -height, Planes: 1, BitCount: 32,
		SizeImage: uint32(len(inferionBrandBGRA)),
	}
	result, _, _ := inferionBrandStretch.Call(dc, 0, 0, width, height, 0, 0, width, height,
		uintptr(unsafe.Pointer(&inferionBrandBGRA[0])), uintptr(unsafe.Pointer(&header)), 0, 0x00cc0020)
	runtime.KeepAlive(inferionBrandBGRA)
	runtime.KeepAlive(header)
	return int32(result) > 0
}
