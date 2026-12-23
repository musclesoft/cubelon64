package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strconv"
)

type bandStudy struct {
	ownGroups  [][]int
	back       [2][]int
	fore       [2][]int
	sprites    [2][]int8
	bits       [2][]bool
	bands      int
	cellColors int
	phase      []float64
	segment    int
	threshold  []float64
}

func runBandStudy() {
	study := &bandStudy{
		bands:      studySetting("RIPPLE_RS_BANDS", 8),
		cellColors: studySetting("RIPPLE_RS_COLOURS", 2),
		segment:    studySetting("RIPPLE_RS_SEGMENT", 1),
	}
	study.load()
	fmt.Printf("segment %d, %d bands, %d steps per period, cell colours %d\n", study.segment, study.bands, 2*study.bands, study.cellColors)
	study.crowding()
	for _, colors := range []int{0, 3, 2, 1} {
		study.cellColors = colors
		levels := [2][]int{study.levels(0), study.levels(1)}
		fmt.Printf("cell colours %d: %s\n", colors, study.score(levels))
	}
	study.cellColors = 2
	levels := [2][]int{study.levels(0), study.levels(1)}
	study.flatReport(levels)
	study.speckleReport(levels)
	study.sprites = [2][]int8{}
	study.spriteStudy()
}

func studySetting(name string, fallback int) int {
	if value, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return value
	}
	return fallback
}

func (study *bandStudy) load() {
	field := newCellField(study.segment)
	study.phase = make([]float64, len(field.classes))
	for index, class := range field.classes {
		study.phase[index] = float64(class) / 256
	}
	study.threshold = bayer(8)
	if study.folded() {
		study.threshold = halfTurnThresholds(study.threshold)
		study.ownGroups = [][]int{{0, 7}, {1, 6}, {2, 5}, {3, 4}}
	}
}

func bayer(size int) []float64 {
	if size == 1 {
		return []float64{0}
	}
	half := bayer(size / 2)
	matrix := make([]float64, size*size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			base := half[(y%(size/2))*(size/2)+x%(size/2)]
			quadrant := [4]float64{0, 2, 3, 1}[(y/(size/2))*2+x/(size/2)]
			matrix[y*size+x] = base + quadrant/float64(size*size)*float64(1)
		}
	}
	if size == 8 {
		for index := range matrix {
			matrix[index] = (matrix[index]*float64(size*size) + 0.5) / float64(size*size)
		}
	}
	return normalised(matrix)
}

func normalised(matrix []float64) []float64 {
	order := make([]int, len(matrix))
	for index := range order {
		order[index] = index
	}
	for first := 1; first < len(order); first++ {
		for second := first; second > 0 && matrix[order[second]] < matrix[order[second-1]]; second-- {
			order[second], order[second-1] = order[second-1], order[second]
		}
	}
	result := make([]float64, len(matrix))
	for rank, index := range order {
		result[index] = (float64(rank) + 0.5) / float64(len(matrix))
	}
	return result
}

func (study *bandStudy) crowding() {
	counts := make([]int, 9)
	for bank := 0; bank < 2; bank++ {
		for cell := 0; cell < 24*24; cell++ {
			seen := map[int]bool{}
			for _, index := range studyCellPixels(cell) {
				seen[study.free(index, bank)] = true
			}
			counts[min(len(seen), 8)]++
		}
	}
	fmt.Printf("distinct levels per cell with plain dither (1..8 or more): %v\n", counts[1:])
}

func studyCellPixels(cell int) []int {
	pixels := make([]int, 0, 64)
	cellX, cellY := cell%24, cell/24
	for line := 0; line < 8; line++ {
		for column := 0; column < 8; column++ {
			pixels = append(pixels, (cellY*8+line)*imageSize+cellX*8+column)
		}
	}
	return pixels
}

func (study *bandStudy) value(index, bank int) float64 {
	return float64(study.bands)*study.phase[index] + float64(bank)/2
}

func (study *bandStudy) free(index, bank int) int {
	return mod(int(math.Floor(study.value(index, bank)+study.threshold[(index/imageSize%8)*8+index%imageSize%8])), study.bands)
}

func mod(value, modulus int) int {
	return ((value % modulus) + modulus) % modulus
}

func (study *bandStudy) levels(bank int) []int {
	study.bits[bank] = make([]bool, len(study.phase))
	study.back[bank] = make([]int, 24*24)
	study.fore[bank] = make([]int, 24*24)
	result := make([]int, len(study.phase))
	for index := range result {
		result[index] = study.free(index, bank)
	}
	if study.cellColors == 0 {
		return result
	}
	for cell := 0; cell < 24*24; cell++ {
		study.constrain(studyCellPixels(cell), bank, result)
	}
	return result
}

