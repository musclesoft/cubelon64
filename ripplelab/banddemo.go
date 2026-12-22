package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
)

const (
	demoConsts       = 0x0300
	demoFadeStart    = 261
	demoBlackCall    = 289
	demoSegmentCalls = 320
	demoFirstPieces  = 6
	demoLaterPieces  = 2
)

type demoSegment struct {
	index    int
	levels   [2][]int
	memory   []byte
	study    *bandStudy
	underlay *spriteUnderlay
}

type demoStream struct {
	destination int
	packed      []byte
	source      int
	size        int
}

func runBandDemo() {
	if os.Getenv("RIPPLE_RS_SPRITEROWS") == "" {
		os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	}
	var segments []*demoSegment
	for number := 1; number <= 4; number++ {
		study := &bandStudy{bands: 8, cellColors: 2, segment: number}
		study.load()
		underlay, levels := study.buildUnderlay()
		fmt.Printf("segment %d with sprite underlay: %s\n", number, study.score(levels))
		memory := make([]byte, 0x10000)
		study.placeBanks(memory, underlay)
		segments = append(segments, &demoSegment{index: number - 1, study: study, underlay: underlay, levels: levels, memory: memory})
	}
	streams := make([][]demoStream, 4)
	for _, segment := range segments {
		streams[segment.index] = segment.streams()
	}
	codeEnd := 0x1000
	var built *program
	for pass := 0; pass < 2; pass++ {
		if pass == 1 {
			codeEnd = codeOrigin + len(built.code)
			if codeEnd > 0x3000 {
				panic(fmt.Sprintf("code ends at $%04X", codeEnd))
			}
		}
		regions := [][2]int{{codeEnd, 0x4000}, {0x4400, 0x6000}, {0x8000, 0xC000}, {0xC400, 0xE000}}
		for _, list := range streams {
			for index := range list {
				list[index].source = 0
			}
		}
		demoPlaceResident(streams[0])
		demoPlace(streams, regions)
		source := demoSource(segments, streams)
		if err := os.WriteFile("build/band_demo.s", []byte(source), 0o644); err != nil {
			panic(err)
		}
		var err error
		built, err = assemble("build/band_demo.s", map[string]int{})
		if err != nil {
			panic(err)
		}
	}
	memory := make([]byte, 0x10000)
	copy(memory[codeOrigin:], built.code)
	total := 0
	for _, list := range streams {
		for _, stream := range list {
			copy(memory[stream.source:], stream.packed)
			total += len(stream.packed)
		}
	}
	fmt.Printf("code %d bytes ($0800-$%04X), packs of all segments %d bytes\n", len(built.code), codeOrigin+len(built.code)-1, total)
	path := "build/ripple_bands.prg"
	if err := os.WriteFile(path, append([]byte{0x01, 0x08}, memory[0x0801:0xFF40]...), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", path, 0xFF40-0x0801+2)
	verifyBandDemo(memory, built.symbols, segments, streams)
}

func (segment *demoSegment) streams() []demoStream {
	var result []demoStream
	add := func(destination int, data []byte) {
		packed := lz4Compress(data)
		lz4Decompress(packed, len(data))
		result = append(result, demoStream{destination: destination, packed: packed, size: len(data)})
	}
	add(-1, segment.indices(0))
	add(-2, segment.indices(1))
	for _, base := range []int{bandBankA, bandBankB} {
		bitmap := segment.memory[base+bandBitmapOffset : base+bandBitmapOffset+8000]
		pieces := demoLaterPieces
		if segment.index == 0 {
			pieces = demoFirstPieces
		}
		for piece := 0; piece < pieces; piece++ {
			from, to := piece*len(bitmap)/pieces, (piece+1)*len(bitmap)/pieces
			add(base+bandBitmapOffset+from, bitmap[from:to])
		}
	}
	return result
}

func (segment *demoSegment) indices(bank int) []byte {
	result := make([]byte, bandCells*bandCells)
	for cell := range result {
		result[cell] = byte(segment.study.fore[bank][cell]*8 + segment.study.back[bank][cell])
	}
	return result
}

func (segment *demoSegment) constants() []int {
	underlay := segment.underlay
	values := []int{underlay.shared[0][0], underlay.shared[1][0], underlay.shared[0][1], underlay.shared[1][1]}
	values = append(values, underlay.own[0][:]...)
	return append(values, underlay.own[1][:]...)
}

func demoPlaceResident(streams []demoStream) {
	type host struct{ start, size, used, firstReader int }
	var hosts []*host
	for number, stream := range streams {
		if stream.destination > 0 {
			hosts = append(hosts, &host{stream.destination, stream.size, 0, number})
		}
	}
	hosts = append(hosts, &host{bandBankA, 1024, 0, len(streams)}, &host{bandBankB, 1024, 0, len(streams)})
	for number := len(streams) - 1; number >= 0; number-- {
		for _, candidate := range hosts {
			if candidate.firstReader > number && candidate.used+len(streams[number].packed) <= candidate.size {
				streams[number].source = candidate.start + candidate.used
				candidate.used += len(streams[number].packed)
				break
			}
		}
	}
}

func demoPlace(streams [][]demoStream, bounds [][2]int) {
	type reference struct{ segment, stream int }
	var order []reference
	for segment := range streams {
		for stream := range streams[segment] {
			if streams[segment][stream].source == 0 {
				order = append(order, reference{segment, stream})
			}
		}
	}
	packedSize := func(item reference) int { return len(streams[item.segment][item.stream].packed) }
	sort.SliceStable(order, func(first, second int) bool { return packedSize(order[first]) > packedSize(order[second]) })
	random := rand.New(rand.NewSource(1))
	for attempt := 0; attempt < 20000; attempt++ {
		if attempt > 0 {
			random.Shuffle(len(order), func(first, second int) { order[first], order[second] = order[second], order[first] })
		}
		next := make([]int, len(bounds))
		for index, bound := range bounds {
			next[index] = bound[0]
		}
		placements := make([]int, len(order))
		fitted := true
		for position, item := range order {
			best := -1
			for index, bound := range bounds {
				room := bound[1] - next[index]
				if room >= packedSize(item) && (best < 0 || room < bounds[best][1]-next[best]) {
					best = index
				}
			}
			if best < 0 {
				fitted = false
				break
			}
			placements[position] = next[best]
			next[best] += packedSize(item)
		}
		if fitted {
			for position, item := range order {
				streams[item.segment][item.stream].source = placements[position]
			}
			return
		}
	}
	total := 0
	for _, item := range order {
		total += packedSize(item)
	}
	free := 0
	for _, bound := range bounds {
		free += bound[1] - bound[0]
	}
	panic(fmt.Sprintf("no placement of %d bytes of packs in %d free bytes", total, free))
}

var demoLumaLadder = [9][2]int{{0, 0}, {9, 6}, {11, 2}, {4, 8}, {12, 14}, {10, 5}, {15, 3}, {13, 7}, {1, 1}}

func demoColourLuma(colour int) float64 {
	rgb := peptoColours[colour]
	return 0.299*rgb[0] + 0.587*rgb[1] + 0.114*rgb[2]
}

func demoFadePalette() [9][8]int {
	var result [9][8]int
	for level := 0; level <= 8; level++ {
		lit := 7 - level
		first := 4 - (lit-1)/2
		if lit%2 == 0 {
			first = 4 - lit/2 + 1
		}
		brightness := math.Max(0, 1-float64(level)/10)
		for entry := 0; entry < 8; entry++ {
			knot := 0
			if position := entry - first + 1; lit > 0 && position >= 1 && position <= lit {
				knot = min(position, lit+1-position)
			}
			wanted := demoColourLuma(uphillColours[knot]) * brightness
			nearest := 0
			for step := range demoLumaLadder {
				if math.Abs(demoColourLuma(demoLumaLadder[step][0])-wanted) < math.Abs(demoColourLuma(demoLumaLadder[nearest][0])-wanted) {
					nearest = step
				}
			}
			side := 0
			if entry > 4 {
				side = 1
			}
			result[level][entry] = demoLumaLadder[nearest][side]
		}
	}
	return result
}

func demoSource(segments []*demoSegment, streams [][]demoStream) string {
	var source strings.Builder
	emit := func(format string, arguments ...any) {
		fmt.Fprintf(&source, format+"\n", arguments...)
	}
	emit(".zeropage")
	emit(".exportzp step, framecount, remapflag, target, calll, callh, seg, mode, shown, build, decodeflag, vstep, vshown")
	for _, name := range []string{"step", "phase", "remapflag", "target", "rot", "bankx", "bank8", "rows", "framecount", "tmp", "value", "fbase", "fcount", "calll", "callh", "seg", "mode", "shown", "build", "decodeflag", "vstep", "vshown", "srot", "sbankx", "sbank8", "lnext", "trans", "tlevel", "tstep", "trstep", "savex", "streamleft", "qlow", "qhigh", "tok", "cnt"} {
		emit("%s: .res 1", name)
	}
	for _, name := range []string{"idp", "scp", "irqnext", "dp", "lsrc", "lend", "ldst", "cs", "cd", "len", "moff"} {
		emit("%s: .res 2", name)
	}
	emit("TAB = $0200\nHI8 = $0240\nLO8 = $0248\nSH0 = $%04X\nSH1 = $%04X\nOWN = $%04X\nSCREENA = $%04X\nSCREENB = $%04X\nPTRA = SCREENA + $3F8\nPTRB = SCREENB + $3F8", demoConsts, demoConsts+2, demoConsts+4, bandBankA, bandBankB)
	emit(".export start, mainloop, remapstep, irqframe, indexa, indexb, decodedone")
	emit(".code\n.byte 0\n.word $080D\n.word 10\n.byte $9E, \"2064\", 0\n.word 0\n.res 3")
	emit("start:\n sei\n cld\n ldx #$FF\n txs\n lda #$35\n sta $01\n lda #0\n sta $D020\n sta $D021\n sta remapflag\n sta decodeflag\n sta framecount\n sta shown\n sta build\n sta step\n sta callh\n lda #1\n sta calll\n lda #3\n sta phase\n lda #$FF\n sta seg\n lda #2\n sta mode")
	emit(" lda #$7F\n sta $DC0D\n sta $DD0D\n lda $DC0D\n lda $DD0D\n lda #$96\n sta $DD00\n lda #$08\n sta $D016\n lda #$08\n sta $D018\n lda #$2B\n sta $D011\n lda #0\n sta $D015\n lda #$FF\n sta $D017\n sta $D01B\n sta $D01C\n lda #0\n sta $D01D\n lda #$80\n sta $D010")
	for column := 0; column < 8; column++ {
		emit(" lda #%d\n sta $%04X", (88+24*column)&255, 0xD000+2*column)
	}
	emit("")
	emit(" jsr decodecore\n jsr installirq")
	emit("mainloop:\n lda remapflag\n beq @remapdone\n sei\n lda target\n ldx tlevel\n stx build\n ldx #0\n stx remapflag\n cli\n jsr remapstep\n@remapdone:\n lda decodeflag\n beq mainloop\n jsr decodesegment\n lda #0\n sta decodeflag\n jmp mainloop")
	emit("decodecore:\n lda #$30\n sta $01\n lda seg\n clc\n adc #1\n tay\n lda desccount,y\n sta streamleft\n tya\n asl\n tax\n lda descptr,x\n sta dp\n lda descptr+1,x\n sta dp+1\n ldx streamleft\n@stream:\n ldy #0\n lda (dp),y\n sta lsrc\n iny\n lda (dp),y\n sta lsrc+1\n iny\n lda (dp),y\n sta lend\n iny\n lda (dp),y\n sta lend+1\n iny\n lda (dp),y\n sta ldst\n iny\n lda (dp),y\n sta ldst+1\n clc\n lda dp\n adc #6\n sta dp\n bcc @next\n inc dp+1\n@next:\n stx savex\n jsr unlz4\n ldx savex\n dex\n bne @stream\n lda #$35\n sta $01\n lda #0\n tay\n@clear:\n sta SCREENA,y\n sta SCREENA+$100,y\n sta SCREENA+$200,y\n sta SCREENA+$300,y\n sta SCREENB,y\n sta SCREENB+$100,y\n sta SCREENB+$200,y\n sta SCREENB+$300,y\n iny\n bne @clear")
	emit(" ldy #19\n@copy:\n lda (dp),y\n sta $%04X,y\n dey\n bpl @copy\n lda #0\n sta build\n lda #0\n jsr remapstep\n lda #1\n jsr remapstep\n rts", demoConsts)
	emit("decodesegment:\n jsr decodecore\n decodedone:\n@wait:\n lda $DC06\n eor #$FF\n cmp #31\n bcc @wait\n@sync:\n lda $D011\n bpl @sync\n lda $D012\n cmp #11\n bcc @sync\n lda #2\n sta mode\n lda #<irqframe\n sta irqnext\n lda #>irqframe\n sta irqnext+1\n lda #10\n sta $D012\n lda #$AB\n sta $D011\n lda #1\n sta $D019\n sta $D01A\n rts")
	emit("unlz4:\n@token:\n lda lsrc\n cmp lend\n lda lsrc+1\n sbc lend+1\n bcc @go\n rts\n@go:\n ldy #0\n lda (lsrc),y\n sta tok\n inc lsrc\n bne @a\n inc lsrc+1\n@a:\n lsr\n lsr\n lsr\n lsr\n beq @afterlit\n cmp #15\n beq @longlit\n tax\n@lit:\n lda (lsrc),y\n sta (ldst),y\n iny\n dex\n bne @lit\n tya\n clc\n adc lsrc\n sta lsrc\n bcc @s1\n inc lsrc+1\n@s1:\n tya\n clc\n adc ldst\n sta ldst\n bcc @afterlit\n inc ldst+1\n jmp @afterlit")
	emit("@longlit:\n sta len\n lda #0\n sta len+1\n@litext:\n ldy #0\n lda (lsrc),y\n inc lsrc\n bne @b\n inc lsrc+1\n@b:\n tax\n clc\n adc len\n sta len\n bcc @c\n inc len+1\n@c:\n cpx #255\n beq @litext\n lda lsrc\n sta cs\n lda lsrc+1\n sta cs+1\n lda ldst\n sta cd\n lda ldst+1\n sta cd+1\n jsr copyrun\n lda cs\n sta lsrc\n lda cs+1\n sta lsrc+1\n lda cd\n sta ldst\n lda cd+1\n sta ldst+1")
	emit("@afterlit:\n lda lsrc\n cmp lend\n lda lsrc+1\n sbc lend+1\n bcc @havematch\n rts\n@havematch:\n ldy #0\n lda (lsrc),y\n sta moff\n iny\n lda (lsrc),y\n sta moff+1\n lda lsrc\n clc\n adc #2\n sta lsrc\n bcc @d\n inc lsrc+1\n@d:\n lda tok\n and #15\n cmp #15\n beq @longmatch\n clc\n adc #4\n tax\n sec\n lda ldst\n sbc moff\n sta cs\n lda ldst+1\n sbc moff+1\n sta cs+1\n ldy #0\n@m:\n lda (cs),y\n sta (ldst),y\n iny\n dex\n bne @m\n tya\n clc\n adc ldst\n sta ldst\n bcs @carry\n jmp @token\n@carry:\n inc ldst+1\n jmp @token")
	emit("@longmatch:\n sta len\n lda #0\n sta len+1\n@matchext:\n ldy #0\n lda (lsrc),y\n inc lsrc\n bne @e\n inc lsrc+1\n@e:\n tax\n clc\n adc len\n sta len\n bcc @f\n inc len+1\n@f:\n cpx #255\n beq @matchext\n clc\n lda len\n adc #4\n sta len\n bcc @g\n inc len+1\n@g:\n sec\n lda ldst\n sbc moff\n sta cs\n lda ldst+1\n sbc moff+1\n sta cs+1\n lda ldst\n sta cd\n lda ldst+1\n sta cd+1\n jsr copyrun\n lda cd\n sta ldst\n lda cd+1\n sta ldst+1\n jmp @token\n@finish:\n rts")
	emit("copyrun:\n ldy #0\n ldx len+1\n beq @rest\n@page:\n lda (cs),y\n sta (cd),y\n iny\n bne @page\n inc cs+1\n inc cd+1\n dex\n bne @page\n@rest:\n ldx len\n beq @done\n@byte:\n lda (cs),y\n sta (cd),y\n iny\n dex\n bne @byte\n tya\n clc\n adc cs\n sta cs\n bcc @c1\n inc cs+1\n@c1:\n tya\n clc\n adc cd\n sta cd\n bcc @done\n inc cd+1\n@done:\n rts")
	emit("remapstep:\n tax\n and #1\n sta bankx\n txa\n lsr\n and #7\n sta rot\n ldx #7\n@pal:\n txa\n clc\n adc rot\n and #7\n ora build\n tay\n lda fadepal,y\n sta LO8,x\n asl\n asl\n asl\n asl\n sta HI8,x\n dex\n bpl @pal")
	emit(" lda #7\n sta fcount\n@f:\n ldx fcount\n lda HI8,x\n sta tmp\n txa\n asl\n asl\n asl\n sta fbase\n ldy #7\n@b:\n lda LO8,y\n ora tmp\n sta value\n tya\n ora fbase\n tax\n lda value\n sta TAB,x\n dey\n bpl @b\n dec fcount\n bpl @f")
	emit(" lda bankx\n bne @bankb\n lda #<indexa\n sta idp\n lda #>indexa\n sta idp+1\n lda #<(SCREENA+8)\n sta scp\n lda #>(SCREENA+8)\n sta scp+1\n jmp @go\n@bankb:\n lda #<indexb\n sta idp\n lda #>indexb\n sta idp+1\n lda #<(SCREENB+8)\n sta scp\n lda #>(SCREENB+8)\n sta scp+1")
	emit("@go:\n lda #24\n sta rows\n@row:\n ldy #23\n@cell:\n lda (idp),y\n tax\n lda TAB,x\n sta (scp),y\n dey\n bpl @cell\n clc\n lda idp\n adc #24\n sta idp\n lda idp+1\n adc #0\n sta idp+1\n clc\n lda scp\n adc #40\n sta scp\n lda scp+1\n adc #0\n sta scp+1\n dec rows\n bne @row\n rts")
	emit("spritecolours:\n lda vstep\n lsr\n and #7\n sta srot\n lda vstep\n and #1\n sta sbankx\n asl\n asl\n asl\n sta sbank8\n ldx sbankx")
	for slot, register := range []int{0xD025, 0xD026} {
		emit(" lda SH%d,x\n clc\n adc srot\n and #7\n ora vshown\n tay\n lda fadepal,y\n sta $%04X", slot, register)
	}
	for column := 0; column < 8; column++ {
		emit(" ldx sbank8\n lda OWN+%d,x\n clc\n adc srot\n and #7\n ora vshown\n tay\n lda fadepal,y\n sta $%04X", column, 0xD027+column)
	}
	emit(" rts")
	emit("levelof:\n lda qhigh\n beq @zero\n cmp #1\n bne @black\n lda qlow\n cmp #%d\n bcc @zero\n cmp #%d\n bcs @black\n sec\n sbc #%d\n lsr\n lsr\n clc\n adc #1\n rts\n@zero:\n lda #0\n rts\n@black:\n lda #8\n rts", demoFadeStart-256, demoBlackCall-256, demoFadeStart-256)
	emit("framesprites:")
	for column := 0; column < 8; column++ {
		emit(" lda #%d\n sta $%04X\n lda #%d\n sta PTRA+%d\n sta PTRB+%d", bandFirstRaster+bandStripeTop(column, 0)-1, 0xD001+2*column, bandSpriteBlock(column, 0), column, column)
	}
	emit(" rts")
	exit := func(next string, line int, control int) {
		emit(" lda #<%s\n sta irqnext\n lda #>%s\n sta irqnext+1\n lda #%d\n sta $D012\n lda #$%02X\n sta $D011\n lda #1\n sta $D019\n pla\n tay\n pla\n tax\n pla\n rti", next, next, line, control)
	}
	clusters := bandEvents()
	emit("nextbuild:\n lda calll\n clc\n adc #3\n sta qlow\n lda callh\n adc #0\n sta qhigh\n jsr levelof\n asl\n asl\n asl\n sta lnext\n rts")
	emit("irqframe:\n inc framecount\n inc calll\n bne @c1\n inc callh\n@c1:\n lda mode\n beq @playing\n cmp #2\n bne @stay\n jmp @start\n@stay:\n lda #1\n sta $D019\n pla\n tay\n pla\n tax\n pla\n rti")
	emit("@playing:\n lda callh\n cmp #1\n bne @notblack\n lda calll\n cmp #%d\n bne @notblack\n jmp @black\n@notblack:\n dec phase\n bne @inslot\n jmp @boundary\n@inslot:\n lda phase\n cmp #1\n bne @sprites\n lda trans\n beq @sprites\n lda #0\n sta trans\n lda trstep\n sta vstep\n and #1\n tax\n lda ddvalue,x\n sta $DD00\n lda lnext\n sta vshown\n jsr spritecolours\n lda tstep\n sta target\n lda lnext\n sta tlevel\n lda #1\n sta remapflag\n@sprites:\n jsr framesprites\n jmp @chain", demoBlackCall-256)
	emit("@boundary:\n lda #3\n sta phase\n lda #0\n sta trans\n lda step\n clc\n adc #1\n and #15\n sta step\n lda lnext\n sta shown\n sta vshown\n lsr\n lsr\n lsr\n and #1\n clc\n adc step\n and #15\n sta vstep\n and #1\n tax\n lda ddvalue,x\n sta $DD00\n jsr spritecolours\n jsr nextbuild\n lda lnext\n lsr\n lsr\n lsr\n and #1\n tax\n clc\n adc step\n and #15\n sta trstep\n clc\n adc #1\n and #15\n sta tstep\n eor vstep\n and #1\n bne @plain\n lda #1\n sta trans\n lda trstep\n sta target\n jmp @request\n@plain:\n lda tstep\n sta target\n@request:\n lda lnext\n sta tlevel\n lda #1\n sta remapflag\n jmp @sprites")
	emit("@start:\n inc seg\n lda #0\n sta mode\n sta callh\n sta step\n sta shown\n sta build\n sta vstep\n sta vshown\n sta lnext\n sta trans\n lda #1\n sta calll\n lda #3\n sta phase\n lda #$FF\n sta $D015\n lda #$96\n sta $DD00\n jsr spritecolours\n jsr framesprites\n jmp @chain")
	emit("@black:\n lda #1\n sta mode\n lda #0\n sta $D015\n sta $D01A\n lda #$2B\n sta $D011\n lda #1\n sta $D019\n lda #0\n sta $DC0E\n sta $DC0F\n lda #<19655\n sta $DC04\n lda #>19655\n sta $DC05\n lda #$FF\n sta $DC06\n sta $DC07\n lda #$50\n sta $DC0F\n lda #$10\n sta $DC0E\n lda #$51\n sta $DC0F\n lda #$11\n sta $DC0E\n lda seg\n cmp #3\n beq @end\n lda #1\n sta decodeflag\n jmp @leave\n@end:\n lda #3\n sta mode\n@leave:\n pla\n tay\n pla\n tax\n pla\n rti")
	emit("@chain:")
	exit("irqc0", clusters[0][0].line-3, 0x3B)
	label := 0
	for number, cluster := range clusters {
		emit("irqc%d:", number)
		for _, event := range cluster {
			emit("ew%d:\n lda $D012\n cmp #%d\n bne ew%d\n lda #%d\n sta PTRA+%d\n sta PTRB+%d\n lda #%d\n sta $%04X", label, event.line, label, bandSpriteBlock(event.column, event.stripe), event.column, event.column, event.line, 0xD001+2*event.column)
			label++
		}
		if number == len(clusters)-1 {
			exit("irqframe", 10, 0xBB)
		} else {
			exit(fmt.Sprintf("irqc%d", number+1), clusters[number+1][0].line-3, 0x3B)
		}
	}
	emit("irqtrampoline:\n pha\n txa\n pha\n tya\n pha\n jmp (irqnext)")
	emit("installirq:\n ldx #7\n@copy:\n lda irqtrampoline,x\n sta $0130,x\n dex\n bpl @copy\n lda #$30\n sta $FFFE\n lda #$01\n sta $FFFF\n lda #<irqframe\n sta irqnext\n lda #>irqframe\n sta irqnext+1\n lda #10\n sta $D012\n lda #$AB\n sta $D011\n lda #1\n sta $D019\n sta $D01A\n cli\n rts")
	palette := demoFadePalette()
	emit("fadepal:")
	for level := 0; level <= 8; level++ {
		emit(" .byte %s", joinNumbers(palette[level][:]))
	}
	emit("ddvalue: .byte $96, $94")
	emit("descptr: .word desc0, desc1, desc2, desc3")
	emit("desccount: .byte %d, %d, %d, %d", len(streams[0]), len(streams[1]), len(streams[2]), len(streams[3]))
	for number := 0; number <= 3; number++ {
		emit("desc%d:", number)
		for _, stream := range streams[number] {
			destination := fmt.Sprintf("$%04X", stream.destination)
			switch stream.destination {
			case -1:
				destination = "indexa"
			case -2:
				destination = "indexb"
			}
			emit(" .word $%04X, $%04X, %s", stream.source, stream.source+len(stream.packed), destination)
		}
		emit(" .byte %s", joinNumbers(segments[number].constants()))
	}
	emit("indexa: .res %d\nindexb: .res %d", bandCells*bandCells, bandCells*bandCells)
	return source.String()
}

func verifyBandDemo(memory []byte, symbols map[string]uint16, segments []*demoSegment, streams [][]demoStream) {
	machine := newMachine()
	machine.vic.Recording = true
	machine.load(0x0801, memory[0x0801:])
	machine.cpu.PC = symbols["start"]
	machine.cpu.SP = 0xFF
	ram := &machine.memory.RAM
	address := func(name string) uint16 { return symbols[name] }
	palette := demoFadePalette()
	last := ram[address("framecount")]
	lastMode := byte(0)
	var gapStart, firstFrame uint64
	var gapFrames []float64
	var decodeFrames, decodeCycles []float64
	frames := 0
	measured := false
	wrong := map[int]int{}
	compared := map[int]int{}
	levels := map[int]int{}
	var pictures [][]int
	wanted := map[[2]int]bool{}
	for _, segment := range []int{0, 3} {
		for _, call := range []int{258, 264, 270, 276, 282, 288} {
			wanted[[2]int{segment, call}] = true
		}
	}
	for machine.cpu.Cycles < 120_000_000 && ram[address("mode")] != 3 {
		machine.step()
		if machine.cpu.PC == address("decodedone") && gapStart != 0 && !measured {
			measured = true
			decodeCycles = append(decodeCycles, float64(machine.cpu.Cycles-gapStart)/cyclesPerFrame)
		}
		if mode := ram[address("mode")]; mode != lastMode {
			if mode == 0 {
				stray := 0
				for _, base := range []int{bandBankA, bandBankB} {
					for offset := 0; offset < 1000; offset++ {
						if column := offset % 40; (column < 8 || column >= 32 || offset/40 >= bandCells) && ram[base+offset] != 0 {
							stray++
						}
					}
				}
				fmt.Printf("  non-zero margin bytes in the colour screens at a segment start: %d\n", stray)
			}
			if mode == 2 && lastMode == 1 {
				decodeFrames = append(decodeFrames, float64(machine.cpu.Cycles-gapStart)/cyclesPerFrame)
				next := int(int8(ram[address("seg")])) + 1
				expected := segments[next].memory
				differ := func(from, to int) int {
					count := 0
					for index := from; index < to; index++ {
						if ram[index] != expected[index] {
							count++
						}
					}
					return count
				}
				indexA, indexB := int(address("indexa")), int(address("indexb"))
				wantA, wantB := segments[next].indices(0), segments[next].indices(1)
				wrongA, wrongB := 0, 0
				for cell := range wantA {
					if ram[indexA+cell] != wantA[cell] {
						wrongA++
					}
					if ram[indexB+cell] != wantB[cell] {
						wrongB++
					}
				}
				for number := next + 1; number <= 3; number++ {
					for index, stream := range streams[number] {
						damaged := 0
						for offset, value := range stream.packed {
							if ram[stream.source+offset] != value {
								damaged++
							}
						}
						if damaged > 0 {
							fmt.Printf("  stream %d of segment %d (at $%04X, %d bytes) is damaged in %d bytes\n", index, number+1, stream.source, len(stream.packed), damaged)
						}
					}
				}
				first, lastWrong := -1, -1
				for index := bandBankB + bandBitmapOffset; index < bandBankB+bandBitmapOffset+8000; index++ {
					if ram[index] != expected[index] {
						if first < 0 {
							first = index
						}
						lastWrong = index
					}
				}
				if first >= 0 {
					fmt.Printf("  bitmap B differs from $%04X to $%04X; the streams of segment %d are at", first, lastWrong, next+1)
					for _, stream := range streams[next] {
						fmt.Printf(" $%04X+%d", stream.source, len(stream.packed))
					}
					fmt.Println()
				}
				fmt.Printf("  decoded segment %d: %d bitmap A bytes, %d bitmap B bytes, %d + %d cell index bytes differ\n", next+1, differ(bandBankA+bandBitmapOffset, bandBankA+bandBitmapOffset+8000), differ(bandBankB+bandBitmapOffset, bandBankB+bandBitmapOffset+8000), wrongA, wrongB)
			}
			lastMode = mode
		}
		current := ram[address("framecount")]
		if current == last {
			continue
		}
		last = current
		frames++
		segment := int(int8(ram[address("seg")]))
		call := int(ram[address("callh")])<<8 | int(ram[address("calll")])
		mode := ram[address("mode")]
		if frames == 1 {
			firstFrame = machine.cpu.Cycles
		}
		if call == demoBlackCall-1 && mode == 0 {
			gapStart = machine.cpu.Cycles
		}
		if mode == 2 && gapStart != 0 {
			gapFrames = append(gapFrames, float64(machine.cpu.Cycles-gapStart)/cyclesPerFrame)
			gapStart, measured = 0, false
		}
		if mode != 0 || segment < 0 || (call%3 != 0 && call < 255) {
			continue
		}
		step := int(ram[address("vstep")])
		level := int(ram[address("vshown")]) >> 3
		picture := composeBandFrame(machine)
		wrongNow := 0
		for index, colour := range picture {
			if colour != palette[level][(segments[segment].levels[step&1][index]+step>>1)&7] {
				wrongNow++
			}
		}
		wrong[segment] += wrongNow
		if wrongNow > 0 && compared[segment] < 12 {
			fmt.Printf("  segment %d call %d step %d level %d: %d pixels differ\n", segment+1, call, step, level, wrongNow)
		}
		compared[segment]++
		levels[call] = level
		if wanted[[2]int{segment, call}] {
			pictures = append(pictures, picture)
		}
	}
	fmt.Printf("emulated %d frames in %.1fM cycles (first frame at %.2fM)\n", frames, float64(machine.cpu.Cycles)/1e6, float64(firstFrame)/1e6)
	for segment := 0; segment < 4; segment++ {
		fmt.Printf("  segment %d: %d frames compared, %d pixels differ from the study\n", segment+1, compared[segment], wrong[segment])
	}
	fmt.Printf("  black gaps in frames (from call 289 to the next segment's first call): %.2f\n", gapFrames)
	fmt.Printf("  decode and screen setup finished after %.2f frames of black, IRQ restarted after %.2f\n", decodeCycles, decodeFrames)
	fmt.Printf("  fade levels by call in the last segment: ")
	for call := 255; call <= 288; call += 3 {
		fmt.Printf("%d:%d ", call, levels[call])
	}
	fmt.Println()
	if err := writeBandSheet("build/bands_demo.png", pictures); err != nil {
		panic(err)
	}
	fmt.Println("wrote build/bands_demo.png (calls 99, 267 and 285 of the four segments)")
}
