package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"time"
)

const (
	halfColumns  = bandCells / 2
	halfSprites  = 4
	layoutKept   = 3
	noHires      = 8
	sharedCount  = 36
	spriteLevels = 8
)

type spritePiece struct {
	Column int    `json:"column"`
	Kind   string `json:"kind"`
}

type pieceKind struct {
	expand, hires, multi bool
	name                 string
}

var pieceKinds = []pieceKind{
	{name: "gap"},
	{multi: true, name: "multi"},
	{expand: true, multi: true, name: "wide multi"},
	{hires: true, name: "hires"},
	{expand: true, hires: true, name: "wide hires"},
	{hires: true, multi: true, name: "stack"},
	{expand: true, hires: true, multi: true, name: "wide stack"},
}

func (kind pieceKind) columns() int {
	switch {
	case !kind.hires && !kind.multi:
		return 1
	case kind.expand:
		return 6
	}
	return 3
}

func (kind pieceKind) sprites() int {
	count := 0
	if kind.hires {
		count++
	}
	if kind.multi {
		count++
	}
	return count
}

func kindNamed(name string) pieceKind {
	for _, kind := range pieceKinds {
		if kind.name == name {
			return kind
		}
	}
	panic("unknown sprite piece " + name)
}

func pieceShapes(pieces []spritePiece) [8]layoutSprite {
	var result [8]layoutSprite
	next := 0
	add := func(shape layoutSprite) {
		result[next] = shape
		shape.x = imageSize - shape.x - shape.width()
		result[next+halfSprites] = shape
		next++
	}
	for _, piece := range pieces {
		kind := kindNamed(piece.Kind)
		if kind.hires {
			add(layoutSprite{expand: kind.expand, x: piece.Column * 8})
		}
		if kind.multi {
			add(layoutSprite{expand: kind.expand, multi: true, x: piece.Column * 8})
		}
	}
	for next < halfSprites {
		add(layoutSprite{unused: true})
	}
	return result
}

func newTallLayouts(study *bandStudy) [2]*tallLayout {
	if study.pieces == nil {
		layout := newTallLayout(study)
		return [2]*tallLayout{layout, layout}
	}
	var banned [8][8]bool
	for first := range banned {
		for second := range banned[first] {
			banned[first][second] = study.partners(first, second)
		}
	}
	other := pieceShapes(study.pieces[1])
	sprites := &underlayLayout{other: &other, sprites: pieceShapes(study.pieces[0])}
	var result [2]*tallLayout
	for bank := range result {
		shapes := pieceShapes(study.pieces[bank])
		layout := &tallLayout{banned: banned, shared: setShared, sprites: sprites}
		layout.solve = func(choice *cellChoice, costs *tallCosts, cell int, colours *tallColours, limit float32) {
			solvePieceCell(&banned, &shapes, choice, costs, cell%bandCells*8, colours, limit)
		}
		result[bank] = layout
	}
	return result
}

func solvePieceCell(banned *[8][8]bool, shapes *[8]layoutSprite, choice *cellChoice, costs *tallCosts, left int, colours *tallColours, limit float32) {
	hires, multi := -1, -1
	for sprite, shape := range shapes {
		if shape.unused || left < shape.x || left >= shape.x+shape.width() {
			continue
		}
		if shape.multi {
			multi = sprite
		} else {
			hires = sprite
		}
	}
	unit := 2
	if multi >= 0 && shapes[multi].expand || hires >= 0 && shapes[hires].expand {
		unit = 4
	}
	fore := choice.fore
	levels := [4]int{choice.back}
	options := 1
	if multi >= 0 {
		levels, options = [4]int{choice.back, colours.shared[0], colours.own[multi], colours.shared[1]}, 4
	}
	step := unit / 2
	for line := 0; line < 4 && choice.cost < limit; line++ {
		for start := 0; start < 8; start += unit {
			best, bestCode, bestLit := float32(math.Inf(1)), 0, [2]bool{}
			for code := 0; code < options; code++ {
				level := levels[code]
				if banned[fore][level] {
					continue
				}
				total, lit := float32(0), [2]bool{}
				for half := range lit {
					first := start + half*step
					plain, own := float32(0), float32(0)
					for x := first; x < first+step; x++ {
						plain += costs[line][x][fore][level]
						if hires >= 0 {
							own += costs[line][x][fore][colours.own[hires]]
						}
					}
					if hires >= 0 && !banned[fore][colours.own[hires]] && own < plain {
						lit[half], plain = true, own
					}
					total += plain
				}
				if total < best {
					best, bestCode, bestLit = total, code, lit
				}
			}
			choice.cost += best
			for x := start; x < start+unit; x++ {
				level := levels[bestCode]
				if multi >= 0 {
					choice.codes[line][multi][x] = uint8(bestCode)
				}
				if bestLit[(x-start)/step] {
					level = colours.own[hires]
					choice.codes[line][hires][x] = 1
				}
				choice.behind[line][x] = level
			}
		}
	}
}

