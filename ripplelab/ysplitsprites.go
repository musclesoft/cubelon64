package main

import (
	"slices"
	"strings"
)

const (
	quadsPerBlock = 4
	spritesDown   = 5
)

type spriteLayout struct {
	heights [3][]int
	quads   [3][]int
}

func layoutSprites(plan *ysplitPlan) *spriteLayout {
	layout := &spriteLayout{}
	var windows [planBlocks][3]int
	for frame, cuts := range plan.Layouts {
		for _, cut := range cuts.Cuts {
			windows[cut.Row][frame] = cut.D
		}
	}
	for quad := 0; quad < quadSize; {
		cuts := [3]int{}
		if quad%quadsPerBlock == 0 {
			cuts = windows[quad/quadsPerBlock]
		}
		width := (slices.Max(cuts[:]) + 1) / 2
		if width == 0 {
			for frame := range layout.quads {
				layout.quads[frame] = append(layout.quads[frame], quad)
				layout.heights[frame] = append(layout.heights[frame], 2)
			}
			quad++
			continue
		}
		options := [3][]string{}
		for frame, d := range cuts {
			options[frame] = windowLayouts(d, width)
		}
		for frame, choice := range commonLayouts(options) {
			lines := windowLines(cuts[frame], width)
			used := 0
			for start := 0; start < len(lines); {
				end := start
				for end < len(lines) && lines[end] == lines[start] {
					end++
				}
				count := 0
				for used+count < len(choice) && int(choice[used+count]-'0') == lines[start] {
					count++
				}
				for row := 0; row < count; row++ {
					height := 1
					if row < end-start-count {
						height = 2
					}
					layout.quads[frame] = append(layout.quads[frame], quad+lines[start])
					layout.heights[frame] = append(layout.heights[frame], height)
				}
				used += count
				start = end
			}
		}
		quad += width
	}
	return layout
}

func windowLines(d, width int) []int {
	var lines []int
	for line := 0; line < d; line++ {
		lines = append(lines, line/2)
	}
	for line := 0; line < 2*width; line++ {
		lines = append(lines, line/2)
	}
	return lines
}

func windowLayouts(d, width int) []string {
	lines := windowLines(d, width)
	var result []string
	var extend func(start int, rows string)
	extend = func(start int, rows string) {
		if start == len(lines) {
			if len(rows) == 2*width {
				result = append(result, rows)
			}
			return
		}
		end := start
		for end < len(lines) && lines[end] == lines[start] {
			end++
		}
		length := end - start
		for count := (length + 1) / 2; count <= length; count++ {
			extend(end, rows+strings.Repeat(string(rune('0'+lines[start])), count))
		}
	}
	extend(0, "")
	return result
}

func commonLayouts(options [3][]string) [3]string {
	var result [3]string
	for remaining := []int{0, 1, 2}; len(remaining) > 0; {
		best, covered := "", []int{}
		for _, frame := range remaining {
			for _, candidate := range options[frame] {
				var matching []int
				for _, other := range remaining {
					if slices.Contains(options[other], candidate) {
						matching = append(matching, other)
					}
				}
				if len(matching) > len(covered) {
					best, covered = candidate, matching
				}
			}
		}
		for _, frame := range covered {
			result[frame] = best
		}
		remaining = slices.DeleteFunc(remaining, func(frame int) bool { return slices.Contains(covered, frame) })
	}
	return result
}