func (study *bandStudy) constrain(pixels []int, bank int, result []int) {
	bestError := math.Inf(1)
	var best []int
	for _, set := range study.sets() {
		total := 0.0
		for _, index := range pixels {
			total += study.toneCost(study.value(index, bank), set)
		}
		if total < bestError {
			bestError, best = total, set
		}
	}
	for _, index := range pixels {
		result[index] = study.choose(index, bank, best)
		study.bits[bank][index] = len(best) > 1 && result[index] == best[1]
	}
	cell := pixels[0]/imageSize/8*24 + pixels[0]%imageSize/8
	study.back[bank][cell], study.fore[bank][cell] = best[0], best[len(best)-1]
	if os.Getenv("RIPPLE_RS_STATS") != "" {
		seen := map[int]bool{}
		for _, index := range pixels {
			seen[study.free(index, bank)] = true
		}
		used := map[int]bool{}
		for _, index := range pixels {
			used[result[index]] = true
		}
		fmt.Printf("stats set %v needed %d used %d cost %.3f\n", best, len(seen), len(used), bestError)
	}
}

func (study *bandStudy) sets() [][]int {
	var sets [][]int
	for first := 0; first < study.bands; first++ {
		sets = append(sets, []int{first})
		if study.cellColors < 2 {
			continue
		}
		for second := first + 1; second < study.bands; second++ {
			if study.partners(first, second) {
				continue
			}
			sets = append(sets, []int{first, second})
			if study.cellColors < 3 {
				continue
			}
			for third := second + 1; third < study.bands; third++ {
				sets = append(sets, []int{first, second, third})
			}
		}
	}
	return sets
}

func (study *bandStudy) partners(first, second int) bool {
	return studySetting("RIPPLE_RS_PARITY", 1) == 1 && study.bands%2 == 0 && (first-second)%2 == 0
}

func (study *bandStudy) circle(distance float64) float64 {
	period := float64(study.bands)
	distance = math.Mod(distance, period)
	if distance > period/2 {
		distance -= period
	}
	if distance < -period/2 {
		distance += period
	}
	return distance
}

func (study *bandStudy) plan(v float64, set []int) (int, int, float64) {
	below, above := set[0], set[0]
	belowGap, aboveGap := math.Inf(1), math.Inf(1)
	for _, level := range set {
		gap := study.circle(v - float64(level))
		if gap >= 0 && gap < belowGap {
			below, belowGap = level, gap
		}
		if gap <= 0 && -gap < aboveGap {
			above, aboveGap = level, -gap
		}
	}
	if math.IsInf(belowGap, 1) {
		return above, above, 0
	}
	if math.IsInf(aboveGap, 1) {
		return below, below, 0
	}
	if belowGap+aboveGap > float64(study.bands)/2 {
		if belowGap < aboveGap {
			return below, below, 0
		}
		return above, above, 0
	}
	if belowGap+aboveGap == 0 {
		return below, below, 0
	}
	return below, above, belowGap / (belowGap + aboveGap)
}

func (study *bandStudy) choose(index, bank int, set []int) int {
	below, above, chanceAbove := study.plan(study.value(index, bank), set)
	if study.threshold[(index/imageSize%8)*8+index%imageSize%8] < chanceAbove {
		return above
	}
	return below
}

func (study *bandStudy) toneCost(v float64, set []int) float64 {
	below, above, chanceAbove := study.plan(v, set)
	total := 0.0
	for rotation := 0; rotation < study.bands; rotation++ {
		expected := (1-chanceAbove)*tone(float64(below+rotation)/float64(study.bands)) + chanceAbove*tone(float64(above+rotation)/float64(study.bands))
		difference := expected - tone((v+float64(rotation))/float64(study.bands))
		gap := tone(float64(below+rotation)/float64(study.bands)) - tone(float64(above+rotation)/float64(study.bands))
		total += difference*difference + float64(studySetting("RIPPLE_RS_NOISE", 25))/100*chanceAbove*(1-chanceAbove)*gap*gap
	}
	return total
}

func tone(phase float64) float64 {
	return 1 - math.Abs(2*(phase-math.Floor(phase))-1)
}

func (study *bandStudy) score(levels [2][]int) string {
	steps := 2 * study.bands
	var errors3, errors7, errors1 float64
	for step := 0; step < steps; step++ {
		bank, rotation := step%2, step/2
		shown := make([]float64, len(study.phase))
		wanted := make([]float64, len(study.phase))
		for index := range shown {
			palette := mod(levels[bank][index]+rotation, study.bands)
			shown[index] = tone(float64(palette) / float64(study.bands))
			wanted[index] = tone(study.phase[index] + float64(step)/float64(steps))
		}
		errors1 += meanDifference(shown, wanted, 0)
		errors3 += meanDifference(shown, wanted, 1)
		errors7 += meanDifference(shown, wanted, 3)
	}
	count := float64(steps)
	return fmt.Sprintf("tone error (0-100) pixel %.2f, blurred 3x3 %.2f, blurred 7x7 %.2f", 100*errors1/count, 100*errors3/count, 100*errors7/count)
}

