package main

var (
	symmetricColours = [2][spriteSources]int{{5, 0, 0, 6}, {4, 2, 4, 5}}
	symmetricShared  = [2][2]int{{7, 3}, {0, 1}}
	symmetricSources = [spriteSources]layoutSprite{
		{x: 72},
		{multi: true, x: 72},
		{expand: true, multi: true, x: 24},
		{multi: true, x: 0},
	}
)

func (study *bandStudy) buildChosenUnderlay() (*spriteUnderlay, [2][]int) {
	const area, frames = imageSize * imageSize, 3
	fit := fitTall(study, &ysplitPlan{Layouts: make([]ysplitLayout, frames), Phase: study.phase, Segment: study.segment}, nil)
	var levels [2][]int
	for bank := range levels {
		study.bits[bank] = fit.stored.bits[bank][:area]
		study.fore[bank], study.back[bank] = fit.stored.fore[bank], fit.stored.back[bank]
		if fit.underlay.layout == nil {
			fit.underlay.codes[bank] = fit.underlay.codes[bank][:area]
		} else {
			for sprite, codes := range fit.underlay.layout.codes[bank] {
				fit.underlay.layout.codes[bank][sprite] = codes[:area]
			}
		}
		levels[bank] = fit.pictures[bank][1]
	}
	return fit.underlay, levels
}

func (study *bandStudy) symmetric() bool {
	return study.segment == 3 && studySetting("RIPPLE_RS_SYMMETRIC", 1) == 1
}