type cellTable struct {
	gap   float32
	hires [8]float32
	multi [sharedCount][8]float32
	stack [sharedCount][8][8]float32
}

func sharedPairs() [sharedCount][2]int {
	var result [sharedCount][2]int
	next := 0
	for first := 0; first < spriteLevels; first++ {
		for second := first; second < spriteLevels; second++ {
			result[next] = [2]int{first, second}
			next++
		}
	}
	return result
}

func (fitter *tallFitter) cellParts(cell int) []*[4][8][8][8]float32 {
	var result []*[4][8][8][8]float32
	for _, part := range fitter.parts(cell) {
		costs := [4][8][8][8]float32(*part.costs)
		if costs == ([4][8][8][8]float32{}) {
			continue
		}
		if part.cell%bandCells != cell%bandCells {
			for line := range costs {
				slices.Reverse(costs[line][:])
			}
		}
		result = append(result, &costs)
	}
	return result
}

func (table *cellTable) reset() {
	table.gap = math.MaxFloat32
	for own := range table.hires {
		table.hires[own] = math.MaxFloat32
		for shared := range table.multi {
			table.multi[shared][own] = math.MaxFloat32
			for hi := range table.stack[shared][own] {
				table.stack[shared][own][hi] = math.MaxFloat32
			}
		}
	}
}

func (table *cellTable) fill(banned *[8][8]bool, parts []*[4][8][8][8]float32, unit int) {
	table.reset()
	pairs := sharedPairs()
	step := unit / 2
	count := len(parts) * 4 * 8 / unit
	units := make([][spriteLevels][noHires + 1]float32, count)
	lowest := make([]float32, count)
	for fore := 0; fore < spriteLevels; fore++ {
		next := 0
		for _, costs := range parts {
			for line := 0; line < 4; line++ {
				for start := 0; start < 8; start += unit {
					var sums [2][spriteLevels]float32
					for x := start; x < start+unit; x++ {
						for level := range sums[0] {
							sums[(x-start)/step][level] += costs[line][x][fore][level]
						}
					}
					for level := 0; level < spriteLevels; level++ {
						units[next][level][noHires] = sums[0][level] + sums[1][level]
						for hi := 0; hi < noHires; hi++ {
							if banned[fore][hi] {
								units[next][level][hi] = units[next][level][noHires]
								continue
							}
							units[next][level][hi] = min(sums[0][level], sums[0][hi]) + min(sums[1][level], sums[1][hi])
						}
					}
					next++
				}
			}
		}
		for back := 0; back < spriteLevels; back++ {
			if banned[fore][back] {
				continue
			}
			gap := float32(0)
			var hires [8]float32
			for number := range units {
				gap += units[number][back][noHires]
				for hi := range hires {
					hires[hi] += units[number][back][hi]
				}
			}
			table.gap = min(table.gap, gap)
			for hi := range hires {
				table.hires[hi] = min(table.hires[hi], hires[hi])
			}
		}
		for shared, pair := range pairs {
			for own := 0; own < spriteLevels; own++ {
				for hi := 0; hi <= noHires; hi++ {
					for number := range units {
						best := float32(math.MaxFloat32)
						for _, level := range [3]int{pair[0], own, pair[1]} {
							if !banned[fore][level] {
								best = min(best, units[number][level][hi])
							}
						}
						lowest[number] = best
					}
					for back := 0; back < spriteLevels; back++ {
						if banned[fore][back] {
							continue
						}
						total := float32(0)
						for number := range units {
							total += min(units[number][back][hi], lowest[number])
						}
						if hi == noHires {
							table.multi[shared][own] = min(table.multi[shared][own], total)
						} else {
							table.stack[shared][own][hi] = min(table.stack[shared][own][hi], total)
						}
					}
				}
			}
		}
	}
}

