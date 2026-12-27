package main

const linkNodes = imageSize * imageSize

type spriteLinks struct {
	linked []bool
	parent []int
	study  *bandStudy
}

func newSpriteLinks(study *bandStudy, plan *ysplitPlan, maps [][]int, underlay *spriteUnderlay, bank int) *spriteLinks {
	links := &spriteLinks{linked: make([]bool, linkNodes), parent: make([]int, linkNodes), study: study}
	for node := range links.parent {
		links.parent[node] = node
	}
	layout := layoutSprites(plan)
	lines := [3]int{}
	for frame := range lines {
		lines[frame] = plan.Layouts[frame].P
	}
	var joined []int
	for index := range layout.quads[0] {
		var rows []int
		for frame := range lines {
			height, quad := layout.heights[frame][index], layout.quads[frame][index]
			for at := max(lines[frame], 0); at < min(lines[frame]+height, imageSize); at++ {
				rows = append(rows, (maps[frame][at]/imageSize*imageSize+2*quad)/2)
				break
			}
			lines[frame] += height
		}
		for _, row := range rows {
			for x := 0; x < imageSize; x++ {
				first, other := links.node(rows[0], x), links.node(row, x)
				if first/imageSize != other/imageSize {
					joined = append(joined, first)
				}
				links.join(first, other)
			}
		}
	}
	for sprite := 0; sprite < 8; sprite++ {
		shape := underlay.spriteShape(bank, sprite)
		if shape.unused {
			continue
		}
		for row := 0; row < imageSize; row++ {
			for x := shape.x; x < shape.x+shape.width(); x++ {
				corner := x - (x-shape.x)%shape.pixelWidth()
				links.join(links.node(row, corner), links.node(row, x))
			}
		}
	}
	for _, node := range joined {
		links.linked[links.find(node)] = true
	}
	return links
}

func (links *spriteLinks) canonical(row, x int) (int, int) {
	const kept = (stripColumn + 1) * 8
	mirror := func() {
		if links.study.leftRightFolded() && x >= kept {
			x = imageSize - 1 - x
		}
	}
	mirror()
	if links.study.folded() && row >= imageSize/4 && row < imageSize/2 {
		row, x = imageSize/2-1-row, imageSize-1-x
		mirror()
	}
	return row, x
}

func (links *spriteLinks) node(row, x int) int {
	row, x = links.canonical(row, x)
	return row*imageSize + x
}

func (links *spriteLinks) find(node int) int {
	for links.parent[node] != node {
		links.parent[node] = links.parent[links.parent[node]]
		node = links.parent[node]
	}
	return node
}

func (links *spriteLinks) join(first, second int) {
	links.parent[links.find(first)] = links.find(second)
}

func (links *spriteLinks) root(pixel int) (int, int, bool) {
	row, x := links.canonical(pixel/imageSize/2, pixel%imageSize)
	root := links.find(row*imageSize + x)
	return root, x, links.linked[root]
}

func (underlay *spriteUnderlay) linkedGroups(bank int, variables []*smoothVariable, links *spriteLinks) []*spriteGroup {
	var groups []*spriteGroup
	found := map[[2]int]*spriteGroup{}
	for _, variable := range variables {
		root, x, _ := links.root(variable.pixel)
		for sprite := 0; sprite < 8; sprite++ {
			shape := underlay.spriteShape(bank, sprite)
			if shape.unused || x < shape.x || x >= shape.x+shape.width() || underlay.stackedUnder(bank, sprite) {
				continue
			}
			key := [2]int{min(sprite, underlay.mirrorPartner(sprite)), root}
			group := found[key]
			if group == nil {
				group = &spriteGroup{corner: root % imageSize, sprite: sprite}
				found[key], groups = group, append(groups, group)
			}
			group.pixels = append(group.pixels, variable)
		}
	}
	return groups
}

func joinFrames(uses []*spriteUse) []*spriteUse {
	var result []*spriteUse
	joined := map[[2]int]*spriteUse{}
	for _, use := range uses {
		key := [2]int{use.column, use.sprite}
		target := joined[key]
		if target != nil && target.accepts(use) {
			target.frames = append(target.frames, use.frames...)
			for pixel, shown := range use.shown {
				if shown {
					target.codes[pixel], target.shown[pixel] = use.codes[pixel], true
				}
			}
			continue
		}
		joined[key] = use
		result = append(result, use)
	}
	return result
}

func (use *spriteUse) accepts(other *spriteUse) bool {
	for pixel, shown := range other.shown {
		if shown && use.shown[pixel] && use.codes[pixel] != other.codes[pixel] {
			return false
		}
	}
	return true
}
