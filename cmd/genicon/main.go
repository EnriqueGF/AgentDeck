// genicon draws the AgentDeck icon (assets/icon.png and assets/agentdeck.ico).
// Run from the repo root: go run ./cmd/genicon
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const ss = 4 // supersampling per axis

func lerp(a, b, t float64) float64 { return a + (b-a)*t }

func mix(c1, c2 [3]float64, t float64) [3]float64 {
	t = math.Max(0, math.Min(1, t))
	return [3]float64{lerp(c1[0], c2[0], t), lerp(c1[1], c2[1], t), lerp(c1[2], c2[2], t)}
}

// sample returns the colour and alpha of one point in unit coordinates [0,1].
func sample(x, y float64) ([3]float64, float64) {
	// rounded-square background
	const r = 0.22
	dx := math.Max(math.Abs(x-0.5)-(0.5-r), 0)
	dy := math.Max(math.Abs(y-0.5)-(0.5-r), 0)
	if dx*dx+dy*dy > r*r {
		return [3]float64{}, 0
	}
	bgTop := [3]float64{0x2E, 0x27, 0x42}
	bgBot := [3]float64{0x14, 0x12, 0x1C}
	col := mix(bgTop, bgBot, y)

	// soft glow behind the diamond
	d := math.Abs(x-0.5) + math.Abs(y-0.5)
	glow := math.Max(0, 1-d/0.48)
	col = mix(col, [3]float64{0x7C, 0x3A, 0xED}, glow*glow*0.55)

	purple := [3]float64{0xC0, 0x84, 0xFC}
	cyan := [3]float64{0x67, 0xE8, 0xF9}
	switch {
	case d < 0.30 && d > 0.215: // outer diamond ring
		col = mix(purple, cyan, (x+y)/2)
	case d < 0.14: // solid core
		col = mix(cyan, purple, (x+y)/2)
		// highlight on the top-left facet
		if x+y < 1 {
			col = mix(col, [3]float64{255, 255, 255}, 0.18)
		}
	}
	return col, 1
}

func render(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var acc [3]float64
			var a float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(size)
					c, al := sample(x, y)
					acc[0] += c[0] * al
					acc[1] += c[1] * al
					acc[2] += c[2] * al
					a += al
				}
			}
			n := float64(ss * ss)
			if a == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				uint8(acc[0] / a), uint8(acc[1] / a), uint8(acc[2] / a), uint8(255 * a / n)})
		}
	}
	return img
}

func main() {
	os.MkdirAll("assets", 0o755)
	sizes := []int{256, 128, 64, 48, 32, 24, 16}
	var pngs [][]byte
	for _, s := range sizes {
		var b bytes.Buffer
		png.Encode(&b, render(s))
		pngs = append(pngs, b.Bytes())
		if s == 256 {
			os.WriteFile("assets/icon.png", b.Bytes(), 0o644)
		}
	}
	// ICO with PNG-compressed entries (supported since Vista)
	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		w := uint8(s)
		if s == 256 {
			w = 0
		}
		ico.Write([]byte{w, w, 0, 0})
		binary.Write(&ico, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&ico, binary.LittleEndian, []uint32{uint32(len(pngs[i])), uint32(offset)})
		offset += len(pngs[i])
	}
	for _, p := range pngs {
		ico.Write(p)
	}
	os.WriteFile("assets/agentdeck.ico", ico.Bytes(), 0o644)
}
