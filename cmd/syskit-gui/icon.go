package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
)

// The app's icons, drawn rather than shipped as files: a gear-and-pulse mark
// in the app's own geometry, so that the icon and the window agree and a
// build does not need a binary asset checked in.
//
// Two shapes are produced from one drawing:
//
//	icon.png      the app icon, on a rounded plate (packaged by mygo build)
//	tray.png      a template icon for the menu bar, black on transparent,
//	              which macOS and Windows tint themselves

// imageBlack is the ink of a template icon, which the system recolors.
var imageBlack = color.NRGBA{0, 0, 0, 0xFF}

// mark draws the icon at size pixels: a rounded square plate with a pulse
// line through it, which is what the tool does — it shows a machine's pulse.
func mark(size int, plate bool, ink color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size)

	if plate {
		// A plate with the corner radius a macOS app icon has.
		drawRoundedRect(img, 0.06*s, 0.06*s, 0.88*s, 0.88*s, 0.20*s, color.NRGBA{0x1C, 0x1C, 0x1E, 0xFF})
	} else {
		ink = color.NRGBA{0, 0, 0, 0xFF}
	}

	// The pulse, drawn thick enough to read at 16px. On the plate it is
	// light against the dark face; as a template it is the ink the system
	// tints.
	lineWidth := 0.09 * s
	if plate {
		ink = color.NRGBA{0x4E, 0xD1, 0x8C, 0xFF}
	} else {
		lineWidth = 0.11 * s
	}
	points := [][2]float64{
		{0.18, 0.52}, {0.34, 0.52}, {0.42, 0.30}, {0.54, 0.74}, {0.62, 0.52}, {0.82, 0.52},
	}
	for i := 0; i < len(points)-1; i++ {
		drawThickLine(img, points[i][0]*s, points[i][1]*s, points[i+1][0]*s, points[i+1][1]*s, lineWidth, ink)
	}
	return encodePNG(img)
}

// drawRoundedRect fills a rounded rectangle.
func drawRoundedRect(img *image.NRGBA, x, y, w, h, r float64, c color.NRGBA) {
	for py := int(y); py < int(y+h); py++ {
		for px := int(x); px < int(x+w); px++ {
			if insideRoundedRect(float64(px)+0.5, float64(py)+0.5, x, y, w, h, r) {
				img.SetNRGBA(px, py, c)
			}
		}
	}
}

// insideRoundedRect reports whether a point is inside a rounded rectangle.
func insideRoundedRect(px, py, x, y, w, h, r float64) bool {
	if px < x || px >= x+w || py < y || py >= y+h {
		return false
	}
	// The four corners are the only place the radius matters.
	cx, cy := px, py
	switch {
	case px < x+r && py < y+r:
		cx, cy = x+r, y+r
	case px >= x+w-r && py < y+r:
		cx, cy = x+w-r, y+r
	case px < x+r && py >= y+h-r:
		cx, cy = x+r, y+h-r
	case px >= x+w-r && py >= y+h-r:
		cx, cy = x+w-r, y+h-r
	default:
		return true
	}
	dx, dy := px-cx, py-cy
	return dx*dx+dy*dy <= r*r
}

// drawThickLine fills a line with round caps, by distance to its segment.
func drawThickLine(img *image.NRGBA, x0, y0, x1, y1, width float64, c color.NRGBA) {
	half := width / 2
	minX := int(minFloat(x0, x1) - half - 1)
	maxX := int(maxFloat(x0, x1) + half + 1)
	minY := int(minFloat(y0, y1) - half - 1)
	maxY := int(maxFloat(y0, y1) + half + 1)

	bounds := img.Bounds()
	for py := maxInt(minY, bounds.Min.Y); py < minInt(maxY, bounds.Max.Y); py++ {
		for px := maxInt(minX, bounds.Min.X); px < minInt(maxX, bounds.Max.X); px++ {
			if distanceToSegment(float64(px)+0.5, float64(py)+0.5, x0, y0, x1, y1) <= half {
				img.SetNRGBA(px, py, c)
			}
		}
	}
}

func distanceToSegment(px, py, x0, y0, x1, y1 float64) float64 {
	dx, dy := x1-x0, y1-y0
	if dx == 0 && dy == 0 {
		return hypot(px-x0, py-y0)
	}
	t := ((px-x0)*dx + (py-y0)*dy) / (dx*dx + dy*dy)
	t = maxFloat(0, minFloat(1, t))
	return hypot(px-(x0+t*dx), py-(y0+t*dy))
}

func hypot(a, b float64) float64 {
	return sqrt(a*a + b*b)
}

func sqrt(v float64) float64 {
	if v <= 0 {
		return 0
	}
	// Newton's method is enough here and keeps the drawing free of imports
	// that the rest of the app does not need.
	x := v
	for i := 0; i < 20; i++ {
		x = (x + v/x) / 2
	}
	return x
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func encodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic("icon: " + err.Error())
	}
	return buf.Bytes()
}
