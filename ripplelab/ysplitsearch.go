package main

import (
	"math"
	"math/rand"
	"sort"
)

const (
	searchReach     = 16
	searchRestarts  = 24
	searchFinalists = 4
	farthestMove    = 2.0
	nearbyLines     = 24
	longestSeam     = 3
)

type searchLayout struct {
	cuts  [planBlocks]int8
	start int8
}

type searchState [3]searchLayout

type lineMotion struct {
	clarity, down float64
}

type splitSearch struct {
	motionWeight float64
	wanted       [imageSize]lineMotion
	flicker      float64
	maxSplits    int
	planner      *planner
	second       bool
	source       []float64
	turned       bool
	width        int
}

type searchBuffer struct {
	maps   [3][imageSize]int
	target []float64
}

func searchSplits(truth []float64, segment int, flicker float64, second bool) (*ysplitPlan, float64) {
	search := newSplitSearch(truth, segment, flicker, second)
	result, cost := search.run()
	nearby := idealLineMotion(truth, nearbyLines)
	if search.edgesOppose(&result, &nearby) {
		search.wanted = nearby
		result, cost = search.run()
	}
	result, cost = search.shorten(result, cost)
	return search.plan(result), cost
}

func (search *splitSearch) shorten(state searchState, cost float64) (searchState, float64) {
	buffer := &searchBuffer{target: make([]float64, 2*imageSize*imageSize)}
	for block := 1; block < planBlocks; block++ {
		if max(state[0].cuts[block], state[1].cuts[block], state[2].cuts[block]) <= longestSeam {
			continue
		}
		best, bestCost := state, math.Inf(1)
		for _, target := range []int{block - 1, block + 1} {
			for _, moved := range []int8{2, longestSeam} {
				candidate, fits := splitSeam(state, block, target, moved)
				if !fits || !search.allowed(&candidate) || !search.buildable(&candidate) {
					continue
				}
				if value := search.cost(&candidate, buffer); value < bestCost {
					best, bestCost = candidate, value
				}
			}
		}
		if !math.IsInf(bestCost, 1) {
			state, cost = best, bestCost
		}
	}
	return state, cost
}

func splitSeam(state searchState, block, target int, moved int8) (searchState, bool) {
	if target <= 0 || target >= planBlocks {
		return state, false
	}
	for frame := range state {
		length := state[frame].cuts[block]
		if state[frame].cuts[target] != 0 {
			return state, false
		}
		if length > longestSeam {
			second := max(2, min(moved, length-2))
			state[frame].cuts[block], state[frame].cuts[target] = length-second, second
		}
	}
	return state, true
}

func (search *splitSearch) run() (searchState, float64) {
	seeds := make([]searchState, searchRestarts)
	for restart := range seeds {
		seeds[restart] = search.seed(restart)
	}
	starts, motion := search.descendAll(seeds, search.motionCost)
	order := make([]int, len(starts))
	for index := range order {
		order[index] = index
	}
	sort.SliceStable(order, func(a, b int) bool { return motion[order[a]] < motion[order[b]] })
	finalists := make([]searchState, searchFinalists)
	for index := range finalists {
		finalists[index] = starts[order[index]]
	}
	results, costs := search.descendAll(finalists, search.cost)
	best := 0
	for index, cost := range costs {
		if cost < costs[best] {
			best = index
		}
	}
	return results[best], costs[best]
}

func (search *splitSearch) edgesOppose(state *searchState, nearby *[imageSize]lineMotion) bool {
	buffer := &searchBuffer{}
	search.fillMaps(state, buffer)
	for _, line := range []int{0, imageSize - 1} {
		against := true
		for frame := 1; frame < len(buffer.maps); frame++ {
			moved := buffer.maps[frame-1][line]%imageSize - buffer.maps[frame][line]%imageSize
			against = against && float64(moved)*nearby[line].down < 0
		}
		if against {
			return true
		}
	}
	return false
}

func (search *splitSearch) descendAll(states []searchState, score func(*searchState, *searchBuffer) float64) ([]searchState, []float64) {
	results, costs := make([]searchState, len(states)), make([]float64, len(states))
	parallel(len(states), func(index int) {
		results[index], costs[index] = search.descend(states[index], score)
	})
	return results, costs
}

func newSplitSearch(truth []float64, segment int, flicker float64, second bool) *splitSearch {
	search := &splitSearch{
		flicker:      flicker,
		maxSplits:    studySetting("RIPPLE_YSPLIT_MAXSPLITS", 0),
		motionWeight: float64(studySetting("RIPPLE_YSPLIT_MOTION", 20)) / 1000,
		planner:      newPlanner(truth),
		second:       second,
		source:       sourceLines(segment),
		turned:       (&bandStudy{segment: segment}).folded(),
		width:        imageSize,
	}
	if (&bandStudy{segment: segment}).leftRightFolded() {
		search.width = imageSize / 2
	}
	search.wanted = idealLineMotion(truth, 0)
	return search
}

