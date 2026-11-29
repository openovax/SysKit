package main

import (
	"bytes"
	"image/png"
	"testing"
)

// The icon is drawn, so it can be checked as a picture: the mark has to be
// visible against its plate, which was not true when both were dark.

func TestTheAppIconIsReadableAgainstItsPlate(t *testing.T) {
	data := mark(128, true, imageBlack)
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	// The plate is dark and the mark is not: a sample on the pulse differs
	// from a sample on the plate.
	plate := img.At(20, 20)
	markPixel := img.At(64, 64)
	pr, pg, pb, _ := plate.RGBA()
	mr, mg, mb, _ := markPixel.RGBA()
	plateLuma := int(pr>>8) + int(pg>>8) + int(pb>>8)
	markLuma := int(mr>>8) + int(mg>>8) + int(mb>>8)
	if abs(markLuma-plateLuma) < 120 {
		t.Errorf("the mark (%d) is too close to the plate (%d) to read", markLuma, plateLuma)
	}
}

func TestTheTrayIconIsATemplate(t *testing.T) {
	// A template icon is black where it draws and transparent elsewhere, so
	// that macOS and Windows tint it for their own menu bar.
	data := mark(32, false, imageBlack)
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	_, _, _, alpha := img.At(0, 0).RGBA()
	if alpha != 0 {
		t.Errorf("the corner has alpha %d, want transparent", alpha)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
