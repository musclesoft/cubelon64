package main

import (
	"math"
	"math/cmplx"
	"slices"
)

const (
	perceiveSteps = 6
	perceiveDense = 6
)

const (
	measureMotion = iota
	measureStuck
	measureRotation
	measureSteps
	measureDetail
	measureWaste
	measureEdges
	measureTone
	measureClumps
	measureSize
	measureScroll
	measureCount
)

var measureNames = [measureCount]string{"motion", "stuck", "rotation", "steps", "detail", "waste", "edges", "tone", "clumps", "size", "scroll"}

type perceiveMeasures [measureCount]float64

var (
	perceiveScales  = perceiveMeasures{0.193, 12.1, 0.0356, 0.157, 2.97, 0.0635, 0.201, 3.47, 0.00931, 0.22, 1}
	perceiveWeights = perceiveMeasures{0.036, 0.314, 0.08, 0.024, 0.024, 0.036, 0.198, 0.024, 0.064, 0.2, 2}
)

type perceiveSequence [perceiveSteps + 1][]int

func perceive(truth *bandStudy, pictures splitLevels, plan *ysplitPlan) perceiveMeasures {
	shown, ideal := sequenceOf(pictures), sequenceOf(idealLevels(truth))
	var result perceiveMeasures
	result[measureMotion] = motionError(shown, truth)
	result[measureStuck], result[measureClumps] = stuckShare(shown)
	result[measureRotation] = rotationError(shown)
	result[measureSteps], result[measureDetail] = stepErrors(shown, ideal)
	result[measureSize], _ = stuckSizes(shown, seamLines(plan))
	result[measureScroll] = relativeScroll(truth, plan)
	result[measureWaste] = wastedShades(shown, ideal)
	result[measureEdges] = gridEdges(shown, ideal)
	result[measureTone], _ = pictureScore(truth, pictures)
	return result
}

func idealLevels(truth *bandStudy) splitLevels {
	var result splitLevels
	for bank := range result {
		for frame := range result[bank] {
			picture := make([]int, imageSize*imageSize)
			for index := range picture {
				value := 8*(truth.phase[index]+frameDrift(frame)) + float64(bank)/2
				picture[index] = mod(int(math.Floor(value+0.5)), 8)
			}
			result[bank][frame] = picture
		}
	}
	return result
}

func sequenceOf(pictures splitLevels) perceiveSequence {
	var result perceiveSequence
	for step := 0; step < perceiveSteps; step++ {
		result[step] = pictures[step/3][step%3]
	}
	result[perceiveSteps] = make([]int, len(result[0]))
	for index, level := range result[0] {
		result[perceiveSteps][index] = (level + 1) % 8
	}
	return result
}

func (measures perceiveMeasures) score() float64 {
	total := 0.0
	for measure, value := range measures {
		total += perceiveWeights[measure] * value / perceiveScales[measure]
	}
	return total
}

func motionError(shown perceiveSequence, truth *bandStudy) float64 {
	const radius, side, worstAreas = 2, 16, 14
	const area = (2*radius + 1) * (2*radius + 1)
	var shownPhases, idealPhases [perceiveSteps + 1][]complex128
	for step := range shownPhases {
		shownPhases[step], idealPhases[step] = smoothPhases(shown[step], radius), idealSmoothPhases(truth, step, radius)
	}
	var errors []float64
	for top := 0; top < imageSize; top += side {
		for left := 0; left < imageSize; left += side {
			difference := 0.0
			for step := 0; step < perceiveSteps; step++ {
				for y := top; y < top+side; y++ {
					for x := left; x < left+side; x++ {
						index := y*imageSize + x
						change := shownPhases[step+1][index] - shownPhases[step][index] - idealPhases[step+1][index] + idealPhases[step][index]
						length := cmplx.Abs(change) / area
						difference += length * length
					}
				}
			}
			errors = append(errors, math.Sqrt(difference/float64(perceiveSteps*side*side)))
		}
	}
	slices.Sort(errors)
	worst := 0.0
	for _, value := range errors[len(errors)-worstAreas:] {
		worst += value
	}
	return worst / worstAreas
}

func idealSmoothPhases(truth *bandStudy, step, radius int) []complex128 {
	var units [imageSize * imageSize]complex128
	for index := range units {
		value := idealValue(truth, step/3%2, step%3, index)
		if step == perceiveSteps {
			value++
		}
		units[index] = cmplx.Rect(1, 2*math.Pi*value/8)
	}
	return boxSum(units[:], radius)
}

