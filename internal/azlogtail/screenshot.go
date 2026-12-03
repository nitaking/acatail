package azlogtail

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Screenshots are drawn at twice the usual pixel density so they stay sharp
// on high-resolution displays.
const (
	shotFontSize = 13
	shotDPI      = 144
	shotPadding  = 24
)

type cellStyle struct {
	fg, bg                     string // CSS-style #rrggbb colors; empty means the default
	bold, faint, italic, under bool
	reverse                    bool
}

type shotFonts struct {
	regular, bold font.Face
	wide          font.Face // a system CJK font for characters Go Mono lacks; may be nil
}

var loadShotFonts = sync.OnceValue(func() shotFonts {
	face := func(data []byte) font.Face {
		f, err := opentype.Parse(data)
		if err != nil {
			return nil
		}
		face, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: shotFontSize, DPI: shotDPI, Hinting: font.HintingFull})
		return face
	}
	fonts := shotFonts{regular: face(gomono.TTF), bold: face(gomonobold.TTF)}
	for _, path := range wideFontPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		collection, err := opentype.ParseCollection(data)
		if err != nil {
			continue
		}
		f, err := collection.Font(0)
		if err != nil {
			continue
		}
		if fonts.wide, err = opentype.NewFace(f, &opentype.FaceOptions{Size: shotFontSize, DPI: shotDPI, Hinting: font.HintingFull}); err == nil {
			break
		}
	}
	return fonts
})

// wideFontPaths are system fonts that cover Japanese, Chinese and Korean.
var wideFontPaths = []string{
	"/System/Library/Fonts/ヒラギノ角ゴシック W3.ttc",
	"/System/Library/Fonts/Hiragino Sans GB.ttc",
	"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
}

