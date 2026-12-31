// Dialect axis: what the bytes mean. Encoders run completely before any I/O, so
// an unsupported feature fails with not_sent instead of printing half a receipt.
package main

import (
	"bytes"
	"fmt"
	"io"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
)

type Status struct {
	Online       bool  `json:"online"`
	CoverOpen    bool  `json:"coverOpen"`
	PaperEnd     bool  `json:"paperEnd"`
	PaperNearEnd bool  `json:"paperNearEnd"`
	DrawerHigh   bool  `json:"drawerSignalHigh"`
	DrawerOpen   *bool `json:"drawerOpen,omitempty"` // only with ?openLevel=
}

type Dialect interface {
	Encode(*Job, *Device) ([]byte, error)
	Pulse(pin, ms int) []byte
	Status(io.ReadWriter) (*Status, error)
	Fence(io.ReadWriter) (bool, error) // true: device consumed everything before it
	Features() []string
}

var dialects = map[string]Dialect{
	"escpos":      escpos{},
	"starprnt":    star{raster: "gs"},
	"starline":    star{raster: "rows"},
	"stargraphic": star{raster: "rows", rasterOnly: true},
	"apg":         apg{},
}

func unsupported(what, driver string) error {
	return fail("unsupported", notSent, "%s is not supported by driver %s", what, driver)
}

func encodeText(s, encoding string) ([]byte, error) {
	var out []byte
	var err error
	switch encoding {
	case "utf8":
		return []byte(s), nil
	case "cp437":
		out, err = charmap.CodePage437.NewEncoder().Bytes([]byte(s))
	case "cp858":
		out, err = charmap.CodePage858.NewEncoder().Bytes([]byte(s))
	case "shiftjis":
		out, err = japanese.ShiftJIS.NewEncoder().Bytes([]byte(s))
	default:
		err = fmt.Errorf("unknown encoding %q", encoding)
	}
	if err != nil {
		return nil, fail("invalid_job", notSent, "text cannot be encoded (%s): %v; use encoding=utf8 or print an image", encoding, err)
	}
	return out, nil
}

// guard breaks DLE EOT/ENQ/DC4 sequences inside raster data: Epson executes
// them in real time, so an image could otherwise pulse the drawer.
func guard(data []byte) []byte {
	out := bytes.Clone(data)
	for i := 0; i+1 < len(out); i++ {
		if out[i] == 0x10 && (out[i+1] == 0x04 || out[i+1] == 0x05 || out[i+1] == 0x14) {
			out[i+1] ^= 0x02 // changes one dot
		}
	}
	return out
}

func le(n int) []byte { return []byte{byte(n), byte(n >> 8)} }

var alignments = map[string]byte{"": 0, "left": 0, "center": 1, "right": 2}

// ---------------------------------------------------------------- ESC/POS

type escpos struct{}

func (escpos) Features() []string {
	return []string{"text", "row", "qr", "image", "cut", "drawer", "status", "fence"}
}

func (e escpos) Encode(j *Job, d *Device) ([]byte, error) {
	var b bytes.Buffer
	w := func(p ...byte) { b.Write(p) }
	w(0x1b, '@')
	switch d.encoding {
	case "cp437":
		w(0x1b, 't', 0)
	case "cp858":
		w(0x1b, 't', 19)
	case "shiftjis": // Japanese-model kanji mode
		w(0x1c, 'C', 1, 0x1c, '&')
	case "utf8": // newer Epson models only
		w(0x1c, '(', 'C', 2, 0, 0x30, 2)
	}
	for _, op := range j.Ops {
		a, ok := alignments[op.Align]
		if !ok {
			return nil, fail("invalid_job", notSent, "unknown alignment")
		}
		switch op.Op {
		case "text", "row":
			s := op.Value
			if op.Op == "row" {
				cols := d.columns
				if op.Double {
					cols /= 2
				}
				s = row(op.Left, op.Right, cols)
			}
			t, err := encodeText(s, d.encoding)
			if err != nil {
				return nil, err
			}
			var bold, size byte
			if op.Bold {
				bold = 1
			}
			if op.Double {
				size = 0x11
			}
			w(0x1b, 'a', a, 0x1b, 'E', bold, 0x1d, '!', size)
			b.Write(t)
			w('\n')
		case "feed":
			w(0x1b, 'd', byte(op.Lines))
		case "qr":
			data := []byte(op.Value)
			w(0x1b, 'a', a)
			w(0x1d, '(', 'k', 4, 0, 49, 65, 50, 0)
			w(0x1d, '(', 'k', 3, 0, 49, 67, byte(op.Size))
			w(0x1d, '(', 'k', 3, 0, 49, 69, 49)
			w(0x1d, '(', 'k')
			b.Write(le(len(data) + 3))
			w(49, 80, 48)
			b.Write(guard(data))
			w(0x1d, '(', 'k', 3, 0, 49, 81, 48)
		case "image":
			m, err := loadBitmap(op.Path, d.dots)
			if err != nil {
				return nil, err
			}
			w(0x1b, 'a', a, 0x1d, 'v', '0', 0)
			b.Write(le(m.rowBytes))
			b.Write(le(m.rows))
			b.Write(guard(m.data))
		case "cut":
			m := byte(66)
			if op.Mode == "full" {
				m = 65
			}
			w(0x1d, 'V', m, 0)
		case "drawer":
			b.Write(e.Pulse(op.Pin, op.Ms))
		default:
			return nil, unsupported("operation "+op.Op, "escpos")
		}
	}
	return b.Bytes(), nil
}

