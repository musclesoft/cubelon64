package main

import (
	"fmt"
	"math"
	"strings"
)

const (
	cubeDataPath      = "../c64port/src/cube_data.inc"
	cubeHalfLoop      = 55
	cubeLastLoopState = 165
	cubeLoopStates    = 2 * cubeHalfLoop
	cubeRecordUnits   = 8
	cubeStoredFrames  = cubeLoopStates
	cubeValues        = 2 * cubeVertices
	cubeVertices      = 8
)

// The corners of the cube on the screen for one state: the 8 vertices, numbered x + 2y + 4z for
// the body corner at (-1 or +1) on each axis, as x and y in 1/8 pixel, which is a quarter of a
// subpixel of the 48x48 grid. The hidden vertices stay in, so the table moves smoothly.
type cubeRecord [cubeVertices][2]byte

func (camera cubeCamera) vertexRecord(rotation cubeMatrix) cubeRecord {
	var record cubeRecord
	for i := range record {
		vertex := cubeVector{-1, -1, -1}
		for axis := 0; axis < cubeAxes; axis++ {
			if i>>axis&1 == 1 {
				vertex[axis] = 1
			}
		}
		point := camera.project(rotation, vertex)
		for k := range point {
			record[i][k] = byte(math.Max(0, math.Min(255, math.Round(point[k]*cubeRecordUnits))))
		}
	}
	return record
}

// One record per 50 Hz frame, each straight from the rotation at that frame's time: a ZX state
// lasts two frames
func cubeStoredRecords(fit cubeFit) *[cubeStoredFrames]cubeRecord {
	var stored [cubeStoredFrames]cubeRecord
	for frame := range stored {
		stored[frame] = fit.Camera.vertexRecord(fit.Motion.rotationAt(float64(frame) / 2))
	}
	return &stored
}

func turnedLevels(levels cubeLevels) cubeLevels {
	var turned cubeLevels
	for y := range levels {
		for x := range levels[y] {
			turned[morphTileSize-1-y][morphTileSize-1-x] = levels[y][x]
		}
	}
	return turned
}

// What the C64 shows in a frame of the animation's loop of 220 frames: the first half is drawn
// from the records, the second half is the first turned by 180 degrees
func cubeFrameLevels(stored *[cubeStoredFrames]cubeRecord, frame int) cubeLevels {
	inLoop := frame % (2 * cubeLoopStates)
	if inLoop < cubeLoopStates {
		return stored[inLoop].levels(cubePatternOffset(inLoop))
	}
	return turnedLevels(stored[inLoop-cubeLoopStates].levels(cubePatternOffset(inLoop)))
}

func cubeFaceVertices(axis int, sign float64) [4]int {
	var vertices [4]int
	first, second := (axis+1)%cubeAxes, (axis+2)%cubeAxes
	for i, corner := range [4][2]int{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		var bits [cubeAxes]int
		if sign > 0 {
			bits[axis] = 1
		}
		if corner[0] > 0 {
			bits[first] = 1
		}
		if corner[1] > 0 {
			bits[second] = 1
		}
		vertices[i] = bits[0] | bits[1]<<1 | bits[2]<<2
	}
	return vertices
}

func (record cubeRecord) faceCorners(axis int, sign float64) [4][2]float64 {
	var corners [4][2]float64
	for i, vertex := range cubeFaceVertices(axis, sign) {
		corners[i] = [2]float64{float64(record[vertex][0]) / cubeRecordUnits, float64(record[vertex][1]) / cubeRecordUnits}
	}
	return corners
}

// A perspective camera sees a face exactly when its corners run counterclockwise on the screen
// (clockwise for the faces at -1 of an axis, whose corners are listed from the other side), in
// the screen's y-down coordinates
func cubeFaceSeen(corners [4][2]float64, sign float64) bool {
	area := 0.0
	for i := range corners {
		next := corners[(i+1)%len(corners)]
		area += corners[i][0]*next[1] - next[0]*corners[i][1]
	}
	return area*sign > 0
}

func (record cubeRecord) seenFaces() int {
	mask := 0
	for axis := 0; axis < cubeAxes; axis++ {
		for index, sign := range [2]float64{-1, 1} {
			if cubeFaceSeen(record.faceCorners(axis, sign), sign) {
				mask |= 1 << (2*axis + index)
			}
		}
	}
	return mask
}

func (camera cubeCamera) seenFaces(rotation cubeMatrix) int {
	mask := 0
	for axis := 0; axis < cubeAxes; axis++ {
		for index, sign := range [2]float64{-1, 1} {
			var normal cubeVector
			normal[axis] = sign
			if applyCube(rotation, normal)[2] > camera.Perspective {
				mask |= 1 << (2*axis + index)
			}
		}
	}
	return mask
}

// What the C64 draws from a record: the same one-pass render as the model, with the faces
// found from the record's own corners
func (record cubeRecord) levels(patternOffset int) cubeLevels {
	var counts cubeCounts
	for axis := 0; axis < cubeAxes; axis++ {
		for _, sign := range [2]float64{-1, 1} {
			corners := record.faceCorners(axis, sign)
			if !cubeFaceSeen(corners, sign) {
				continue
			}
			spans := cubeFaceSpans(corners)
			counts.addFace(&spans, cubeShadeOfAxis[axis], patternOffset)
		}
	}
	var levels cubeLevels
	for y := range levels {
		for x := range levels[y] {
			levels[y][x] = morphCoverageLevel(counts[y][x])
		}
	}
	return levels
}

