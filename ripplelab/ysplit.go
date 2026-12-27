package main

import (
	"fmt"
	"math"
	"slices"
)

const (
	cellCount = layoutCells
	quadSize  = imageSize / 2
)

type ysplitCut struct {
	D   int `json:"d"`
	Row int `json:"row"`
}

type ysplitLayout struct {
	Cuts []ysplitCut `json:"cuts"`
	P    int         `json:"p"`
}

type ysplitPlan struct {
	Layouts []ysplitLayout `json:"layouts"`
	Phase   []float64      `json:"phase"`
	Second  bool           `json:"second"`
	Segment int            `json:"segment"`
}

func (plan *ysplitPlan) displayMap(frame int) []int {
	layout := plan.Layouts[frame]
	result := make([]int, imageSize)
	for line := range result {
		result[line] = -1
	}
	line, from := layout.P, 0
	for cut := 0; cut <= len(layout.Cuts); cut++ {
		to, extra := imageSize, 0
		if cut < len(layout.Cuts) {
			to, extra = layout.Cuts[cut].Row*8, layout.Cuts[cut].D
		}
		for row := from; row < to+extra; row++ {
			if line >= 0 && line < imageSize {
				result[line] = row
			}
			line++
		}
		from = to
	}
	return result
}

const borrowMargin = 0.1

type splitLevels [2][3][]int

func splitPictures(truth *bandStudy, plan *ysplitPlan) splitLevels {
	return bestFit(truth, plan).pictures
}

func bestFit(truth *bandStudy, plan *ysplitPlan) tallFit {
	own := fitTall(truth, plan, nil)
	if !plan.Second || !plan.hasCuts() {
		return own
	}
	seamless := &ysplitPlan{Layouts: make([]ysplitLayout, len(plan.Layouts)), Phase: truth.phase, Segment: truth.segment}
	colours := fitTall(truth, seamless, nil).colours
	borrowed := fitTall(truth, plan, &colours)
	if splitScore(truth, borrowed.pictures, plan) < splitScore(truth, own.pictures, plan)-borrowMargin {
		return borrowed
	}
	return own
}

func (plan *ysplitPlan) hasCuts() bool {
	for _, layout := range plan.Layouts {
		if len(layout.Cuts) > 0 {
			return true
		}
	}
	return false
}

func turnedTarget(phase, source []float64, maps [][]int) []float64 {
	var lines, count [imageSize]int
	var drift [imageSize]float64
	for frame, rows := range maps {
		for line, row := range rows {
			if row >= imageSize {
				continue
			}
			for _, appearance := range [][2]int{{row, line}, {imageSize - 1 - row, imageSize - 1 - line}} {
				lines[appearance[0]] += appearance[1]
				count[appearance[0]]++
				drift[appearance[0]] += frameDrift(frame)
			}
		}
	}
	result := append([]float64(nil), phase...)
	for row := range count {
		if count[row] > 0 {
			sampleLine(result[row*imageSize:(row+1)*imageSize], source, lines[row], drift[row], count[row])
		}
	}
	return result
}

func (study *bandStudy) requireFolded(underlay *spriteUnderlay) {
	last := imageSize*imageSize - 1
	for bank := 0; bank < 2; bank++ {
		for index := range study.bits[bank][:imageSize*imageSize] {
			x, row := index%imageSize, index/imageSize/8
			mirrored := index - x + imageSize - 1 - x
			if study.folded() && study.bits[bank][index] != study.bits[bank][last-index] {
				panic(fmt.Sprintf("segment %d: bitmap is not half-turn symmetric at %d", study.segment, index))
			}
			if study.leftRightFolded() && x >= study.keptColumns(row)*8 && row < study.keptRows() && study.bits[bank][index] != study.bits[bank][mirrored] {
				panic(fmt.Sprintf("segment %d: bitmap is not mirrored at %d", study.segment, index))
			}
		}
		for cell := range study.fore[bank] {
			if study.folded() && (study.fore[bank][cell] != study.fore[bank][cellCount-1-cell] || study.back[bank][cell] != study.back[bank][cellCount-1-cell]) {
				panic(fmt.Sprintf("segment %d: cell colours are not half-turn symmetric at %d", study.segment, cell))
			}
		}
	}
}

func (study *bandStudy) keptRows() int {
	if study.folded() {
		return bandCells / 2
	}
	return bandCells
}

func separateUpperCopies(rows []int) []int {
	result := append([]int(nil), rows...)
	for line, row := range rows {
		if row >= 0 && slices.Contains(rows[line+1:], row) {
			result[line] = row + imageSize
		}
	}
	return result
}

func averagePosition(phase, source []float64, maps [][]int) []float64 {
	lines := make([]int, len(phase)/imageSize)
	drift := make([]float64, len(phase)/imageSize)
	count := make([]int, len(phase)/imageSize)
	for frame, rows := range maps {
		for line, row := range rows {
			lines[row] += line
			if row < imageSize {
				drift[row] += frameDrift(frame)
			}
			count[row]++
		}
	}
	result := append([]float64(nil), phase...)
	for row := range count {
		if count[row] > 0 {
			sampleLine(result[row*imageSize:(row+1)*imageSize], source, lines[row], drift[row], count[row])
		}
	}
	return result
}

func pictureDifference(truth *bandStudy, pictures splitLevels, bank, frame, rotation int) ([]float64, []float64) {
	shown := make([]float64, imageSize*imageSize)
	wanted := make([]float64, imageSize*imageSize)
	for index := range shown {
		shown[index] = tone(float64(mod(pictures[bank][frame][index]+rotation, 8)) / 8)
		wanted[index] = tone(truth.phase[index] + float64(bank)/16 + frameDrift(frame) + float64(rotation)/8)
	}
	return shown, wanted
}

func pictureScore(truth *bandStudy, pictures splitLevels) (float64, float64) {
	blurred, pixel := 0.0, 0.0
	for bank := 0; bank < 2; bank++ {
		for frame := 0; frame < 3; frame++ {
			for rotation := 0; rotation < 8; rotation++ {
				shown, wanted := pictureDifference(truth, pictures, bank, frame, rotation)
				blurred += meanDifference(shown, wanted, 1)
				pixel += meanDifference(shown, wanted, 0)
			}
		}
	}
	return 100 * blurred / 48, 100 * pixel / 48
}

func frameScores(truth *bandStudy, pictures splitLevels) [3]float64 {
	var result [3]float64
	for bank := 0; bank < 2; bank++ {
		for frame := 0; frame < 3; frame++ {
			for rotation := 0; rotation < 8; rotation++ {
				shown, wanted := pictureDifference(truth, pictures, bank, frame, rotation)
				result[frame] += 100 * meanDifference(shown, wanted, 1) / 16
			}
		}
	}
	return result
}

func glaringPixels(truth *bandStudy, pictures splitLevels) int {
	count := 0
	for bank := 0; bank < 2; bank++ {
		for frame := 0; frame < 3; frame++ {
			for index, level := range pictures[bank][frame] {
				value := 8*(truth.phase[index]+frameDrift(frame)) + float64(bank)/2
				if math.Abs(truth.circle(value-float64(level))) >= 2 {
					count++
				}
			}
		}
	}
	return count
}
