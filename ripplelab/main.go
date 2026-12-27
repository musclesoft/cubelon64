package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "banddemo":
		runBandDemo()
	case "bandprg":
		runBandPRG()
	case "ripplebands":
		runBandStudy()
	case "ysplitkernel":
		runYSplitKernel()
	case "ysplitlayout":
		runYSplitLayout()
	case "ysplitstudy":
		runYSplitStudy()
	case "ysplittest":
		runYSplitTest()
	case "ysplitviewer":
		runYSplitViewer()
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: go run -C ripplelab . banddemo|bandprg|ripplebands|ysplitkernel|ysplitlayout|ysplitstudy|ysplittest|ysplitviewer")
	os.Exit(1)
}