func columnTables(fitter *tallFitter) *[halfColumns][2]cellTable {
	result := &[halfColumns][2]cellTable{}
	var solved []int
	for cell := 0; cell < fitter.solvedCells(); cell++ {
		if !fitter.study.copiedCell(cell) {
			solved = append(solved, cell)
		}
	}
	cells := make([][2]cellTable, len(solved))
	parallel(len(cells), func(number int) {
		cell := solved[number]
		parts := fitter.cellParts(cell)
		for width, unit := range []int{2, 4} {
			cells[number][width].fill(&fitter.layout.banned, parts, unit)
		}
	})
	for number := range cells {
		column := min(solved[number]%bandCells, bandCells-1-solved[number]%bandCells)
		for width := range result[column] {
			total, add := &result[column][width], &cells[number][width]
			total.gap += add.gap
			for own := range total.hires {
				total.hires[own] += add.hires[own]
				for shared := range total.multi {
					total.multi[shared][own] += add.multi[shared][own]
					for hi := range total.stack[shared][own] {
						total.stack[shared][own][hi] += add.stack[shared][own][hi]
					}
				}
			}
		}
	}
	return result
}

type pieceChoice struct {
	cost    float32
	own, hi int
}

type pieceTable [halfColumns][7][sharedCount]pieceChoice

func pieceCosts(tables *[halfColumns][2]cellTable) *pieceTable {
	result := &pieceTable{}
	for column := 0; column < halfColumns; column++ {
		for number, kind := range pieceKinds {
			width := 0
			if kind.expand {
				width = 1
			}
			for shared := 0; shared < sharedCount; shared++ {
				best := pieceChoice{cost: math.MaxFloat32}
				if column+kind.columns() <= halfColumns {
					columns := tables[column : column+kind.columns()]
					consider := func(own, hi int, value func(table *cellTable) float32) {
						total := float32(0)
						for index := range columns {
							total += value(&columns[index][width])
						}
						if total < best.cost {
							best = pieceChoice{cost: total, own: own, hi: hi}
						}
					}
					switch {
					case kind.multi && kind.hires:
						for own := 0; own < spriteLevels; own++ {
							for hi := 0; hi < spriteLevels; hi++ {
								consider(own, hi, func(table *cellTable) float32 { return table.stack[shared][own][hi] })
							}
						}
					case kind.multi:
						for own := 0; own < spriteLevels; own++ {
							consider(own, 0, func(table *cellTable) float32 { return table.multi[shared][own] })
						}
					case kind.hires:
						for hi := 0; hi < spriteLevels; hi++ {
							consider(0, hi, func(table *cellTable) float32 { return table.hires[hi] })
						}
					default:
						consider(0, 0, func(table *cellTable) float32 { return table.gap })
					}
				}
				result[column][number][shared] = best
			}
		}
	}
	return result
}

