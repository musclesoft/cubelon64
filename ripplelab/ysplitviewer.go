package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
)

type viewerPanel struct {
	Frames   []string  `json:"frames"`
	Measures []float64 `json:"measures"`
	Name     string    `json:"name"`
	Rows     [][]int   `json:"rows"`
	Smooth   bool      `json:"smooth"`
}

type viewerRow struct {
	Name   string        `json:"name"`
	Panels []viewerPanel `json:"panels"`
}

func runYSplitViewer() {
	os.Setenv("RIPPLE_RS_SPRITEROWS", "2")
	tuned := readTunedSplits()
	rows := make([]viewerRow, 4)
	parallel(len(rows), func(number int) {
		segment := number + 1
		truth := &bandStudy{bands: 8, cellColors: 2, segment: segment}
		truth.load()
		rows[number] = viewerRowOf(fmt.Sprintf("segment %d", segment), truth)
		unsplit := newSplitSearch(truth.phase, segment, 0, true).plan(searchState{})
		unsplit.Segment = segment
		rows[number].add("unsplit", truth, unsplit, splitPictures(truth, unsplit))
		fit, plan := defaultFit(truth)
		rows[number].add("current default", truth, plan, fit.pictures)
		fit, plan = tuned[segment].fit(truth)
		rows[number].add("optimised", truth, plan, fit.pictures)
	})
	if err := writeViewer("build/split_viewer.html", rows); err != nil {
		panic(err)
	}
}

func viewerRowOf(name string, truth *bandStudy) viewerRow {
	ideal := viewerPanel{Name: "ideal (smooth)", Smooth: true}
	for step := 0; step < perceiveSteps; step++ {
		var digits strings.Builder
		for index := 0; index < imageSize*imageSize; index++ {
			value := idealValue(truth, step/3, step%3, index)
			digits.WriteByte(byte('0' + mod(int(math.Floor(value*8+0.5)), 64)))
		}
		ideal.Frames = append(ideal.Frames, digits.String())
	}
	return viewerRow{Name: name, Panels: []viewerPanel{ideal}}
}

func (row *viewerRow) add(name string, truth *bandStudy, plan *ysplitPlan, pictures splitLevels) {
	panel := viewerFrames(name, pictures)
	measures := perceive(truth, pictures, plan)
	panel.Measures = measures[:]
	for frame := range plan.Layouts {
		panel.Rows = append(panel.Rows, plan.displayMap(frame))
	}
	row.Panels = append(row.Panels, panel)
}

func viewerFrames(name string, pictures splitLevels) viewerPanel {
	result := viewerPanel{Name: name}
	for bank := range pictures {
		for _, picture := range pictures[bank] {
			var digits strings.Builder
			for _, level := range picture {
				digits.WriteByte(byte('0' + level))
			}
			result.Frames = append(result.Frames, digits.String())
		}
	}
	return result
}

func writeViewer(path string, rows []viewerRow) error {
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	var colours []string
	for _, colour := range bandPalette {
		rgb := peptoColour(colour)
		colours = append(colours, fmt.Sprintf("[%d,%d,%d]", rgb.R, rgb.G, rgb.B))
	}
	weights, err := json.Marshal(map[string]any{"names": measureNames, "scales": perceiveScales, "weights": perceiveWeights})
	if err != nil {
		return err
	}
	page := strings.NewReplacer(
		"__MEASURES__", string(weights),
		"__COLOURS__", "["+strings.Join(colours, ",")+"]",
		"__ROWS__", string(data),
		"__SIZE__", fmt.Sprint(imageSize),
	).Replace(viewerPage)
	return os.WriteFile(path, []byte(page), 0o644)
}