func idealLineMotion(phase []float64, spread int) [imageSize]lineMotion {
	const reach, steepest = 2, 0.12
	var sum, size, square [imageSize]float64
	for y := reach; y < imageSize-reach; y++ {
		for x := 0; x < imageSize; x++ {
			difference := phase[(y+reach)*imageSize+x] - phase[(y-reach)*imageSize+x]
			slope := (difference - math.Floor(difference+0.5)) / (2 * reach)
			if math.Abs(slope) < steepest {
				sum[y], size[y], square[y] = sum[y]+slope, size[y]+math.Abs(slope), square[y]+slope*slope
			}
		}
	}
	var result [imageSize]lineMotion
	for y := range result {
		pooled, magnitude, power := 0.0, 0.0, 0.0
		for near := max(0, y-spread); near <= min(imageSize-1, y+spread); near++ {
			pooled, magnitude, power = pooled+sum[near], magnitude+size[near], power+square[near]
		}
		if power > 0 {
			result[y] = lineMotion{clarity: math.Abs(pooled) / magnitude, down: math.Max(-farthestMove, math.Min(farthestMove, -pooled/48/power))}
		}
	}
	return result
}

func (search *splitSearch) descend(state searchState, score func(*searchState, *searchBuffer) float64) (searchState, float64) {
	buffer := &searchBuffer{target: make([]float64, 2*imageSize*imageSize)}
	cost := score(&state, buffer)
	for {
		best, bestCost := state, cost
		for _, candidate := range neighbours(state) {
			if !search.allowed(&candidate) {
				continue
			}
			if value := score(&candidate, buffer); value < bestCost-1e-9 && search.buildable(&candidate) {
				best, bestCost = candidate, value
			}
		}
		if bestCost >= cost-1e-9 {
			return state, cost
		}
		state, cost = best, bestCost
	}
}

func (search *splitSearch) buildable(state *searchState) bool {
	return !search.second || spriteRowsFit(&ysplitPlan{Layouts: state.layouts(), Second: true})
}

func (search *splitSearch) seed(restart int) searchState {
	var state searchState
	if restart == 0 {
		return state
	}
	random := rand.New(rand.NewSource(int64(restart)))
	start := -random.Intn(8)
	for frame := range state {
		state[frame].start = int8(min(0, start+random.Intn(3)-1))
	}
	for cuts := random.Intn(4); cuts >= 0; cuts-- {
		block, length := 1+random.Intn(planBlocks/2), int8(2+random.Intn(4))
		for frame := range state {
			state[frame].cuts[block] = length
			if restart%2 == 0 {
				state[frame].cuts[min(planBlocks-block, planBlocks-1)] = length
			}
		}
	}
	if !search.allowed(&state) || !search.buildable(&state) {
		return searchState{}
	}
	return state
}

func neighbours(state searchState) []searchState {
	var result []searchState
	edit := func(frames []int, change func(layout *searchLayout)) {
		candidate := state
		for _, frame := range frames {
			change(&candidate[frame])
		}
		if candidate != state {
			result = append(result, candidate)
		}
	}
	for _, frames := range [][]int{{0}, {1}, {2}, {0, 1, 2}} {
		for _, shift := range []int8{-2, -1, 1, 2} {
			edit(frames, func(layout *searchLayout) { layout.start += shift })
		}
		for block := 1; block < planBlocks; block++ {
			block := block
			for _, length := range []int8{0, 2, 3, 4, 5} {
				length := length
				edit(frames, func(layout *searchLayout) { layout.cuts[block] = length })
				edit(frames, func(layout *searchLayout) {
					layout.start -= length/2 - layout.cuts[block]/2
					layout.cuts[block] = length
				})
				if twin := planBlocks - block; twin > block {
					edit(frames, func(layout *searchLayout) {
						layout.start -= length - layout.cuts[block]
						layout.cuts[block], layout.cuts[twin] = length, length
					})
				}
			}
			for _, target := range []int{block - 2, block - 1, block + 1, block + 2} {
				target := target
				if target > 0 && target < planBlocks {
					edit(frames, func(layout *searchLayout) {
						if layout.cuts[block] != 0 {
							layout.cuts[target], layout.cuts[block] = layout.cuts[block], 0
						}
					})
				}
			}
		}
	}
	return result
}

func (search *splitSearch) allowed(state *searchState) bool {
	var starts [3]int
	var rows [planBlocks]int
	for frame, layout := range state {
		starts[frame] = int(layout.start)
		offset, count := int(layout.start), 0
		if offset < -searchReach {
			return false
		}
		for block, length := range layout.cuts {
			if length != 0 {
				offset, count = offset+int(length), count+1
				rows[block] = max(rows[block], (int(length)+1)/2)
			}
		}
		if offset < 0 || offset > searchReach || search.maxSplits > 0 && count > search.maxSplits {
			return false
		}
	}
	used := 0
	for _, count := range rows {
		used += count
	}
	return used <= search.planner.budget && startsAllowed(starts) && (!search.second || screensFit(rows))
}

func screensFit(seamRows [planBlocks]int) bool {
	const screenBytes, seamFrom, seamTo = 0x400, 64, 256
	free := 0
	for slot := 0; slot < 8; slot++ {
		taken := false
		for block, count := range seamRows {
			from := block*imageSize/planBlocks*40 + seamFrom
			taken = taken || count > 0 && from < (slot+1)*screenBytes && from-seamFrom+seamTo > slot*screenBytes
		}
		if !taken {
			free++
		}
	}
	return free >= 2
}