func assemble1D(cost func(column, kind int) float32) (float32, []spritePiece) {
	var total [halfColumns + 1][halfSprites + 1]float32
	var from [halfColumns + 1][halfSprites + 1]struct{ column, sprites, kind int }
	for column := range total {
		for sprites := range total[column] {
			total[column][sprites] = math.MaxFloat32
		}
	}
	total[0][0] = 0
	for column := 0; column < halfColumns; column++ {
		for sprites := 0; sprites <= halfSprites; sprites++ {
			if total[column][sprites] == math.MaxFloat32 {
				continue
			}
			for number, kind := range pieceKinds {
				end, used := column+kind.columns(), sprites+kind.sprites()
				if end > halfColumns || used > halfSprites {
					continue
				}
				if value := total[column][sprites] + cost(column, number); value < total[end][used] {
					total[end][used] = value
					from[end][used] = struct{ column, sprites, kind int }{column, sprites, number}
				}
			}
		}
	}
	best := 0
	for sprites := range total[halfColumns] {
		if total[halfColumns][sprites] < total[halfColumns][best] {
			best = sprites
		}
	}
	var pieces []spritePiece
	for column, sprites := halfColumns, best; column > 0; {
		step := from[column][sprites]
		if step.kind > 0 {
			pieces = append(pieces, spritePiece{Column: step.column, Kind: pieceKinds[step.kind].name})
		}
		column, sprites = step.column, step.sprites
	}
	slices.Reverse(pieces)
	return total[halfColumns][best], pieces
}

type bankChoice struct {
	Cost    float32       `json:"cost"`
	Own     [8]int        `json:"own"`
	Pieces  []spritePiece `json:"pieces"`
	Shared  [2]int        `json:"shared"`
	setting int
}

type layoutCandidate struct {
	Banks [2]bankChoice `json:"banks"`
	Name  string        `json:"name"`
}

func chosenColours(table *pieceTable, shared int, pieces []spritePiece, cost float32) bankChoice {
	result := bankChoice{Cost: cost, Pieces: pieces, Shared: sharedPairs()[shared], setting: shared}
	next := 0
	add := func(level int) {
		result.Own[next], result.Own[next+halfSprites] = level, level
		next++
	}
	for _, piece := range pieces {
		kind := kindNamed(piece.Kind)
		number := slices.IndexFunc(pieceKinds, func(each pieceKind) bool { return each.name == piece.Kind })
		choice := table[piece.Column][number][shared]
		if kind.hires {
			add(choice.hi)
		}
		if kind.multi {
			add(choice.own)
		}
	}
	return result
}

func cheapestLayouts(choices []bankChoice) []bankChoice {
	slices.SortStableFunc(choices, func(first, second bankChoice) int { return cmp.Compare(first.Cost, second.Cost) })
	var result []bankChoice
	for _, choice := range choices {
		if len(result) < layoutKept && !slices.ContainsFunc(result, func(kept bankChoice) bool { return slices.Equal(kept.Pieces, choice.Pieces) }) {
			result = append(result, choice)
		}
	}
	return result
}

func searchLayouts(tables [2]*pieceTable) []layoutCandidate {
	var separate [2][]bankChoice
	for bank, table := range tables {
		var choices []bankChoice
		for shared := 0; shared < sharedCount; shared++ {
			cost, pieces := assemble1D(func(column, kind int) float32 { return table[column][kind][shared].cost })
			choices = append(choices, chosenColours(table, shared, pieces, cost))
		}
		separate[bank] = cheapestLayouts(choices)
	}
	joint := make([]bankChoice, sharedCount*sharedCount)
	parallel(len(joint), func(number int) {
		first, second := number/sharedCount, number%sharedCount
		cost, pieces := assemble1D(func(column, kind int) float32 {
			return tables[0][column][kind][first].cost + tables[1][column][kind][second].cost
		})
		joint[number] = bankChoice{Cost: cost, Pieces: pieces, setting: number}
	})
	var result []layoutCandidate
	for index, choice := range cheapestLayouts(joint) {
		candidate := layoutCandidate{Name: fmt.Sprintf("shared %d", index+1)}
		for bank, shared := range []int{choice.setting / sharedCount, choice.setting % sharedCount} {
			candidate.Banks[bank] = chosenColours(tables[bank], shared, choice.Pieces, choice.Cost)
		}
		result = append(result, candidate)
	}
	for first, one := range separate[0][:min(2, len(separate[0]))] {
		for second, two := range separate[1][:min(2, len(separate[1]))] {
			if !slices.Equal(one.Pieces, two.Pieces) {
				result = append(result, layoutCandidate{Banks: [2]bankChoice{one, two}, Name: fmt.Sprintf("own %d/%d", first+1, second+1)})
			}
		}
	}
	fmt.Printf("cost: best shared layout %.1f, best separate layouts %.1f\n", result[0].Banks[0].Cost, separate[0][0].Cost+separate[1][0].Cost)
	return result
}