// renderPNG draws a screen of text with ANSI colors as a PNG image.
func renderPNG(screen string, width, height int, dark bool) ([]byte, error) {
	fonts := loadShotFonts()
	if fonts.regular == nil || fonts.bold == nil {
		return nil, errors.New("could not load the screenshot font")
	}
	defaultFG, defaultBG := "#d4d4d4", "#1e1e1e"
	if !dark {
		defaultFG, defaultBG = "#1e1e1e", "#ffffff"
	}
	lines := strings.Split(screen, "\n")
	if width <= 0 {
		for _, line := range lines {
			width = max(width, ansi.StringWidth(line))
		}
	}
	height = max(height, len(lines))
	metrics := fonts.regular.Metrics()
	advance, _ := fonts.regular.GlyphAdvance('M')
	cellW, cellH := advance.Ceil(), metrics.Height.Ceil()
	img := image.NewRGBA(image.Rect(0, 0, width*cellW+2*shotPadding, height*cellH+2*shotPadding))
	draw.Draw(img, img.Bounds(), image.NewUniform(hexColor(defaultBG)), image.Point{}, draw.Src)

	for row, line := range lines {
		top := shotPadding + row*cellH
		baseline := top + metrics.Ascent.Ceil()
		col := 0
		var style cellStyle
		for _, part := range splitANSI(line) {
			if part.sgr != "" {
				style = applySGR(style, part.sgr)
				continue
			}
			g := uniseg.NewGraphemes(part.text)
			for g.Next() {
				cluster := g.Str()
				cells := max(1, ansi.StringWidth(cluster))
				if col+cells > width {
					break
				}
				fg, bg := style.fg, style.bg
				if style.reverse {
					fg, bg = bg, fg
					if fg == "" {
						fg = defaultBG
					}
					if bg == "" {
						bg = defaultFG
					}
				}
				if fg == "" {
					fg = defaultFG
				}
				x := shotPadding + col*cellW
				if bg != "" {
					draw.Draw(img, image.Rect(x, top, x+cells*cellW, top+cellH), image.NewUniform(hexColor(bg)), image.Point{}, draw.Src)
				}
				ink := hexColor(fg)
				if style.faint {
					ink = blend(ink, hexColor(defaultBG), 0.4)
				}
				face := fonts.regular
				if style.bold {
					face = fonts.bold
				}
				r, _ := utf8.DecodeRuneInString(cluster)
				if _, ok := face.GlyphAdvance(r); !ok && fonts.wide != nil {
					face = fonts.wide
				}
				if r != ' ' {
					d := font.Drawer{Dst: img, Src: image.NewUniform(ink), Face: face, Dot: fixed.P(x, baseline)}
					d.DrawString(cluster)
				}
				if style.under {
					draw.Draw(img, image.Rect(x, baseline+2, x+cells*cellW, baseline+4), image.NewUniform(ink), image.Point{}, draw.Src)
				}
				col += cells
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func hexColor(hex string) color.RGBA {
	var r, g, b uint8
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return color.RGBA{r, g, b, 255}
}

func blend(a, b color.RGBA, amount float64) color.RGBA {
	mix := func(x, y uint8) uint8 { return uint8(float64(x)*(1-amount) + float64(y)*amount) }
	return color.RGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), 255}
}

type ansiPart struct{ text, sgr string }

// splitANSI separates text from SGR sequences and drops other escape sequences.
func splitANSI(line string) []ansiPart {
	var parts []ansiPart
	for line != "" {
		start := strings.IndexByte(line, '\x1b')
		if start < 0 {
			parts = append(parts, ansiPart{text: line})
			break
		}
		if start > 0 {
			parts = append(parts, ansiPart{text: line[:start]})
		}
		line = line[start:]
		if len(line) < 2 || line[1] != '[' {
			// OSC and other sequences end with BEL or ST.
			end := strings.IndexAny(line[1:], "\a\x1b")
			if end < 0 {
				break
			}
			line = strings.TrimPrefix(line[end+2:], `\`)
			continue
		}
		end := 2
		for end < len(line) && (line[end] < 0x40 || line[end] > 0x7e) {
			end++
		}
		if end == len(line) {
			break
		}
		if line[end] == 'm' {
			parts = append(parts, ansiPart{sgr: line[2:end]})
		}
		line = line[end+1:]
	}
	return parts
}

func applySGR(s cellStyle, params string) cellStyle {
	codes := strings.FieldsFunc(params, func(r rune) bool { return r == ';' || r == ':' })
	if len(codes) == 0 {
		return cellStyle{}
	}
	for i := 0; i < len(codes); i++ {
		n, _ := strconv.Atoi(codes[i])
		switch {
		case n == 0:
			s = cellStyle{}
		case n == 1:
			s.bold = true
		case n == 2:
			s.faint = true
		case n == 3:
			s.italic = true
		case n == 4:
			s.under = true
		case n == 7:
			s.reverse = true
		case n == 22:
			s.bold, s.faint = false, false
		case n == 23:
			s.italic = false
		case n == 24:
			s.under = false
		case n == 27:
			s.reverse = false
		case n >= 30 && n <= 37:
			s.fg = ansiColor(n - 30)
		case n >= 90 && n <= 97:
			s.fg = ansiColor(n - 90 + 8)
		case n == 39:
			s.fg = ""
		case n >= 40 && n <= 47:
			s.bg = ansiColor(n - 40)
		case n >= 100 && n <= 107:
			s.bg = ansiColor(n - 100 + 8)
		case n == 49:
			s.bg = ""
		case n == 38 || n == 48:
			color, used := extendedColor(codes[i+1:])
			i += used
			if n == 38 {
				s.fg = color
			} else {
				s.bg = color
			}
		}
	}
	return s
}

// extendedColor reads "5;n" or "2;r;g;b" after 38 or 48.
func extendedColor(codes []string) (string, int) {
	if len(codes) >= 2 && codes[0] == "5" {
		n, _ := strconv.Atoi(codes[1])
		return ansiColor(n), 2
	}
	if len(codes) >= 4 && codes[0] == "2" {
		r, _ := strconv.Atoi(codes[1])
		g, _ := strconv.Atoi(codes[2])
		b, _ := strconv.Atoi(codes[3])
		return fmt.Sprintf("#%02x%02x%02x", r, g, b), 4
	}
	return "", len(codes)
}

var basicColors = [16]string{
	"#000000", "#cd3131", "#0dbc79", "#e5e510", "#2472c8", "#bc3fbc", "#11a8cd", "#e5e5e5",
	"#666666", "#f14c4c", "#23d18b", "#f5f543", "#3b8eea", "#d670d6", "#29b8db", "#ffffff",
}

// ansiColor converts an xterm 256-color index to a CSS color.
func ansiColor(n int) string {
	switch {
	case n < 0 || n > 255:
		return ""
	case n < 16:
		return basicColors[n]
	case n < 232:
		n -= 16
		level := func(v int) int {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		return fmt.Sprintf("#%02x%02x%02x", level(n/36), level(n/6%6), level(n%6))
	}
	gray := 8 + (n-232)*10
	return fmt.Sprintf("#%02x%02x%02x", gray, gray, gray)
}