// ESC p m t1 t2: m selects connector pin 2 or 5, times are in 2 ms units.
func (escpos) Pulse(pin, ms int) []byte { return []byte{0x1b, 'p', byte(pin - 1), byte(ms / 2), 250} }

func ask(rw io.ReadWriter, cmd ...byte) (byte, error) {
	if _, err := rw.Write(cmd); err != nil {
		return 0, err
	}
	var r [1]byte
	_, err := io.ReadFull(rw, r[:])
	return r[0], err
}

func (escpos) Status(rw io.ReadWriter) (*Status, error) {
	var r [3]byte
	for i, n := range []byte{1, 2, 4} { // DLE EOT: printer, offline cause, paper
		v, err := ask(rw, 0x10, 0x04, n)
		if err != nil {
			return nil, err
		}
		if v&0x93 != 0x12 {
			return nil, fmt.Errorf("not a real-time status byte: %#x", v)
		}
		r[i] = v
	}
	return &Status{Online: r[0]&0x08 == 0, DrawerHigh: r[0]&0x04 != 0, CoverOpen: r[1]&0x04 != 0,
		PaperNearEnd: r[2]&0x0c != 0, PaperEnd: r[2]&0x60 != 0}, nil
}

// GS r 1 is answered in buffer order, unlike the real-time commands.
func (escpos) Fence(rw io.ReadWriter) (bool, error) {
	_, err := ask(rw, 0x1d, 'r', 1)
	return err == nil, err
}

// ---------------------------------------------------------------- Star

type star struct {
	raster     string // "gs" = ESC GS S, "rows" = ESC * r raster mode
	rasterOnly bool   // TSP100 / II / III: no fonts, no barcode engine
}

func (s star) Features() []string {
	f := []string{"image", "cut", "drawer", "status"}
	if !s.rasterOnly {
		f = append(f, "text", "row", "qr")
	}
	return f
}

