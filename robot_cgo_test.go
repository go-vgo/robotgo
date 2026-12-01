//go:build !wayland && !win && !libei && !mac && !x11 && !purego
// +build !wayland,!win,!libei,!mac,!x11,!purego

// Copyright (c) 2016-2026 AtomAI, All rights reserved.
//
// See the COPYRIGHT file at the top-level directory of this distribution and at
// https://github.com/go-vgo/robotgo/blob/master/LICENSE
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0>
//
// This file may not be copied, modified, or distributed
// except according to those terms.

package robotgo

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/vcaesar/tt"
)

// Cgo-only surface (C bitmaps and C.MMRGBHex) that the pure-Go backends do
// not expose; the portable half of these checks lives in robotgo_test.go.

func TestColorCgo(t *testing.T) {
	requireDisplay(t)

	s := GetPixelColor(10, 10)
	c := GetPxColor(10, 10)
	tt.Equal(t, s, PadHex(c))
}

func TestImageCgo(t *testing.T) {
	requireDisplay(t)

	bit := CaptureScreen()
	if bit == nil {
		// ToImage must not crash on a failed capture (nil C bitmap).
		tt.Equal(t, 0, Width(ToImage(bit)))
		t.Skip("CaptureScreen returned nil: no Screen Recording permission")
	}
	defer FreeBitmap(bit)

	img := ToImage(bit)
	tt.NotZero(t, Width(img))
	tt.NotZero(t, Height(img))
}

func TestHexConv(t *testing.T) {
	tt.Equal(t, "abcdef", PadHexs(UintToHex(0xABCDEF)))
	tt.Equal(t, "abcdef", PadHex(ToMMRGBHex(UintToHex(0xABCDEF))))
	tt.Equal(t, "0a141e", PadHex(U32ToHex(RgbToHex(10, 20, 30))))
	// HexToRgb returns {r, g, b}; U8ToHex reads the first byte.
	tt.Equal(t, "0000ab", PadHex(U8ToHex(HexToRgb(0xABCDEF))))
}

func TestMouseButtonStringUnknown(t *testing.T) {
	name := MouseButtonString(CheckMouse(Mleft) + 100)
	tt.True(t, strings.HasPrefix(name, "button"), name)
}

// Bad argument types and non-positive counts return before any event is posted.
func TestClickArgsNoEvent(t *testing.T) {
	err := Click(1)
	tt.NotNil(t, err)
	tt.Equal(t, "first argument must be a button string", err.Error())

	err = Click(Mleft, "yes")
	tt.NotNil(t, err)
	tt.Equal(t, "second argument must be a bool indicating double click", err.Error())

	tt.Nil(t, MultiClick(Mleft, 0))
	tt.Nil(t, MultiClick(Mleft, -1))
	tt.False(t, MoveMouseSmooth(1, 1, "right", 5.0))
}

func TestScaleXAliases(t *testing.T) {
	x := ScaleX()
	tt.Equal(t, int(float64(x)/0.96), Scale0())
	tt.Equal(t, 7*Scale1()/100, Mul(7))
	if runtime.GOOS != "windows" {
		// only Windows reports a DPI
		tt.Equal(t, 0, x)
		tt.Equal(t, 100, Scale1())
		tt.Equal(t, 0, GetHWNDByPid(os.Getpid()))
	}
}

func TestXDisplayName(t *testing.T) {
	if runtime.GOOS != "linux" {
		err := SetXDisplayName(":0")
		tt.NotNil(t, err)
		tt.True(t, strings.Contains(err.Error(), "only supported on Linux"), err.Error())
		CloseMainDisplay() // no-op
		// Must not abort: the C side used to free a string literal here.
		tt.Equal(t, "GetXDisplayName is only supported on Linux", GetXDisplayName())
		return
	}

	name := os.Getenv("DISPLAY")
	if name == "" {
		t.Skip("no X display")
	}
	tt.Nil(t, SetXDisplayName(name))
	tt.Equal(t, name, GetXDisplayName())
	// Setting it again frees the previous name.
	tt.Nil(t, SetXDisplayName(name))
	tt.Equal(t, name, GetXDisplayName())
}

func TestBitmapConv(t *testing.T) {
	if got := ToBitmap(nil); got != (Bitmap{}) {
		t.Errorf("ToBitmap(nil) = %+v, want empty", got)
	}

	// No pixel buffer, so FreeBitmap only frees the C struct.
	want := Bitmap{Width: 3, Height: 2, Bytewidth: 12, BitsPixel: 32, BytesPerPixel: 4}
	bit := ToCBitmap(want)
	defer FreeBitmap(bit)
	if got := ToBitmap(bit); got != want {
		t.Errorf("ToBitmap(ToCBitmap) = %+v, want %+v", got, want)
	}
	tt.True(t, CBitmap(ToMMBitmapRef(bit)) == bit)
}

func TestCBitmapPixels(t *testing.T) {
	src := testRGBA(3, 2)
	goBit := ImgToBitmap(src)
	bit := ToCBitmap(goBit)
	assertSamePixels(t, src, ToRGBA(bit))
	assertSamePixels(t, src, ToImage(bit))
	runtime.KeepAlive(goBit)

	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	fromImg, fromBytes := ImgToCBitmap(src), ByteToCBitmap(buf.Bytes())
	for _, c := range []CBitmap{fromImg, fromBytes} {
		tt.Equal(t, 3, int(c.width))
		tt.Equal(t, 2, int(c.height))
		tt.Equal(t, 4, int(c.bytesPerPixel))
	}

	// ToCBitmap copies the pixels into C memory, so FreeBitmap is safe (it
	// used to abort freeing the Go buffer) and the copy outlives the source.
	assertSamePixels(t, src, ToImage(fromImg))
	assertSamePixels(t, src, ToImage(fromBytes))
	tt.True(t, unsafe.Pointer(bit.imageBuffer) != unsafe.Pointer(goBit.ImgBuf))
	FreeBitmapArr(bit, fromImg, fromBytes)
}