func describePieces(choice bankChoice) string {
	result := fmt.Sprintf("common %v", choice.Shared)
	next := 0
	for _, piece := range choice.Pieces {
		result += fmt.Sprintf(", %d:%s", piece.Column+1, piece.Kind)
		for sprite := 0; sprite < kindNamed(piece.Kind).sprites(); sprite++ {
			result += fmt.Sprintf(" %d", choice.Own[next])
			next++
		}
	}
	return result
}

func colourGaps(pictures splitLevels) (int, int) {
	first, second := 0, 0
	for _, frames := range pictures {
		for _, picture := range frames {
			for index, level := range picture {
				for _, step := range []int{1, imageSize} {
					if step == 1 && index%imageSize == imageSize-1 || index+step >= len(picture) {
						continue
					}
					if gap := ringDistance(level, picture[index+step]); gap > 1 {
						first++
						if gap > 2 {
							second++
						}
					}
				}
			}
		}
	}
	return first / 6, second / 6
}

type layoutResult struct {
	Pictures splitLevels `json:"pictures"`
	Score    float64     `json:"score"`
	Split    tunedSplit  `json:"split"`
}

func candidatesPath(segment int) string {
	return fmt.Sprintf("build/ysplit_candidates_segment%d.json", segment)
}

func resultPath(segment, number int) string {
	return fmt.Sprintf("build/ysplit_result_segment%d_%d.json", segment, number)
}

func readJSON(path string, target any) {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		panic(err)
	}
}

func writeJSON(path string, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		panic(err)
	}
}

func loadedSegment(segment int) (*bandStudy, *ysplitPlan, []ysplitLayout) {
	truth := &bandStudy{bands: 8, cellColors: 2, segment: segment}
	truth.load()
	layouts := knownSplits(truth.phase, segment, 50, true).Layouts
	plan := newSplitSearch(truth.phase, segment, 0.5, true).plan(stateOf(layouts))
	plan.Segment = segment
	return truth, plan, layouts
}

func searchSegment(segment int) {
	started := time.Now()
	truth, plan, _ := loadedSegment(segment)
	var tables [2]*pieceTable
	fitChosen(truth, plan, blendWeight(), func(fitter *tallFitter, bank int) tallColours {
		tables[bank] = pieceCosts(columnTables(fitter))
		return fitter.layout.initial[bank]
	})
	builtIn := layoutCandidate{Name: "built-in"}
	for bank, table := range tables {
		builtIn.Banks[bank] = builtInColours(table, builtInPieces(truth))
	}
	candidates := append([]layoutCandidate{builtIn}, searchLayouts(tables)...)
	writeJSON(candidatesPath(segment), candidates)
	for number, candidate := range candidates {
		os.Remove(resultPath(segment, number))
		if number > 0 {
			for bank, choice := range candidate.Banks {
				fmt.Printf("%d %-9s bitmap %d: %s\n", number, candidate.Name, bank+1, describePieces(choice))
			}
		}
	}
	fmt.Printf("segment %d: %d candidates, searched (%.1fs)\n", segment, len(candidates), time.Since(started).Seconds())
}

func builtInPieces(study *bandStudy) []spritePiece {
	switch {
	case study.paired():
		return []spritePiece{{Column: 0, Kind: "wide stack"}, {Column: 6, Kind: "wide stack"}}
	case study.symmetric():
		return []spritePiece{{Column: 0, Kind: "multi"}, {Column: 3, Kind: "wide multi"}, {Column: 9, Kind: "stack"}}
	}
	return []spritePiece{{Column: 0, Kind: "multi"}, {Column: 3, Kind: "multi"}, {Column: 6, Kind: "multi"}, {Column: 9, Kind: "multi"}}
}