func meanDifference(shown, wanted []float64, radius int) float64 {
	total, count := 0.0, 0
	for y := radius; y < imageSize-radius; y++ {
		for x := radius; x < imageSize-radius; x++ {
			sumShown, sumWanted := 0.0, 0.0
			for dy := -radius; dy <= radius; dy++ {
				for dx := -radius; dx <= radius; dx++ {
					sumShown += shown[(y+dy)*imageSize+x+dx]
					sumWanted += wanted[(y+dy)*imageSize+x+dx]
				}
			}
			area := float64((2*radius + 1) * (2*radius + 1))
			total += math.Abs(sumShown-sumWanted) / area
			count++
		}
	}
	return total / float64(count)
}

var (
	lumaLadder      = [9][2]int{{0, 0}, {9, 6}, {2, 11}, {8, 4}, {12, 14}, {10, 5}, {15, 3}, {7, 13}, {1, 1}}
	downhillColours = [5]int{lumaLadder[0][1], lumaLadder[2][1], lumaLadder[4][1], lumaLadder[6][1], lumaLadder[8][1]}
	uphillColours   = [5]int{lumaLadder[0][0], lumaLadder[2][0], lumaLadder[4][0], lumaLadder[6][0], lumaLadder[8][0]}
)

func (study *bandStudy) writeSheet(path string, levels [2][]int, steps []int) error {
	const scale = 2
	tile := imageSize * scale
	sheet := image.NewRGBA(image.Rect(0, 0, 4*tile, len(steps)*tile))
	total := 2 * study.bands
	for row, step := range steps {
		bank, rotation := step%2, step/2
		for index := range study.phase {
			palette := mod(levels[bank][index]+rotation, study.bands)
			phase := study.phase[index] + float64(step)/float64(total)
			cell := index/imageSize/8*24 + index%imageSize/8
			bitmapLevel := study.back[bank][cell]
			if study.bits[bank][index] {
				bitmapLevel = study.fore[bank][cell]
			}
			bitmap := study.paletteColour(mod(bitmapLevel+rotation, study.bands))
			layer := color.RGBA{A: 255}
			if study.sprites[bank] != nil && study.sprites[bank][index] >= 0 {
				layer = study.paletteColour(mod(int(study.sprites[bank][index])+rotation, study.bands))
			}
			values := [4]color.RGBA{idealColour(phase), study.paletteColour(palette), layer, bitmap}
			for column, value := range values {
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						sheet.SetRGBA(column*tile+index%imageSize*scale+dx, row*tile+index/imageSize*scale+dy, value)
					}
				}
			}
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return png.Encode(file, sheet)
}

func (study *bandStudy) paletteColour(entry int) color.RGBA {
	phase := float64(entry) / float64(study.bands)
	return rampColour(tone(phase), phase >= 0.5)
}

func idealColour(phase float64) color.RGBA {
	fraction := phase - math.Floor(phase)
	return rampColour(tone(phase), fraction >= 0.5)
}

func rampColour(level float64, downhill bool) color.RGBA {
	knots := uphillColours
	if downhill {
		knots = downhillColours
	}
	position := math.Min(level, 1) * 4
	lower := min(int(position), 3)
	blend := position - float64(lower)
	first, second := peptoColour(knots[lower]), peptoColour(knots[lower+1])
	mix := func(from, to uint8) uint8 {
		return uint8(float64(from)*(1-blend) + float64(to)*blend + 0.5)
	}
	return color.RGBA{R: mix(first.R, second.R), G: mix(first.G, second.G), B: mix(first.B, second.B), A: 255}
}

