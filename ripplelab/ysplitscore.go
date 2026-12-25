package main

import (
	"math"
	"slices"
)

const (
	flatMajority = 0.75
	flatSize     = 4
	scoreFlicker = 0.5
	worstBlocks  = layoutCells / 20
)

func splitScore(truth *bandStudy, pictures splitLevels, plan *ysplitPlan) float64 {
	blurred, _ := pictureScore(truth, pictures)
	blockError, blockFlicker := worstBlockScores(truth, pictures, plan)
	weight := float64(studySetting("RIPPLE_YSPLIT_LOCAL", 25)) / 100
	return blurred + scoreFlicker*flickerScore(truth, pictures) + float64(glaringPixels(truth, pictures))/100 +
		float64(studySetting("RIPPLE_YSPLIT_FLAT", 50))/100*flatShare(truth, pictures) + weight*(blockError+blockFlicker)
}

func flatShare(truth *bandStudy, pictures splitLevels) float64 {
	total := 0
	for bank := range pictures {
		for frame, picture := range pictures[bank] {
			for _, size := range flatBlocks(truth, picture, bank, frame) {
				total += size * size
			}
		}
	}
	return float64(total) / float64(6*imageSize*imageSize)
}

func flatBlocks(truth *bandStudy, picture []int, bank, frame int) []int {
	ideal := make([]int, len(picture))
	for index := range ideal {
		value := 8*(truth.phase[index]+frameDrift(frame)) + float64(bank)/2
		ideal[index] = mod(int(math.Floor(value+truth.threshold[index/imageSize%8*8+index%8])), 8)
	}
	flat := make([]bool, len(picture))
	for top := 0; top+flatSize <= imageSize; top++ {
		for left := 0; left+flatSize <= imageSize; left++ {
			if uniform(picture, left, top) && mixed(ideal, left, top) {
				for y := top; y < top+flatSize; y++ {
					for x := left; x < left+flatSize; x++ {
						flat[y*imageSize+x] = true
					}
				}
			}
		}
	}
	var sizes []int
	for start := range flat {
		if !flat[start] {
			continue
		}
		flat[start] = false
		pending, size := []int{start}, 0
		for len(pending) > 0 {
			index := pending[len(pending)-1]
			pending, size = pending[:len(pending)-1], size+1
			x := index % imageSize
			for _, next := range []int{index - imageSize, index + imageSize, index - 1, index + 1} {
				beside := next == index-1 && x == 0 || next == index+1 && x == imageSize-1
				if !beside && next >= 0 && next < len(flat) && flat[next] && picture[next] == picture[index] {
					flat[next] = false
					pending = append(pending, next)
				}
			}
		}
		sizes = append(sizes, size)
	}
	return sizes
}

func uniform(levels []int, left, top int) bool {
	for y := top; y < top+flatSize; y++ {
		for x := left; x < left+flatSize; x++ {
			if levels[y*imageSize+x] != levels[top*imageSize+left] {
				return false
			}
		}
	}
	return true
}

func mixed(levels []int, left, top int) bool {
	var counts [8]int
	for y := top; y < top+flatSize; y++ {
		for x := left; x < left+flatSize; x++ {
			counts[levels[y*imageSize+x]]++
		}
	}
	return float64(slices.Max(counts[:])) <= flatMajority*flatSize*flatSize
}

func worstBlockScores(truth *bandStudy, pictures splitLevels, plan *ysplitPlan) (float64, float64) {
	const cycle = 48
	var shown, wanted [cycle][]float64
	for step := range shown {
		picture, ideal := pictureDifference(truth, pictures, step/3%2, step%3, step/6%8)
		shown[step], wanted[step] = boxBlur(picture), boxBlur(ideal)
	}
	rows := screenRows(plan)
	blockError, blockFlicker := make([]float64, layoutCells), make([]float64, layoutCells)
	samples := make([]int, layoutCells)
	for step := range shown {
		next := (step + 1) % cycle
		for index := range shown[step] {
			block := cellOf(rows[step%3][index/imageSize]%imageSize*imageSize + index%imageSize)
			samples[block]++
			blockError[block] += math.Abs(shown[step][index] - wanted[step][index])
			blockFlicker[block] += math.Abs(shown[next][index] - shown[step][index] - wanted[next][index] + wanted[step][index])
		}
	}
	return worstMean(blockError, samples), worstMean(blockFlicker, samples)
}

func screenRows(plan *ysplitPlan) [3][]int {
	var result [3][]int
	for frame := range result {
		if plan != nil {
			result[frame] = plan.displayMap(frame)
			continue
		}
		result[frame] = make([]int, imageSize)
		for line := range result[frame] {
			result[frame][line] = line
		}
	}
	return result
}

func boxBlur(values []float64) []float64 {
	result := make([]float64, len(values))
	for index := range result {
		x, y := index%imageSize, index/imageSize
		sum, count := 0.0, 0
		for row := max(0, y-1); row <= min(imageSize-1, y+1); row++ {
			for column := max(0, x-1); column <= min(imageSize-1, x+1); column++ {
				sum += values[row*imageSize+column]
				count++
			}
		}
		result[index] = sum / float64(count)
	}
	return result
}

func worstMean(sums []float64, samples []int) float64 {
	var means []float64
	for block, sum := range sums {
		if samples[block] > 0 {
			means = append(means, sum/float64(samples[block]))
		}
	}
	slices.Sort(means)
	total := 0.0
	for _, mean := range means[len(means)-worstBlocks:] {
		total += mean
	}
	return 100 * total / float64(worstBlocks)
}
