package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	codeOrigin   = 0x0800
	linkerConfig = `MEMORY {
    ZP: start = $0002, size = $00FE, type = rw;
    CODE: start = $0800, size = $3800, type = ro, file = %O;
}
SEGMENTS {
    ZEROPAGE: load = ZP, type = zp;
    CODE: load = CODE, type = ro;
    RODATA: load = CODE, type = ro;
}
`
)

type program struct {
	code    []byte
	symbols map[string]uint16
}

func assemble(source string, layout map[string]int) (*program, error) {
	directory, err := os.MkdirTemp("", "ripplelab")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	if err := os.WriteFile(filepath.Join(directory, "layout.inc"), []byte(layoutInclude(layout)), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(directory, "link.cfg"), []byte(linkerConfig), 0o644); err != nil {
		return nil, err
	}
	object := filepath.Join(directory, "kernel.o")
	binary := filepath.Join(directory, "kernel.bin")
	labels := filepath.Join(directory, "labels.txt")
	if output, err := exec.Command("ca65", "-I", directory, "-o", object, source).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ca65: %v\n%s", err, output)
	}
	if output, err := exec.Command("ld65", "-C", filepath.Join(directory, "link.cfg"), "-o", binary, "-Ln", labels, object).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ld65: %v\n%s", err, output)
	}
	code, err := os.ReadFile(binary)
	if err != nil {
		return nil, err
	}
	symbols, err := readLabels(labels)
	if err != nil {
		return nil, err
	}
	return &program{code: code, symbols: symbols}, nil
}

func layoutInclude(layout map[string]int) string {
	names := make([]string, 0, len(layout))
	for name := range layout {
		names = append(names, name)
	}
	sort.Strings(names)
	var text strings.Builder
	for _, name := range names {
		fmt.Fprintf(&text, "%s = $%04X\n", name, layout[name])
	}
	return text.String()
}

func readLabels(path string) (map[string]uint16, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	symbols := map[string]uint16{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 || fields[0] != "al" {
			continue
		}
		address, err := strconv.ParseUint(fields[1], 16, 16)
		if err != nil {
			return nil, err
		}
		symbols[strings.TrimPrefix(fields[2], ".")] = uint16(address)
	}
	return symbols, scanner.Err()
}
