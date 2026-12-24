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
	case "banddecoder":
		runBandDecoder()
	case "banddemo":
		runBandDemo()
	case "bandlayout":
		runBandLayout()
	case "bandprg":
		runBandPRG()
	case "ripplebands":
		runBandStudy()
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: go run -C ripplelab . banddemo|bandlayout|bandprg|banddecoder|ripplebands")
	os.Exit(1)
}