func smoothPhases(levels []int, radius int) []complex128 {
	var unit [8]complex128
	for level := range unit {
		unit[level] = cmplx.Rect(1, 2*math.Pi*float64(level)/8)
	}
	units := make([]complex128, len(levels))
	for index, level := range levels {
		units[index] = unit[level]
	}
	return boxSum(units, radius)
}

func boxSum(units []complex128, radius int) []complex128 {
	rows := make([]complex128, len(units))
	for index := range rows {
		x := index % imageSize
		for column := max(0, x-radius); column <= min(imageSize-1, x+radius); column++ {
			rows[index] += units[index-x+column]
		}
	}
	result := make([]complex128, len(units))
	for index := range result {
		x, y := index%imageSize, index/imageSize
		for row := max(0, y-radius); row <= min(imageSize-1, y+radius); row++ {
			result[index] += rows[row*imageSize+x]
		}
	}
	return result
}

func relativeScroll(truth *bandStudy, plan *ysplitPlan) float64 {
	search := newSplitSearch(truth.phase, truth.segment, 1, true)
	return scrollError(search, stateOf(plan.Layouts)) / scrollError(search, searchState{})
}

func seamLines(plan *ysplitPlan) [3][imageSize]bool {
	var result [3][imageSize]bool
	for frame := range plan.Layouts {
		rows := plan.displayMap(frame)
		for line, row := range separateUpperCopies(rows) {
			result[frame][line] = row >= imageSize
		}
	}
	return result
}

func stuckSizes(shown perceiveSequence, seams [3][imageSize]bool) (float64, int) {
	const smallest, seamFactor = 3, 2
	found := stuckSides(shown)
	var blocks [layoutCells]float64
	largest := 0
	for index, stuck := range found {
		if stuck.side < smallest {
			continue
		}
		largest = max(largest, stuck.side)
		penalty := float64((stuck.side - smallest + 1) * (stuck.side - smallest + 1))
		for line := index/imageSize - stuck.side + 1; line <= index/imageSize; line++ {
			if seams[stuck.step%3][line] {
				penalty *= seamFactor
				break
			}
		}
		cell := index/imageSize/8*bandCells + index%imageSize/8
		blocks[cell] = max(blocks[cell], penalty)
	}
	total := 0.0
	for _, penalty := range blocks {
		total += penalty
	}
	return total / layoutCells, largest
}

type stuckSide struct {
	side, step int
}

func stuckSides(sequence perceiveSequence) []stuckSide {
	const run = 4
	var squares [perceiveSteps][]int
	for step := range squares {
		picture, sides := sequence[step], make([]int, imageSize*imageSize)
		for index, level := range picture {
			sides[index] = 1
			if x, y := index%imageSize, index/imageSize; x > 0 && y > 0 && picture[index-1] == level && picture[index-imageSize] == level && picture[index-imageSize-1] == level {
				sides[index] = 1 + min(sides[index-1], sides[index-imageSize], sides[index-imageSize-1])
			}
		}
		squares[step] = sides
	}
	result := make([]stuckSide, imageSize*imageSize)
	for index := range result {
		for start := 0; start < perceiveSteps; start++ {
			level, side := sequence[start][index], imageSize
			for step := start; step < start+run && side > result[index].side; step++ {
				if (sequence[step%perceiveSteps][index]+step/perceiveSteps)%8 != level {
					side = 0
					break
				}
				side = min(side, squares[step%perceiveSteps][index])
			}
			if side > result[index].side {
				result[index] = stuckSide{side, start}
			}
		}
	}
	return result
}

func stuckShare(shown perceiveSequence) (float64, float64) {
	stuck := stuckPixels(shown)
	var blocks [layoutCells]int
	count := 0
	for index := range stuck {
		if stuck[index] {
			blocks[index/imageSize/8*bandCells+index%imageSize/8]++
			count++
		}
	}
	clumps := 0.0
	for _, pixels := range blocks {
		clumps += math.Pow(float64(pixels)/64, 4)
	}
	return 100 * float64(count) / float64(len(stuck)), clumps / layoutCells
}

