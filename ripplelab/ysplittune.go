package main

import (
	"encoding/json"
	"os"
	"strconv"
)

const (
	tunedPath = "build/ysplit_tuned.json"
)

type tunedColours struct {
	Own    [2][8]int `json:"own"`
	Shared [2][2]int `json:"shared"`
}

type tunedSplit struct {
	Blend   float64         `json:"blend"`
	Colours tunedColours    `json:"colours"`
	Layouts []ysplitLayout  `json:"layouts"`
	Pieces  [][]spritePiece `json:"pieces,omitempty"`
	Smooth  bool            `json:"smooth"`
}

func (split tunedSplit) fit(truth *bandStudy) (tallFit, *ysplitPlan) {
	study := *truth
	study.pieces = split.Pieces
	truth = &study
	plan := newSplitSearch(truth.phase, truth.segment, 0.5, true).plan(stateOf(split.Layouts))
	plan.Segment = truth.segment
	var colours [2]tallColours
	for bank := range colours {
		colours[bank] = tallColours{own: split.Colours.Own[bank], shared: split.Colours.Shared[bank]}
	}
	if split.Smooth {
		os.Setenv("RIPPLE_RS_ORDER", strconv.Itoa(studySetting("RIPPLE_YSPLIT_ORDER", 0)))
		fit := smoothPixels(truth, plan, fitBlended(truth, plan, &colours, split.Blend))
		fit.stored.requireFolded(fit.underlay)
		return fit, plan
	}
	return fitBlended(truth, plan, &colours, split.Blend), plan
}

func defaultFit(truth *bandStudy) (tallFit, *ysplitPlan) {
	plan := knownSplits(truth.phase, truth.segment, 50, true)
	plan.Segment = truth.segment
	return bestFit(truth, plan), plan
}

func chosenFit(truth *bandStudy) (tallFit, *ysplitPlan) {
	if studySetting("RIPPLE_YSPLIT_TUNED", 0) == 1 {
		return readTunedSplits()[truth.segment].fit(truth)
	}
	return defaultFit(truth)
}

func readTunedSplits() map[int]tunedSplit {
	data, err := os.ReadFile(tunedPath)
	if err != nil {
		panic(err)
	}
	var result map[int]tunedSplit
	if err := json.Unmarshal(data, &result); err != nil {
		panic(err)
	}
	return result
}

func writeTunedSplits(splits map[int]tunedSplit) {
	data, err := json.Marshal(splits)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(tunedPath, data, 0o644); err != nil {
		panic(err)
	}
}

func scrollError(search *splitSearch, state searchState) float64 {
	buffer := &searchBuffer{target: make([]float64, 2*imageSize*imageSize)}
	still, moving := *search, *search
	still.flicker, moving.flicker = 0, 1
	return moving.cost(&state, buffer) - still.cost(&state, buffer)
}