func builtInColours(table *pieceTable, pieces []spritePiece) bankChoice {
	best := bankChoice{Cost: math.MaxFloat32}
	for shared := 0; shared < sharedCount; shared++ {
		cost := float32(0)
		for _, piece := range pieces {
			cost += table[piece.Column][slices.IndexFunc(pieceKinds, func(each pieceKind) bool { return each.name == piece.Kind })][shared].cost
		}
		if cost < best.Cost {
			best = chosenColours(table, shared, pieces, cost)
		}
	}
	return best
}

func scoreCandidate(segment, number int) {
	started := time.Now()
	truth, plan, layouts := loadedSegment(segment)
	var candidates []layoutCandidate
	readJSON(candidatesPath(segment), &candidates)
	candidate := candidates[number]
	split := tunedSplit{Blend: blendWeight(), Layouts: layouts, Smooth: true}
	split.Pieces = [][]spritePiece{candidate.Banks[0].Pieces, candidate.Banks[1].Pieces}
	for bank, choice := range candidate.Banks {
		split.Colours.Own[bank], split.Colours.Shared[bank] = choice.Own, choice.Shared
	}
	fit, _ := split.fit(truth)
	measures := perceive(truth, fit.pictures, plan)
	writeJSON(resultPath(segment, number), layoutResult{Pictures: fit.pictures, Score: measures.score(), Split: split})
	_, largest := stuckSizes(sequenceOf(fit.pictures), seamLines(plan))
	first, second := colourGaps(fit.pictures)
	fmt.Printf("segment %d %d %-9s score %.3f error %.3f stuck %.2f%% largest %d gaps>1 %d gaps>2 %d rotation %.4f (%.1fs)\n", segment, number, candidate.Name, measures.score(), measures[measureTone], measures[measureStuck], largest, first, second, measures[measureRotation], time.Since(started).Seconds())
}

func bestResult(segment int) (int, layoutResult) {
	var candidates []layoutCandidate
	readJSON(candidatesPath(segment), &candidates)
	best, result := -1, layoutResult{}
	for number := range candidates {
		var each layoutResult
		readJSON(resultPath(segment, number), &each)
		if best < 0 || each.Score < result.Score {
			best, result = number, each
		}
	}
	return best, result
}

func saveBestLayouts() {
	tuned := map[int]tunedSplit{}
	var rows []viewerRow
	for segment := 1; segment <= 4; segment++ {
		number, result := bestResult(segment)
		tuned[segment] = result.Split
		var builtIn layoutResult
		readJSON(resultPath(segment, 0), &builtIn)
		truth, plan, _ := loadedSegment(segment)
		row := viewerRowOf(fmt.Sprintf("segment %d", segment), truth)
		row.add("built-in sprite layout", truth, plan, builtIn.Pictures)
		row.add("best sprite layout", truth, plan, result.Pictures)
		rows = append(rows, row)
		fmt.Printf("segment %d: candidate %d, score %.3f (built-in %.3f)\n", segment, number, result.Score, builtIn.Score)
	}
	writeTunedSplits(tuned)
	if err := writeViewer("build/split_layouts.html", rows); err != nil {
		panic(err)
	}
}

func runYSplitLayout() {
	os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	os.Setenv("RIPPLE_RS_ORDER", "0")
	segment := studySetting("RIPPLE_RS_SEGMENT", 2)
	switch {
	case studySetting("RIPPLE_YSPLIT_SAVE", 0) == 1:
		saveBestLayouts()
	case os.Getenv("RIPPLE_YSPLIT_PICK") != "":
		scoreCandidate(segment, studySetting("RIPPLE_YSPLIT_PICK", 0))
	default:
		searchSegment(segment)
	}
}
