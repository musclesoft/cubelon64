package main

import "math"

const (
	aspect       = 0.974
	centre       = 95.5
	imageSize    = 192
	quarterSize  = 96
	segmentCount = 4
)

func classAt(segment int, dx, y float64) int {
	radius := math.Hypot(dx, y)
	theta := math.Atan2(y, dx) * 180 / math.Pi
	switch segment {
	case 1:
		return (classOf(triangle(radius/60.13)) + classOf(triangle(theta/45))) & 255
	case 2:
		return (classOf(triangle(radius/34.45)) + classOf(triangle((theta+54)/36))) & 255
	case 3:
		return (classOf(triangle(radius/68.89+theta/45)) + classOf(triangle(theta/45))) & 255
	}
	warp := warpScale(radius)
	return (classOf(triangle(warp*dx)) + classOf(triangle(warp*y))) & 255
}

func warpScale(radius float64) float64 {
	clamped := math.Max(radius, 0.3)
	return warpRadius(clamped) / clamped
}

func warpRadius(radius float64) float64 {
	return 1.1336*math.Asinh(radius/16.486) - 0.00095693*radius - 0.0000067074*radius*radius
}

func triangle(u float64) float64 {
	folded := math.Mod(math.Mod(u, 2)+2, 2)
	if folded <= 1 {
		return folded
	}
	return 2 - folded
}

func classOf(u float64) int {
	return int(math.Floor(256 * u))
}

func pixelPlane(x, row int) (float64, float64) {
	return aspect * (float64(x) - centre), aspect * (float64(row) - centre)
}

type cellField struct {
	classes []uint8
	size    int
}

func newCellField(segment int) *cellField {
	field := &cellField{classes: make([]uint8, imageSize*imageSize), size: imageSize}
	for row := 0; row < imageSize; row++ {
		for x := 0; x < imageSize; x++ {
			dx, y := pixelPlane(x, row)
			field.classes[row*imageSize+x] = uint8(classAt(segment, dx, y))
		}
	}
	return field
}