func stuckPixels(sequence perceiveSequence) []bool {
	const run = 4
	result := make([]bool, imageSize*imageSize)
	for y := 0; y < imageSize-1; y++ {
		for x := 0; x < imageSize-1; x++ {
			corner := y*imageSize + x
			corners := [4]int{corner, corner + 1, corner + imageSize, corner + imageSize + 1}
			length, previous := 0, -1
			for step := 0; step < 2*perceiveSteps; step++ {
				picture := sequence[step%perceiveSteps]
				level := (picture[corner] + step/perceiveSteps) % 8
				for _, other := range corners {
					if picture[other] != picture[corner] {
						level = -1
					}
				}
				length++
				if level != previous {
					length = 1
				}
				previous = level
				if level >= 0 && length >= run {
					for _, other := range corners {
						result[other] = true
					}
				}
			}
		}
	}
	return result
}

func rotationError(shown perceiveSequence) float64 {
	const frames = perceiveSteps / 2
	total := 0.0
	for frame := 0; frame < frames; frame++ {
		for index, level := range shown[frame] {
			other := shown[frames+frame][index]
			for _, change := range [2]int{mod(other-level+4, 8) - 4, mod(level+1-other+4, 8) - 4} {
				if change < 0 {
					total += float64(change * change)
				}
				if change > 1 {
					total += float64((change - 1) * (change - 1))
				}
			}
		}
	}
	return total / float64(perceiveSteps*frames*imageSize*imageSize)
}

func ringDistance(first, second int) int {
	distance := mod(first-second, 8)
	return min(distance, 8-distance)
}

func stepErrors(shown, ideal perceiveSequence) (float64, float64) {
	jumps, missing, dense := 0.0, 0.0, 0
	for step := 0; step < perceiveSteps; step++ {
		for cell := 0; cell < layoutCells; cell++ {
			shownCounts, idealCounts := blockLevels(shown[step], cell), blockLevels(ideal[step], cell)
			needed, lost := 0, 0
			for level := range idealCounts {
				if idealCounts[level] > 0 {
					needed++
					if shownCounts[level] == 0 {
						lost++
					}
				}
			}
			if needed >= perceiveDense {
				missing += float64(lost)
				dense++
				continue
			}
			jumps += float64(max(0, blockJumps(shown[step], cell)-blockJumps(ideal[step], cell)))
		}
	}
	return jumps / float64(perceiveSteps*layoutCells), missing / float64(max(1, dense))
}

func blockLevels(picture []int, cell int) [8]int {
	var result [8]int
	left, top := cell%bandCells*8, cell/bandCells*8
	for y := top; y < top+8; y++ {
		for _, level := range picture[y*imageSize+left : y*imageSize+left+8] {
			result[level]++
		}
	}
	return result
}

func blockJumps(picture []int, cell int) int {
	result := 0
	left, top := cell%bandCells*8, cell/bandCells*8
	for y := top; y < top+8; y++ {
		for x := left; x < left+8; x++ {
			index := y*imageSize + x
			if x < left+7 {
				result += max(0, ringDistance(picture[index], picture[index+1])-1)
			}
			if y < top+7 {
				result += max(0, ringDistance(picture[index], picture[index+imageSize])-1)
			}
		}
	}
	return result
}

func wastedShades(shown, ideal perceiveSequence) float64 {
	total := 0
	for step := 0; step < perceiveSteps; step++ {
		for cell := 0; cell < layoutCells; cell++ {
			total += max(0, equalTones(blockLevels(shown[step], cell))-equalTones(blockLevels(ideal[step], cell)))
		}
	}
	return float64(total) / float64(perceiveSteps*layoutCells)
}

func equalTones(counts [8]int) int {
	const present = 4
	result := 0
	for first := 0; first < 8; first++ {
		for second := first + 2; second < 8; second += 2 {
			if counts[first] >= present && counts[second] >= present {
				result++
			}
		}
	}
	return result
}

func gridEdges(shown, ideal perceiveSequence) float64 {
	total, count := 0, 0
	for step := 0; step < perceiveSteps; step++ {
		for line := 8; line < imageSize; line += 8 {
			for start := 0; start < imageSize; start += 4 {
				var across, down [2]int
				for offset := start; offset < start+4; offset++ {
					for number, picture := range [][]int{shown[step], ideal[step]} {
						across[number] += ringDistance(picture[line*imageSize+offset], picture[(line-1)*imageSize+offset])
						down[number] += ringDistance(picture[offset*imageSize+line], picture[offset*imageSize+line-1])
					}
				}
				total += max(0, across[0]-across[1]-1) + max(0, down[0]-down[1]-1)
				count += 2
			}
		}
	}
	return float64(total) / float64(count)
}
