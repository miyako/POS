// The vendor-neutral receipt document.
package main

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/png"
	"os"
	"strings"
	"unicode"

	"golang.org/x/text/width"
)

type Op struct {
	Op     string `json:"op"`
	Value  string `json:"value,omitempty"`
	Left   string `json:"left,omitempty"`
	Right  string `json:"right,omitempty"`
	Path   string `json:"path,omitempty"`
	Align  string `json:"align,omitempty"`
	Mode   string `json:"mode,omitempty"`
	Bold   bool   `json:"bold,omitempty"`
	Double bool   `json:"double,omitempty"`
	Lines  int    `json:"lines,omitempty"`
	Size   int    `json:"size,omitempty"`
	Pin    int    `json:"pin,omitempty"`
	Ms     int    `json:"ms,omitempty"`
}

type Job struct {
	Schema int  `json:"schema"`
	Ops    []Op `json:"ops"`
}

// clean drops control characters so receipt data can never become a command
// (a product name containing ESC p would otherwise open the drawer).
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, s)
}

func loadJob(path string) (*Job, error) {
	invalid := func(msg string) (*Job, error) { return nil, fail("invalid_job", notSent, "%s", msg) }
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return invalid("job must be a readable JSON file of at most 1 MiB")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return invalid(err.Error())
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\ufeff"))))
	dec.DisallowUnknownFields()
	var j Job
	if err := dec.Decode(&j); err != nil || j.Schema != 1 || len(j.Ops) == 0 {
		return invalid("expected {\"schema\":1,\"ops\":[...]}")
	}
	for i := range j.Ops {
		op := &j.Ops[i]
		op.Value, op.Left, op.Right = clean(op.Value), clean(op.Left), clean(op.Right)
		if op.Pin == 0 {
			op.Pin = 1
		}
		if op.Ms == 0 {
			op.Ms = 100
		}
		op.Lines, op.Size = min(max(op.Lines, 1), 20), min(max(op.Size, 0), 8)
		if op.Size == 0 {
			op.Size = 6
		}
		if op.Pin < 1 || op.Pin > 2 || op.Ms < 20 || op.Ms > 500 || len(op.Value) > 2000 {
			return invalid("operation value out of range")
		}
	}
	return &j, nil
}

func cells(s string) (n int) {
	for _, r := range s {
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			n += 2
		default:
			n++
		}
	}
	return
}

// row pads a label/amount pair to the paper width, counting CJK as two cells.
func row(left, right string, columns int) string {
	if gap := columns - cells(left) - cells(right); gap > 0 {
		return left + strings.Repeat(" ", gap) + right
	}
	return left + "\n" + strings.Repeat(" ", max(columns-cells(right), 0)) + right
}

type bitmap struct {
	rowBytes, rows int
	data           []byte // 1 = black, MSB left
}

func loadBitmap(path string, maxDots int) (*bitmap, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fail("invalid_job", notSent, "image: %v", err)
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width > maxDots || cfg.Height > 8000 {
		return nil, fail("invalid_job", notSent, "image must be a PNG no wider than %d dots and 8000 high", maxDots)
	}
	if _, err = f.Seek(0, 0); err != nil {
		return nil, fail("invalid_job", notSent, "image: %v", err)
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fail("invalid_job", notSent, "image: %v", err)
	}
	o := img.Bounds()
	m := &bitmap{rowBytes: (o.Dx() + 7) / 8, rows: o.Dy()}
	m.data = make([]byte, m.rowBytes*m.rows)
	for y := 0; y < o.Dy(); y++ {
		for x := 0; x < o.Dx(); x++ {
			r, g, b, a := img.At(o.Min.X+x, o.Min.Y+y).RGBA()
			// premultiplied values composited onto white, simple threshold
			if (299*r+587*g+114*b)/1000+(0xffff-a) < 0x8000 {
				m.data[y*m.rowBytes+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return m, nil
}