// Draws every ZX state of the scene from the stored records alone, the second half and the
// repeat included, and counts what the validator counts
func validateCubeRecords(fit cubeFit, stored *[cubeStoredFrames]cubeRecord) {
	ranges := [][2]int{{0, cubeHalfLoop - 1}, {cubeHalfLoop, cubeLoopStates - 1}, {cubeLoopStates, cubeLastLoopState}}
	for _, states := range ranges {
		total, worst, worstState := 0.0, 0.0, 0
		for state := states[0]; state <= states[1]; state++ {
			screen, err := loadReferenceScreen(cubeFirstFrame + cubeFrameStep*state)
			if err != nil {
				fmt.Printf("No ZX reference for state %d: %v\n", state, err)
				return
			}
			target := screen.tile(cubeBlockOrigin, cubeBlockOrigin)
			levels := cubeFrameLevels(stored, cubeFrameStep*state)
			weight := cubeValidatorMismatches(&levels, &target)
			total += weight
			if weight > worst {
				worst, worstState = weight, state
			}
		}
		fmt.Printf("Vertex table, ZX states %3d-%3d: validator total %.1f, worst block %.1f (state %d)\n", states[0], states[1], total, worst, worstState)
	}
	differing := 0
	for frame := range stored {
		if stored[frame].seenFaces() != fit.Camera.seenFaces(fit.Motion.rotationAt(float64(frame)/2)) {
			differing++
		}
	}
	fmt.Printf("Faces seen by the corners' winding differ from the model's in %d of %d frames\n", differing, cubeStoredFrames)
}

func cubeFlatRecord(record cubeRecord) [cubeValues]int {
	var flat [cubeValues]int
	for i, vertex := range record {
		flat[2*i] = int(vertex[0])
		flat[2*i+1] = int(vertex[1])
	}
	return flat
}

func cubeFirstDifferences(stored *[cubeStoredFrames]cubeRecord) [cubeStoredFrames - 1][cubeValues]int {
	var differences [cubeStoredFrames - 1][cubeValues]int
	for frame := range differences {
		current, next := cubeFlatRecord(stored[frame]), cubeFlatRecord(stored[frame+1])
		for i := range current {
			differences[frame][i] = next[i] - current[i]
		}
	}
	return differences
}

func writeCubeData(stored *[cubeStoredFrames]cubeRecord) {
	differences := cubeFirstDifferences(stored)
	var out strings.Builder
	out.WriteString("; Generated by proto (go run -C proto . cube), do not edit\n")
	out.WriteString("; The corners of the cube on the screen for the first half of the animation, frames 0-109 (50 Hz\n")
	out.WriteString("; from ZX frame 2829): per frame the 8 vertices as x, y in 1/8 pixel of the 24x24 tile, vertex\n")
	out.WriteString("; number x + 2y + 4z for the body corner at -1 or +1 on each axis, each straight from the\n")
	out.WriteString("; rotation at that frame's time. The second half of the animation is the\n")
	out.WriteString("; image of the first, turned by 180 degrees. A face is seen when its corners run\n")
	out.WriteString("; counterclockwise on the screen (clockwise for the faces at -1)\n")
	out.WriteString(";\n")
	out.WriteString("; The frames are stored as frame 0, the difference to frame 1, and then for every further frame the\n")
	out.WriteString("; change of the difference (always -2 to 2, stored plus 2) as one nibble per value, the first\n")
	out.WriteString("; value of a pair in the low nibble\n\n")
	out.WriteString(".segment \"CUBEDATA\"\n\n")
	out.WriteString(".export cube_start_state\n.export cube_start_difference\n.export cube_changes\n")
	writeCubeBytes(&out, "cube_start_state", "frame 0", func(i int) int { return cubeFlatRecord(stored[0])[i] })
	writeCubeBytes(&out, "cube_start_difference", "frame 1 minus frame 0", func(i int) int { return differences[0][i] & 255 })
	out.WriteString("cube_changes:\n")
	for frame := 0; frame+1 < len(differences); frame++ {
		fmt.Fprintf(&out, "    ; frame %d\n    .byte ", frame+2)
		for pair := 0; pair < cubeValues/2; pair++ {
			if pair > 0 {
				out.WriteString(", ")
			}
			low := differences[frame+1][2*pair] - differences[frame][2*pair]
			high := differences[frame+1][2*pair+1] - differences[frame][2*pair+1]
			if low < -2 || low > 2 || high < -2 || high > 2 {
				fmt.Printf("Warning: second difference out of range at frame %d, %s not written\n", frame+2, cubeDataPath)
				return
			}
			fmt.Fprintf(&out, "%d", low+2|(high+2)<<4)
		}
		out.WriteString("\n")
	}
	out.WriteString("    ; the step to the last frame reads one more row, which changes nothing\n    .byte ")
	for pair := 0; pair < cubeValues/2; pair++ {
		if pair > 0 {
			out.WriteString(", ")
		}
		out.WriteString("34")
	}
	out.WriteString("\n")
	if err := writeTextFile(cubeDataPath, out.String()); err != nil {
		fmt.Printf("Warning: failed to write %s: %v\n", cubeDataPath, err)
		return
	}
	fmt.Printf("Exported %s (%d frames of %d vertices, %d bytes)\n", cubeDataPath, cubeStoredFrames, cubeVertices, 2*cubeValues+(cubeStoredFrames-1)*cubeValues/2)
}

func writeCubeBytes(out *strings.Builder, label string, comment string, value func(int) int) {
	fmt.Fprintf(out, "%s:\n    ; %s\n    .byte ", label, comment)
	for i := 0; i < cubeValues; i++ {
		if i > 0 {
			out.WriteString(", ")
		}
		fmt.Fprintf(out, "%d", value(i))
	}
	out.WriteString("\n")
}