const viewerPage = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<title>Ripple split viewer</title>
<style>
body { background: #222; color: #eee; font: 14px system-ui, sans-serif; margin: 0; padding: 0 16px 16px; }
header { background: #222; position: sticky; top: 0; z-index: 2; padding: 8px 0; }
.bar { display: flex; flex-wrap: wrap; gap: 12px; align-items: center; margin-bottom: 6px; }
button, select { background: #444; border: 1px solid #666; border-radius: 4px; color: #eee; padding: 4px 10px; }
button.active { background: #2a6; }
input[type=range] { width: 90px; vertical-align: middle; }
#where { margin-left: auto; font-variant-numeric: tabular-nums; }
.panels { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 16px; align-items: flex-start; }
figure { margin: 0; }
figcaption { font-variant-numeric: tabular-nums; white-space: pre-line; min-height: 3.9em; }
figcaption.best { color: #6e6; }
.stack { position: relative; }
.stack canvas { display: block; position: absolute; top: 0; }
.stack .picture { image-rendering: pixelated; }
</style>
</head>
<body>
<header>
<div class="bar">
<label>segment <select id="shown"></select></label>
<button id="play">Play</button>
<button id="back">&#9664; Step</button>
<button id="next">Step &#9654;</button>
<span id="frames"></span>
<label><input type="checkbox" id="rotate" checked> rotate colours</label>
<label>speed <select id="speed"><option value="50">50 fps</option><option value="25">25 fps</option><option value="10">10 fps</option><option value="4">4 fps</option></select></label>
<label>zoom <select id="zoom"><option selected>2</option><option>3</option><option>4</option><option>6</option></select></label>
<span id="state"></span>
<span id="where"></span>
</div>
<div class="bar">
<label>view <select id="view"><option value="colours">colours</option><option value="difference">difference to ideal</option></select></label>
<label>eye blur <input type="range" id="blur" min="0" max="6" step="0.5" value="0"></label>
<label><input type="checkbox" id="ticks" checked> seam markers</label>
<label><input type="checkbox" id="tint"> tint seam lines</label>
<label><input type="checkbox" id="grid"> character grid as displayed</label>
<label><input type="checkbox" id="stuck"> stuck blocks</label>
<label>size <input type="range" id="side" min="2" max="6" value="2"> <output for="side"></output></label>
<label>frames <input type="range" id="run" min="2" max="12" value="4"> <output for="run"></output></label>
<label><input type="checkbox" id="jumps"> colour jumps</label>
<label>over <input type="range" id="jump" min="1" max="3" value="1"> <output for="jump"></output></label>
</div>
<details><summary>score weights (lower score is better)</summary><div class="bar" id="weights"></div></details>
</header>
<main id="main"></main>
<script>
const colours = __COLOURS__;
const rows = __ROWS__;
const measures = __MEASURES__;
const size = __SIZE__;
const gutter = 10;
const views = [];
let step = 0;
let timer = null;
let marked = null;

function byId(id) { return document.getElementById(id); }

function build() {
  for (const row of rows) {
    const title = document.createElement("h3");
    title.textContent = row.name;
    const panels = document.createElement("div");
    panels.className = "panels";
    const section = document.createElement("section");
    section.append(title, panels);
    section.hidden = byId("shown").length > 0;
    byId("shown").append(new Option(row.name, byId("shown").length));
    byId("main").append(section);
    const group = [];
    for (const panel of row.panels) {
      const figure = document.createElement("figure");
      const caption = document.createElement("figcaption");
      const stack = document.createElement("div");
      const picture = document.createElement("canvas");
      const overlay = document.createElement("canvas");
      stack.className = "stack";
      picture.className = "picture";
      picture.width = picture.height = size;
      overlay.addEventListener("mousemove", point);
      overlay.addEventListener("click", mark);
      stack.append(picture, overlay);
      figure.append(caption, stack);
      panels.append(figure);
      const view = { caption, group, ideal: row.panels[0], images: {}, overlay, panel, picture, section, stack };
      group.push(view);
      views.push(view);
    }
  }
  for (let frame = 0; frame < 6; frame++) {
    const button = document.createElement("button");
    button.textContent = frame + 1;
    button.addEventListener("click", function () { stop(); step = step - step % 6 + frame; draw(); });
    byId("frames").append(button);
  }
  measures.names.forEach(function (name, index) {
    const label = document.createElement("label");
    const input = document.createElement("input");
    input.type = "range";
    input.min = 0;
    input.max = 4;
    input.step = 0.001;
    input.value = measures.weights[index];
    input.addEventListener("input", score);
    label.append(name + " ", input);
    byId("weights").append(label);
  });
}

function score() {
  const weights = Array.from(byId("weights").querySelectorAll("input"), function (input) { return Number(input.value); });
  function total(view) {
    return view.panel.measures.reduce(function (sum, value, index) { return sum + weights[index] * value / measures.scales[index]; }, 0);
  }
  for (const view of views) {
    if (!view.panel.measures) { view.caption.textContent = view.panel.name; continue; }
    const scored = view.group.filter(function (other) { return other.panel.measures; });
    const best = Math.min.apply(null, scored.map(total));
    view.caption.textContent = view.panel.name + "\nscore " + total(view).toFixed(3) + "\nscroll " + view.panel.measures[measures.names.indexOf("scroll")].toFixed(2) + " (1.00 = none)";
    view.caption.title = measures.names.map(function (name, index) { return name + " " + view.panel.measures[index].toFixed(3); }).join("\n");
    view.caption.classList.toggle("best", scored.length > 1 && total(view) === best);
  }
}

function valueAt(panel, frame, index) {
  const code = panel.frames[frame].charCodeAt(index) - 48;
  return panel.smooth ? code / 8 : code;
}

function colourOf(value) {
  const low = Math.floor(value);
  const part = value - low;
  return colours[low & 7].map(function (channel, number) { return channel * (1 - part) + colours[(low + 1) & 7][number] * part; });
}

function levelAt(panel, at, index) {
  const rotation = Math.floor(at / 6);
  return (panel.frames[at % 6].charCodeAt(index) - 48 + rotation) % 8;
}

function stuckPixels(panel, side, run) {
  const result = new Uint8Array(size * size);
  for (let y = 0; y <= size - side; y++) {
    for (let x = 0; x <= size - side; x++) {
      let length = 0;
      let previous = -1;
      for (let at = 0; at < 12 + run; at++) {
        let level = levelAt(panel, at, y * size + x);
        for (let row = 0; row < side && level >= 0; row++) {
          for (let column = 0; column < side; column++) {
            if (levelAt(panel, at, (y + row) * size + x + column) !== level) { level = -1; break; }
          }
        }
        length = level === previous ? length + 1 : 1;
        previous = level;
        if (level >= 0 && length >= run) {
          for (let row = 0; row < side; row++) { result.fill(1, (y + row) * size + x, (y + row) * size + x + side); }
          break;
        }
      }
    }
  }
  return result;
}

function stuckOf(view) {
  const side = Number(byId("side").value);
  const run = Number(byId("run").value);
  const key = side + " " + run;
  if (view.stuckKey !== key) {
    view.stuck = stuckPixels(view.panel, side, run);
    view.stuckKey = key;
  }
  return view.stuck;
}

function distance(first, second) {
  const result = (first - second + 8) % 8;
  return Math.min(result, 8 - result);
}

function imageOf(view, frame, rotation) {
  const mode = byId("view").value;
  const key = frame + " " + rotation + " " + mode;
  if (!view.images[key]) {
    const image = view.picture.getContext("2d").createImageData(size, size);
    for (let index = 0; index < size * size; index++) {
      let colour = colourOf(valueAt(view.panel, frame, index) + rotation);
      if (mode === "difference") {
        const gap = (valueAt(view.panel, frame, index) - valueAt(view.ideal, frame, index) + 16) % 8;
        const off = Math.min(gap, 8 - gap);
        colour = [off * 64, off * 40, off * 16];
      }
      image.data.set([colour[0], colour[1], colour[2], 255], 4 * index);
    }
    view.images[key] = image;
  }
  return view.images[key];
}

function show() {
  for (const view of views) { view.section.hidden = view.section !== byId("main").children[byId("shown").value]; }
  draw();
}

function draw() {
  const frame = step % 6;
  const rotation = byId("rotate").checked ? Math.floor(step / 6) % 8 : 0;
  const zoom = Number(byId("zoom").value);
  const limit = Number(byId("jump").value);
  for (const view of views) {
    if (view.section.hidden) { continue; }
    view.picture.getContext("2d").putImageData(imageOf(view, frame, rotation), 0, 0);
    drawOverlay(view, frame, zoom, limit);
  }
  byId("state").textContent = "frame " + (frame + 1) + " of 6 (bank " + (Math.floor(frame / 3) + 1) + ", position " + (frame % 3 + 1) + "), rotation " + rotation;
  Array.from(byId("frames").children).forEach(function (button, index) { button.classList.toggle("active", index === frame); });
}

function drawOverlay(view, frame, zoom, limit) {
  const context = view.overlay.getContext("2d");
  const levels = view.panel.frames[frame];
  context.clearRect(0, 0, view.overlay.width, view.overlay.height);
  const rowsShown = view.panel.rows && view.panel.rows[frame % 3];
  if (rowsShown) {
    for (let line = 0; line < size; line++) {
      const seam = rowsShown.indexOf(rowsShown[line], line + 1) >= 0;
      if (seam && byId("ticks").checked) {
        context.fillStyle = "#f4c";
        context.fillRect(0, line * zoom, gutter - 2, zoom);
        context.fillRect(gutter + size * zoom + 2, line * zoom, gutter - 2, zoom);
      }
      if (seam && byId("tint").checked) {
        context.fillStyle = "rgba(255, 64, 192, 0.35)";
        context.fillRect(gutter, line * zoom, size * zoom, zoom);
      }
    }
  }
  if (byId("grid").checked) {
    context.fillStyle = "rgba(0, 255, 255, 0.6)";
    for (let line = 1; line < size; line++) {
      if (!rowsShown ? line % 8 === 0 : Math.floor(rowsShown[line] / 8) !== Math.floor(rowsShown[line - 1] / 8)) {
        context.fillRect(gutter, line * zoom, size * zoom, 1);
      }
    }
    for (let column = 8; column < size; column += 8) { context.fillRect(gutter + column * zoom, 0, 1, size * zoom); }
  }
  if (byId("stuck").checked && view.panel !== view.ideal) {
    const stuck = stuckOf(view);
    context.fillStyle = "rgba(255, 0, 0, 0.55)";
    for (let index = 0; index < size * size; index++) {
      if (stuck[index]) { context.fillRect(gutter + index % size * zoom, Math.floor(index / size) * zoom, zoom, zoom); }
    }
  }
  if (byId("jumps").checked) {
    context.fillStyle = "#0f0";
    for (let index = 0; index < size * size; index++) {
      const x = index % size;
      const y = Math.floor(index / size);
      const level = levels.charCodeAt(index) - 48;
      if (x < size - 1 && distance(level, levels.charCodeAt(index + 1) - 48) > limit) { context.fillRect(gutter + (x + 1) * zoom - 1, y * zoom, 2, zoom); }
      if (y < size - 1 && distance(level, levels.charCodeAt(index + size) - 48) > limit) { context.fillRect(gutter + x * zoom, (y + 1) * zoom - 1, zoom, 2); }
    }
  }
  if (marked) {
    context.strokeStyle = "#ff0";
    context.lineWidth = 2;
    context.strokeRect(gutter + marked.column * 8 * zoom, marked.row * 8 * zoom, 8 * zoom, 8 * zoom);
  }
}

function blockAt(event) {
  const bounds = event.target.getBoundingClientRect();
  const zoom = Number(byId("zoom").value);
  const column = Math.floor((event.clientX - bounds.left - gutter) / zoom / 8);
  const row = Math.floor((event.clientY - bounds.top) / zoom / 8);
  return { column: Math.max(0, Math.min(size / 8 - 1, column)), row: Math.max(0, Math.min(size / 8 - 1, row)) };
}

function describe(block) { return "block x " + (block.column + 1) + ", y " + (size / 8 - block.row) + " (1,1 bottom left)"; }

function point(event) { byId("where").textContent = describe(blockAt(event)); }

function mark(event) {
  const block = blockAt(event);
  marked = marked && marked.column === block.column && marked.row === block.row ? null : block;
  draw();
}

function resize() {
  const zoom = Number(byId("zoom").value);
  for (const view of views) {
    view.overlay.width = size * zoom + 2 * gutter;
    view.stack.style.width = view.overlay.width + "px";
    view.stack.style.height = size * zoom + "px";
    view.overlay.height = size * zoom;
    view.picture.style.left = gutter + "px";
    view.picture.style.width = view.picture.style.height = size * zoom + "px";
  }
  draw();
}

function options() {
  for (const output of document.querySelectorAll("output")) { output.textContent = byId(output.htmlFor[0]).value; }
  for (const view of views) { view.picture.style.filter = "blur(" + byId("blur").value + "px)"; }
  draw();
}

function advance(by) { step = (step + by + 48) % 48; draw(); }

function stop() {
  clearInterval(timer);
  timer = null;
  byId("play").textContent = "Play";
}

function toggle() {
  if (timer) { stop(); return; }
  timer = setInterval(function () { advance(1); }, 1000 / byId("speed").value);
  byId("play").textContent = "Pause";
}

build();
byId("play").addEventListener("click", toggle);
byId("back").addEventListener("click", function () { stop(); advance(-1); });
byId("next").addEventListener("click", function () { stop(); advance(1); });
byId("zoom").addEventListener("change", resize);
byId("shown").addEventListener("change", show);
for (const id of ["blur", "grid", "jump", "jumps", "rotate", "run", "side", "stuck", "ticks", "tint", "view"]) { byId(id).addEventListener("input", options); }
byId("speed").addEventListener("change", function () { if (timer) { stop(); toggle(); } });
document.addEventListener("keydown", function (event) {
  if (event.key === " ") { event.preventDefault(); toggle(); }
  if (event.key === "ArrowLeft") { stop(); advance(-1); }
  if (event.key === "ArrowRight") { stop(); advance(1); }
});
resize();
options();
score();
toggle();
</script>
</body>
</html>
`