// A cropped image has fewer pixel bytes than its parent's stride implies;
// ToCBitmap used to copy Bytewidth*Height bytes out of that shorter buffer.
func TestCBitmapCropped(t *testing.T) {
	r := image.Rect(99, 1, 100, 2)
	crop := testRGBA(100, 2).SubImage(r).(*image.RGBA)

	fromImg, fromBit := ImgToCBitmap(crop), ToCBitmap(RGBAToBitmap(crop))
	defer FreeBitmapArr(fromImg, fromBit)
	for _, c := range []CBitmap{fromImg, fromBit} {
		got := ToRGBA(c)
		tt.Equal(t, r.Size(), got.Rect.Size())
		tt.Equal(t, crop.RGBAAt(99, 1), got.RGBAAt(0, 0))
	}
}

// A Bitmap whose buffer ends at the last pixel (image.RGBA layout, no final
// row padding) must not be read past its end; the C padding is zeroed.
func TestToCBitmapShortBuffer(t *testing.T) {
	const w, h, stride = 1, 2, 400
	pix := make([]uint8, stride+w*4) // 404 bytes, not stride*h = 800
	for i := range pix {
		pix[i] = uint8(i%251 + 1)
	}

	bit := ToCBitmap(Bitmap{ImgBuf: &pix[0], Width: w, Height: h,
		Bytewidth: stride, BitsPixel: 32, BytesPerPixel: 4})
	defer FreeBitmap(bit)

	got := unsafe.Slice((*uint8)(bit.imageBuffer), stride*h)
	tt.True(t, bytes.Equal(pix, got[:len(pix)]))
	tt.True(t, bytes.Equal(make([]uint8, stride*h-len(pix)), got[len(pix):]))
}

// Without BytesPerPixel the last row's pixel width is unknown, so every row is
// copied whole.
func TestToCBitmapNoBytesPerPixel(t *testing.T) {
	pix := []uint8{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	bit := ToCBitmap(Bitmap{ImgBuf: &pix[0], Width: 2, Height: 2, Bytewidth: 8})
	defer FreeBitmap(bit)

	tt.True(t, bytes.Equal(pix, unsafe.Slice((*uint8)(bit.imageBuffer), len(pix))))
}

// Bytes that do not decode used to reach ImgToBitmap as a nil image and panic.
func TestByteToCBitmapInvalid(t *testing.T) {
	bit := ByteToCBitmap([]byte("not an image"))
	defer FreeBitmap(bit) // nil-safe
	tt.True(t, bit == nil)
	tt.True(t, ByteToCBitmap(nil) == nil)
}

// Every CaptureScreen argument form either fails as a whole (nil, e.g. macOS
// without the Screen Recording permission) or returns the requested region.
func TestCaptureScreenArgs(t *testing.T) {
	requireScreen(t)
	savedID, savedNotPid := DisplayID, NotPid
	defer func() { DisplayID, NotPid = savedID, savedNotPid }()

	check := func(name string, args ...int) {
		t.Helper()
		bit := CaptureScreen(args...)
		defer FreeBitmap(bit) // nil-safe
		if bit == nil {
			return
		}
		if w, h := int(bit.width), int(bit.height); w < 4 || h < 4 {
			t.Errorf("%s: captured %dx%d, want at least 4x4", name, w, h)
		}
	}
	check("rect", 0, 0, 4, 4)
	check("rect + display", 0, 0, 4, 4, -1)
	check("rect + display + handle", 0, 0, 4, 4, -1, 1)
	NotPid = true
	check("NotPid", 0, 0, 4, 4)
	NotPid = false
	if runtime.GOOS == "darwin" {
		DisplayID = GetMainId()
		check("DisplayID", 0, 0, 4, 4)
		check("DisplayID full screen")
		DisplayID = -1
	}

	// CaptureGo reports a failed capture as an empty Bitmap.
	if got := CaptureGo(0, 0, 4, 4); got.Width != 0 && (got.Width < 4 || got.Height < 4) {
		t.Errorf("CaptureGo = %dx%d", got.Width, got.Height)
	}

	path := filepath.Join(t.TempDir(), "cap.png")
	if err := SaveCapture(path, 0, 0, 4, 4); err != nil {
		// a failed capture leaves no file behind
		_, statErr := os.Stat(path)
		tt.True(t, os.IsNotExist(statErr))
		return
	}
	img, _, err := DecodeImg(path)
	tt.Nil(t, err)
	tt.True(t, Width(img) >= 4 && Height(img) >= 4)
}

// Location applies the system scale only when Scale is set (or on Windows).
func TestLocationScale(t *testing.T) {
	requireScreen(t)
	if runtime.GOOS == "windows" {
		t.Skip("Windows always applies the system scale")
	}
	saved := Scale
	defer func() { Scale = saved }()

	Scale = false
	x, y := Location()
	Scale = true
	sx, sy := Location()
	Scale = false
	if x1, y1 := Location(); x1 != x || y1 != y {
		t.Skip("pointer moved during the test")
	}
	f := ScaleF()
	tt.Equal(t, Scaled0(x, f), sx)
	tt.Equal(t, Scaled0(y, f), sy)
}
