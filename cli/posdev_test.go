package main

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var opts = options{pin: 1, pulseMs: 100, timeoutMs: 1000}

func device(t *testing.T, uri string) *Device {
	d, err := parseDevice(uri)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// fake answers GS r and DLE EOT like an idle ESC/POS printer.
func fake(t *testing.T, mute bool) (string, chan []byte) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan []byte, 1)
	go func() {
		c, _ := l.Accept()
		var all []byte
		buf := make([]byte, 4096)
		for {
			n, err := c.Read(buf)
			all = append(all, buf[:n]...)
			if !mute && bytes.HasSuffix(all, []byte{0x1d, 'r', 1}) {
				c.Write([]byte{0})
			}
			if !mute && n == 3 && buf[0] == 0x10 {
				c.Write([]byte{0x12})
			}
			if err != nil {
				break
			}
		}
		got <- all
		l.Close()
	}()
	return "tcp://" + l.Addr().String() + "?driver=escpos&openLevel=low", got
}

func TestDrawerPulseBytes(t *testing.T) {
	for driver, want := range map[string][]byte{
		"escpos":   {0x1b, 'p', 0, 50, 250},
		"starprnt": {0x1b, 0x07, 10, 10, 0x07},
		"apg":      []byte("[["),
	} {
		if got := dialects[driver].Pulse(1, 100); !bytes.Equal(got, want) {
			t.Errorf("%s: %x", driver, got)
		}
	}
}

func TestPrintIsFenced(t *testing.T) {
	uri, got := fake(t, false)
	r, err := printJob(device(t, uri), &Job{1, []Op{{Op: "text", Value: clean("A\x1bp\x00B")}}}, opts)
	if err != nil || r["delivery"] != processed {
		t.Fatal(r, err)
	}
	if b := <-got; bytes.Contains(b, []byte{0x1b, 'p'}) {
		t.Fatal("injected drawer command survived")
	}
}

func TestSilenceIsUnknown(t *testing.T) {
	uri, _ := fake(t, true)
	_, err := openDrawer(device(t, uri), opts)
	if f, ok := err.(*Failure); !ok || f.Delivery != unknown {
		t.Fatal(err)
	}
}

func TestRefusedIsNotSent(t *testing.T) {
	_, err := openDrawer(device(t, "tcp://127.0.0.1:1?driver=escpos"), opts)
	if f, ok := err.(*Failure); !ok || f.Delivery != notSent {
		t.Fatal(err)
	}
}

func TestStatus(t *testing.T) {
	uri, _ := fake(t, false)
	r, err := queryStatus(device(t, uri), opts)
	if err != nil {
		t.Fatal(err)
	}
	s := r["status"].(*Status)
	if !s.Online || s.PaperEnd || s.DrawerOpen == nil || !*s.DrawerOpen {
		t.Fatalf("%+v", s)
	}
}

func TestRasterOnlyRejectsText(t *testing.T) {
	_, err := dialects["stargraphic"].Encode(&Job{1, []Op{{Op: "text", Value: "x"}}}, device(t, "tcp://h?driver=stargraphic"))
	if err == nil {
		t.Fatal("accepted")
	}
}

func TestRealtimeGuardAndWideRow(t *testing.T) {
	if bytes.Contains(guard([]byte{0x10, 0x14, 1, 0, 1}), []byte{0x10, 0x14}) {
		t.Fatal("unguarded")
	}
	if got := row("合計", "¥1,400", 20); cells(got) != 20 {
		t.Fatal(cells(got), got)
	}
}

func TestEPOS(t *testing.T) {
	var body string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		io.WriteString(w, `<s:Envelope xmlns:s="x"><s:Body><response success="true" code="" status="6"/></s:Body></s:Envelope>`)
	}))
	defer s.Close()
	r, err := openDrawer(device(t, "epos://"+strings.TrimPrefix(s.URL, "http://")), opts)
	if err != nil || r["delivery"] != processed || !strings.Contains(body, `time="pulse_100"`) {
		t.Fatal(r, err, body)
	}
}