func (state *searchState) layouts() []ysplitLayout {
	result := make([]ysplitLayout, len(state))
	for frame, layout := range state {
		result[frame].P = int(layout.start)
		for block, length := range layout.cuts {
			if length != 0 {
				result[frame].Cuts = append(result[frame].Cuts, ysplitCut{D: int(length), Row: block})
			}
		}
	}
	return result
}

func (search *splitSearch) fillMaps(state *searchState, buffer *searchBuffer) {
	for frame, layout := range state {
		line, row := int(layout.start), 0
		show := func(row int) {
			if line >= 0 && line < imageSize {
				buffer.maps[frame][line] = row
			}
			line++
		}
		for block := 0; block < planBlocks; block++ {
			for extra := 0; extra < int(layout.cuts[block]); extra++ {
				if search.second {
					show(imageSize + block*8 + extra)
				} else {
					show(block*8 + extra)
				}
			}
			for end := row + 8; row < end; row++ {
				show(row)
			}
		}
		for line < imageSize {
			show(imageSize - 1)
		}
	}
}

func (search *splitSearch) fillTarget(buffer *searchBuffer) {
	var lines, count [2 * imageSize]int
	var drift [2 * imageSize]float64
	for frame := range buffer.maps {
		for line, row := range buffer.maps[frame] {
			lines[row] += line
			count[row]++
			drift[row] += frameDrift(frame)
			if search.turned && row < imageSize {
				twin := imageSize - 1 - row
				lines[twin] += imageSize - 1 - line
				count[twin]++
				drift[twin] += frameDrift(frame)
			}
		}
	}
	for row := range count {
		shown := buffer.target[row*imageSize : (row+1)*imageSize]
		if count[row] == 0 {
			copy(shown, search.planner.truth[row%imageSize*imageSize:(row%imageSize+1)*imageSize])
			continue
		}
		sampleLine(shown, search.source, lines[row], drift[row], count[row])
	}
}

func (search *splitSearch) cost(state *searchState, buffer *searchBuffer) float64 {
	search.fillMaps(state, buffer)
	search.fillTarget(buffer)
	errors := &search.planner.errors
	scale := 2 * float64(len(errors)-1)
	of := func(difference float64) float64 {
		return float64(errors[int(math.Abs(difference-math.Floor(difference+0.5))*scale+0.5)])
	}
	match, motion := 0.0, 0.0
	for frame := range buffer.maps {
		next := (frame + 1) % len(buffer.maps)
		drift := frameDrift(frame)
		for line := 0; line < imageSize; line++ {
			shown := buffer.target[buffer.maps[frame][line]*imageSize:]
			after := buffer.target[buffer.maps[next][line]*imageSize:]
			truth := search.planner.truth[line*imageSize:]
			for x := 0; x < search.width; x++ {
				match += of(shown[x] - truth[x] - drift)
				step := after[x] - shown[x]
				if next == 0 {
					step += 1.0 / 16
				}
				motion += of(step - 1.0/48)
			}
		}
	}
	return (match+search.flicker*motion)/float64(3*imageSize*search.width) + search.motionWeight*search.motionMiss(&buffer.maps)
}

func (search *splitSearch) motionCost(state *searchState, buffer *searchBuffer) float64 {
	search.fillMaps(state, buffer)
	return search.motionMiss(&buffer.maps)
}

func (search *splitSearch) motionMiss(maps *[3][imageSize]int) float64 {
	total := 0.0
	for line, wanted := range search.wanted {
		for frame := range maps {
			down := wanted.down
			if frame == len(maps)-1 {
				down *= -2
			}
			moved := maps[frame][line]%imageSize - maps[(frame+1)%len(maps)][line]%imageSize
			total += wanted.clarity * math.Abs(float64(moved)-down)
		}
	}
	return total / float64(len(maps)*imageSize)
}

func (search *splitSearch) plan(state searchState) *ysplitPlan {
	buffer := &searchBuffer{target: make([]float64, 2*imageSize*imageSize)}
	search.fillMaps(&state, buffer)
	search.fillTarget(buffer)
	return &ysplitPlan{Layouts: state.layouts(), Phase: buffer.target[:imageSize*imageSize], Second: search.second}
}

func flickerScore(truth *bandStudy, pictures splitLevels) float64 {
	const cycle = 48
	at := func(step int) ([]float64, []float64) {
		return pictureDifference(truth, pictures, step/3%2, step%3, step/6%8)
	}
	total := 0.0
	shown, wanted := at(0)
	for step := 1; step <= cycle; step++ {
		nextShown, nextWanted := at(step % cycle)
		change, ideal := make([]float64, len(shown)), make([]float64, len(shown))
		for index := range change {
			change[index] = nextShown[index] - shown[index]
			ideal[index] = nextWanted[index] - wanted[index]
		}
		total += meanDifference(change, ideal, 1)
		shown, wanted = nextShown, nextWanted
	}
	return 100 * total / cycle
}
