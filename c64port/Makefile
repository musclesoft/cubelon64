.PHONY: all ca65 clean validate run

# Default: Use the new custom assembler with inline assertions
# Use 'make ca65' to check that ca65 still accepts the sources

TARGET = cubelon64
BUILD_DIR = build
SRC_DIR = src

# Default target: new assembler
all: $(SRC_DIR)/all.s | $(BUILD_DIR)
	go run -C ../asm . -C ../c64port/c64.cfg -o ../c64port/$(BUILD_DIR)/$(TARGET).prg ../c64port/$(SRC_DIR)/all.s

$(BUILD_DIR):
	mkdir -p $(BUILD_DIR)

clean:
	rm -rf $(BUILD_DIR)


validate: all ca65
	go run -C ../emulator run_cubelon.go assertions.go motion_analyzer.go -validate ../c64port/$(BUILD_DIR)/$(TARGET).prg

run: all
	go run -C ../emulator run_cubelon.go assertions.go motion_analyzer.go -c64 ../c64port/$(BUILD_DIR)/$(TARGET).prg

# The sources stay valid for ca65: assembling them with it catches what the custom assembler lets through
ca65: $(SRC_DIR)/all.s | $(BUILD_DIR)
	ca65 -t c64 -I $(SRC_DIR) -o $(BUILD_DIR)/all.o $(SRC_DIR)/all.s
