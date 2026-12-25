package main

import (
	"math"
	"sync"
)

const (
	lineSteps  = 60
	planBlocks = imageSize / 8
	planSpread = 7
)

var defaultFlickerPercent = map[int]int{1: 50, 4: 50}

type planner struct {
	budget int
	errors [513]float32
	truth  []float64
}

func planSplits(truth []float64, segment int) *ysplitPlan {
	weight := float64(studySetting("RIPPLE_YSPLIT_FLICKER", defaultFlickerPercent[segment])) / 100
	plan, _ := searchSplits(truth, segment, weight, studySetting("RIPPLE_YSPLIT_ALTERNATE", 0) == 1)
	plan.Segment = segment
	return plan
}

func startsAllowed(starts [3]int) bool {
	highest, lowest := max(starts[0], starts[1], starts[2]), min(starts[0], starts[1], starts[2])
	return highest <= 0 && highest-lowest <= planSpread
}

func newPlanner(truth []float64) *planner {
	p := &planner{
		budget: studySetting("RIPPLE_YSPLIT_EXTRAROWS", spritesDown*spriteDataRows-quadSize),
		truth:  truth,
	}
	const samples = 256
	for index := range p.errors {
		distance := float64(index) / float64(len(p.errors)-1) / 2
		total := 0.0
		for sample := 0; sample < samples; sample++ {
			phase := float64(sample) / samples
			total += math.Abs(tone(phase+distance) - tone(phase))
		}
		p.errors[index] = float32(total / samples)
	}
	return p
}

func frameDrift(frame int) float64 {
	return float64(frame-1) / 48
}

var sourceCache = struct {
	sync.Mutex
	bySegment map[int][]float64
}{bySegment: map[int][]float64{}}

func sourceLines(segment int) []float64 {
	sourceCache.Lock()
	defer sourceCache.Unlock()
	if cached, found := sourceCache.bySegment[segment]; found {
		return cached
	}
	result := make([]float64, ((imageSize-1)*lineSteps+1)*imageSize)
	for step := 0; step <= (imageSize-1)*lineSteps; step++ {
		for x := 0; x < imageSize; x++ {
			dx, y := pixelPlane(x, 0)
			y += aspect * float64(step) / lineSteps
			result[step*imageSize+x] = float64(classAt(segment, dx, y)&255) / 256
		}
	}
	sourceCache.bySegment[segment] = result
	return result
}

func sampleLine(shown, source []float64, lines int, drift float64, count int) {
	step := (lines*lineSteps + count/2) / count
	for x := range shown {
		value := source[step*imageSize+x] + drift/float64(count)
		shown[x] = value - math.Floor(value)
	}
}