func (s star) Encode(j *Job, d *Device) ([]byte, error) {
	var b bytes.Buffer
	w := func(p ...byte) { b.Write(p) }
	w(0x1b, '@')
	if !s.rasterOnly {
		switch d.encoding {
		case "cp437":
			w(0x1b, 0x1d, 't', 1)
		case "cp858":
			w(0x1b, 0x1d, 't', 4)
		case "utf8":
			w(0x1b, 0x1d, ')', 'U', 2, 0, 0x30, 1)
		}
	}
	for _, op := range j.Ops {
		a, ok := alignments[op.Align]
		if !ok {
			return nil, fail("invalid_job", notSent, "unknown alignment")
		}
		if s.rasterOnly && (op.Op == "text" || op.Op == "row" || op.Op == "qr" || op.Op == "feed") {
			return nil, fail("unsupported", notSent, "this printer is raster-only: render %q to a PNG and use image", op.Op)
		}
		switch op.Op {
		case "text", "row":
			v := op.Value
			if op.Op == "row" {
				cols := d.columns
				if op.Double {
					cols /= 2
				}
				v = row(op.Left, op.Right, cols)
			}
			t, err := encodeText(v, d.encoding)
			if err != nil {
				return nil, err
			}
			w(0x1b, 0x1d, 'a', a)
			if op.Bold {
				w(0x1b, 'E')
			} else {
				w(0x1b, 'F')
			}
			var x byte
			if op.Double {
				x = 1
			}
			w(0x1b, 'i', x, x)
			b.Write(t)
			w('\n')
		case "feed":
			w(0x1b, 'a', byte(op.Lines))
		case "qr":
			w(0x1b, 0x1d, 'a', a)
			w(0x1b, 0x1d, 'y', 'S', '0', 2)
			w(0x1b, 0x1d, 'y', 'S', '1', 1)
			w(0x1b, 0x1d, 'y', 'S', '2', byte(op.Size))
			w(0x1b, 0x1d, 'y', 'D', '1', 0)
			b.Write(le(len(op.Value)))
			b.WriteString(op.Value)
			w(0x1b, 0x1d, 'y', 'P')
		case "image":
			m, err := loadBitmap(op.Path, d.dots)
			if err != nil {
				return nil, err
			}
			if s.raster == "gs" {
				w(0x1b, 0x1d, 'a', a, 0x1b, 0x1d, 'S', 1)
				b.Write(le(m.rowBytes))
				b.Write(le(m.rows))
				w(0)
				b.Write(m.data)
				continue
			}
			w(0x1b, '*', 'r', 'A', 0x1b, '*', 'r', 'P', '0', 0)
			for y := 0; y < m.rows; y++ {
				w('b')
				b.Write(le(m.rowBytes))
				b.Write(m.data[y*m.rowBytes : (y+1)*m.rowBytes])
			}
			w(0x1b, '*', 'r', 'B')
		case "cut":
			if s.rasterOnly { // EOT mode 13/9 = feed and partial/full cut, then execute
				mode := "13"
				if op.Mode == "full" {
					mode = "9"
				}
				w(0x1b, '*', 'r', 'A', 0x1b, '*', 'r', 'E')
				b.WriteString(mode)
				w(0, 0x1b, 0x0c, 0x04, 0x1b, '*', 'r', 'B')
				continue
			}
			n := byte(3)
			if op.Mode == "full" {
				n = 2
			}
			w(0x1b, 'd', n)
		case "drawer":
			b.Write(s.Pulse(op.Pin, op.Ms))
		default:
			return nil, unsupported("operation "+op.Op, "star")
		}
	}
	return b.Bytes(), nil
}

// ESC BEL n1 n2 sets on/off time (10 ms units); BEL = drawer 1, SUB = drawer 2.
func (star) Pulse(pin, ms int) []byte {
	drive := byte(0x07)
	if pin == 2 {
		drive = 0x1a
	}
	return []byte{0x1b, 0x07, byte(ms / 10), byte(ms / 10), drive}
}

// ESC ACK SOH requests an automatic-status block. UNVERIFIED on hardware.
func (star) Status(rw io.ReadWriter) (*Status, error) {
	if _, err := rw.Write([]byte{0x1b, 0x06, 0x01}); err != nil {
		return nil, err
	}
	r := make([]byte, 64)
	if _, err := io.ReadAtLeast(rw, r, 7); err != nil {
		return nil, err
	}
	return &Status{Online: r[2]&0x08 == 0, CoverOpen: r[2]&0x20 != 0, DrawerHigh: r[2]&0x04 != 0,
		PaperNearEnd: r[5]&0x04 != 0, PaperEnd: r[5]&0x08 != 0}, nil
}

func (star) Fence(io.ReadWriter) (bool, error) { return false, nil }

// ---------------------------------------------------- standalone serial drawer

type apg struct{}

func (apg) Features() []string                   { return []string{"drawer"} }
func (apg) Encode(*Job, *Device) ([]byte, error) { return nil, unsupported("printing", "apg") }
func (apg) Pulse(int, int) []byte                { return []byte("[[") }
func (apg) Status(io.ReadWriter) (*Status, error) {
	return nil, unsupported("status (CTS/RI wiring)", "apg")
}
func (apg) Fence(io.ReadWriter) (bool, error) { return false, nil }