func (study *bandStudy) flatReport(levels [2][]int) {
	total := 2 * study.bands
	for _, step := range []int{0, 5, 8, 13} {
		bank, rotation := step%2, step/2
		flat, flatWide, oneLevel, partners, exposed := 0, 0, 0, 0, 0
		for cell := 0; cell < 24*24; cell++ {
			shown, levelsUsed := map[float64]bool{}, map[int]bool{}
			low, high := 1.0, 0.0
			for _, index := range studyCellPixels(cell) {
				palette := mod(levels[bank][index]+rotation, study.bands)
				shown[tone(float64(palette)/float64(study.bands))] = true
				levelsUsed[levels[bank][index]] = true
				ideal := tone(study.phase[index] + float64(step)/float64(total))
				low, high = math.Min(low, ideal), math.Max(high, ideal)
			}
			if len(levelsUsed) == 1 {
				oneLevel++
			}
			if study.sprites[bank] != nil {
				for _, index := range studyCellPixels(cell) {
					layer := int(study.sprites[bank][index])
					if !study.bits[bank][index] && layer >= 0 && tonesEqual(study, study.fore[bank][cell]+rotation, layer+rotation) {
						exposed++
						break
					}
				}
			}
			foreground, background := study.fore[bank][cell], study.back[bank][cell]
			if foreground != background && math.Abs(tone(float64(mod(foreground+rotation, study.bands))/float64(study.bands))-tone(float64(mod(background+rotation, study.bands))/float64(study.bands))) < 1e-9 {
				partners++
			}
			if len(shown) == 1 {
				flat++
				if high-low >= 0.5 {
					flatWide++
				}
			}
		}
		fmt.Printf("step %2d: %d of 576 cells use one palette entry, %d show one tone, %d of those have an ideal tone range of 0.5 or more, %d have foreground and background of equal tone, %d show a sprite colour of the foreground\x27s tone\n", step, oneLevel, flat, flatWide, partners, exposed)
	}
}

func tonesEqual(study *bandStudy, first, second int) bool {
	return math.Abs(tone(float64(mod(first, study.bands))/float64(study.bands))-tone(float64(mod(second, study.bands))/float64(study.bands))) < 1e-9
}

func (study *bandStudy) speckleReport(levels [2][]int) {
	total := 2 * study.bands
	for _, step := range []int{0, 5, 8, 13} {
		bank, rotation := step%2, step/2
		difference := make([]float64, len(study.phase))
		for index := range difference {
			shown := tone(float64(mod(levels[bank][index]+rotation, study.bands)) / float64(study.bands))
			difference[index] = shown - tone(study.phase[index]+float64(step)/float64(total))
		}
		speckles, foreground, bright, dark := 0, 0, 0, 0
		for y := 1; y < imageSize-1; y++ {
			for x := 1; x < imageSize-1; x++ {
				index := y*imageSize + x
				if math.Abs(difference[index]) < 0.4 {
					continue
				}
				calm := true
				for _, neighbour := range []int{index - 1, index + 1, index - imageSize, index + imageSize} {
					if math.Abs(difference[neighbour]) > 0.2 {
						calm = false
					}
				}
				if !calm {
					continue
				}
				speckles++
				if study.bits[bank][index] {
					foreground++
				}
				if difference[index] > 0 {
					bright++
				} else {
					dark++
				}
			}
		}
		fmt.Printf("step %2d: %d isolated speckles (%d too bright, %d too dark, %d from the bitmap foreground)\n", step, speckles, bright, dark, foreground)
	}
}

func (study *bandStudy) nearest(index, bank int, set []int) int {
	target := study.free(index, bank)
	best, bestGap := set[0], math.Inf(1)
	for _, level := range set {
		if gap := study.ringGap(target, level); gap < bestGap {
			best, bestGap = level, gap
		}
	}
	return best
}

func (study *bandStudy) snapCost(v float64, set []int) float64 {
	base := math.Floor(v)
	fraction := v - base
	nearestGap := func(target int) float64 {
		best := math.Inf(1)
		for _, level := range set {
			best = math.Min(best, study.ringGap(target, level))
		}
		return best
	}
	return (1-fraction)*nearestGap(mod(int(base), study.bands)) + fraction*nearestGap(mod(int(base)+1, study.bands))
}

func (study *bandStudy) ringGap(first, second int) float64 {
	return math.Abs(study.circle(float64(first - second)))
}

func (study *bandStudy) ringIndexScore(levels [2][]int) string {
	total, beyondOne, beyondOneHalf, beyondTwo, count := 0.0, 0, 0, 0, 0
	for bank := 0; bank < 2; bank++ {
		for index, level := range levels[bank] {
			distance := math.Abs(study.circle(study.value(index, bank) - float64(level)))
			total += distance
			if distance >= 1 {
				beyondOne++
			}
			if distance >= 1.5 {
				beyondOneHalf++
			}
			if distance >= 2 {
				beyondTwo++
			}
			count++
		}
	}
	share := func(number int) float64 { return 100 * float64(number) / float64(count) }
	return fmt.Sprintf("mean distance to the ideal position %.3f ring entries, pixels %.2f%% at 1 or more, %.2f%% at 1.5 or more, %.2f%% at 2 or more", total/float64(count), share(beyondOne), share(beyondOneHalf), share(beyondTwo))
}
