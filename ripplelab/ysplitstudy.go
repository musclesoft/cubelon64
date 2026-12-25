package main

import (
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"os"
	"strings"
	"sync"
	"time"
)

var studyFlickerPercents = []int{50, 200}

type studyResult struct {
	line     string
	pictures splitLevels
	score    float64
	split    bool
}

func runYSplitStudy() {
	os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	started := time.Now()
	segments := []int{1, 2, 3, 4}
	if segment := studySetting("RIPPLE_RS_SEGMENT", 0); segment != 0 {
		segments = []int{segment}
	}
	jobs := 1 + 2*len(studyFlickerPercents)
	results := make([]studyResult, len(segments)*jobs)
	var group sync.WaitGroup
	for index := range results {
		index := index
		group.Add(1)
		go func() {
			defer group.Done()
			results[index] = studyVariant(segments[index/jobs], index%jobs-1)
		}()
	}
	group.Wait()
	for index, segment := range segments {
		own := results[index*jobs : (index+1)*jobs]
		var report strings.Builder
		for _, result := range own {
			report.WriteString(result.line)
		}
		fmt.Printf("segment %d\n%s", segment, report.String())
		sides := []splitLevels{own[0].pictures}
		for first := 1; first < jobs; first += len(studyFlickerPercents) {
			best := own[first]
			for _, result := range own[first : first+len(studyFlickerPercents)] {
				if result.split && (!best.split || result.score < best.score) {
					best = result
				}
			}
			sides = append(sides, best.pictures)
		}
		if err := writeSplitAnimation(fmt.Sprintf("build/split_second_segment%d.gif", segment), sides); err != nil {
			panic(err)
		}
	}
	fmt.Printf("study took %.0fs\n", time.Since(started).Seconds())
}

func studyVariant(segment, variant int) studyResult {
	truth := &bandStudy{bands: 8, cellColors: 2, segment: segment}
	truth.load()
	name, layouts := "unsplit", ""
	var result studyResult
	var shown *ysplitPlan
	var cuts [3]int
	var strips [planBlocks]int
	if variant < 0 {
		plan := newSplitSearch(truth.phase, segment, 0, true).plan(searchState{})
		plan.Segment = segment
		result.pictures = splitPictures(truth, plan)
	} else {
		percent := studyFlickerPercents[variant%len(studyFlickerPercents)]
		second := variant >= len(studyFlickerPercents)
		plan := knownSplits(truth.phase, segment, percent, second)
		plan.Segment = segment
		shown = plan
		result.pictures = splitPictures(truth, plan)
		name = fmt.Sprintf("1 bitmap %d%%", percent)
		if second {
			name = fmt.Sprintf("2 bitmaps %d%%", percent)
		}
		result.split = true
		for frame, layout := range plan.Layouts {
			result.split = result.split && len(layout.Cuts) > 0
			cuts[frame] = len(layout.Cuts)
			layouts += fmt.Sprintf("  %d:%v", layout.P, layout.Cuts)
			for _, cut := range layout.Cuts {
				if second {
					strips[cut.Row] = max(strips[cut.Row], cut.D)
				}
			}
		}
	}
	lines := 0
	for _, length := range strips {
		lines += length
	}
	blurred, _ := pictureScore(truth, result.pictures)
	blockError, blockFlicker := worstBlockScores(truth, result.pictures, shown)
	result.score = splitScore(truth, result.pictures, shown)
	result.line = fmt.Sprintf("  %-15s score %.2f blurred %.2f per frame %.2f flicker %.2f worst blocks %.2f %.2f flat %.2f glaring %d splits %v extra bytes %d |%s\n", name, result.score, blurred, frameScores(truth, result.pictures), flickerScore(truth, result.pictures), blockError, blockFlicker, flatShare(truth, result.pictures), glaringPixels(truth, result.pictures), cuts, 2*bandCells*lines, layouts)
	return result
}

func writeSplitAnimation(path string, sides []splitLevels) error {
	const scale, gap, steps = 3, 12, 48
	palette := color.Palette{color.RGBA{255, 255, 255, 255}}
	for _, colour := range bandPalette {
		palette = append(palette, peptoColour(colour))
	}
	animation := &gif.GIF{}
	for step := 0; step < steps; step++ {
		frame := image.NewPaletted(image.Rect(0, 0, len(sides)*(imageSize*scale+gap)-gap, imageSize*scale), palette)
		for side, pictures := range sides {
			for y := 0; y < imageSize*scale; y++ {
				for x := 0; x < imageSize*scale; x++ {
					level := pictures[step/3%2][step%3][y/scale*imageSize+x/scale]
					frame.SetColorIndex(side*(imageSize*scale+gap)+x, y, uint8(1+(level+step/6)&7))
				}
			}
		}
		animation.Image = append(animation.Image, frame)
		animation.Delay = append(animation.Delay, 2)
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return gif.EncodeAll(file, animation)
}
