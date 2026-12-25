package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
)

const knownLayoutsPath = "ysplit_layouts.json"

var knownLayouts sync.Mutex

func knownSplits(truth []float64, segment, percent int, second bool) *ysplitPlan {
	bitmaps := 1
	if second {
		bitmaps = 2
	}
	key := fmt.Sprintf("segment %d, %d bitmaps, flicker %d%%", segment, bitmaps, percent)
	flicker := float64(percent) / 100
	if layouts, found := readKnownLayouts()[key]; found && studySetting("RIPPLE_YSPLIT_SEARCH", 0) == 0 {
		return newSplitSearch(truth, segment, flicker, second).plan(stateOf(layouts))
	}
	plan, _ := searchSplits(truth, segment, flicker, second)
	storeKnownLayouts(key, plan.Layouts)
	return plan
}

func readKnownLayouts() map[string][]ysplitLayout {
	knownLayouts.Lock()
	defer knownLayouts.Unlock()
	return loadKnownLayouts()
}

func loadKnownLayouts() map[string][]ysplitLayout {
	result := map[string][]ysplitLayout{}
	data, err := os.ReadFile(knownLayoutsPath)
	if errors.Is(err, fs.ErrNotExist) {
		return result
	}
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(data, &result); err != nil {
		panic(err)
	}
	return result
}

func storeKnownLayouts(key string, layouts []ysplitLayout) {
	knownLayouts.Lock()
	defer knownLayouts.Unlock()
	all := loadKnownLayouts()
	all[key] = layouts
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(knownLayoutsPath, append(data, '\n'), 0o644); err != nil {
		panic(err)
	}
}

func stateOf(layouts []ysplitLayout) searchState {
	var state searchState
	for frame, layout := range layouts {
		state[frame].start = int8(layout.P)
		for _, cut := range layout.Cuts {
			state[frame].cuts[cut.Row] = int8(cut.D)
		}
	}
	return state
}
