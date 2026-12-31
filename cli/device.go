// Transport axis: how bytes reach the device. The dialect axis is in dialect.go.
package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"go.bug.st/serial"
)

type Device struct {
	scheme, address, driver, encoding, openLevel, devid string
	columns, dots                                       int
	mode                                                serial.Mode
}

// parseDevice understands, for example:
//
//	tcp://192.168.1.50:9100?driver=escpos
//	serial://COM3?driver=starprnt&baud=38400
//	serial:///dev/cu.usbserial-10?driver=apg
//	epos://192.168.1.60?devid=local_printer
func parseDevice(raw string) (*Device, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return nil, fail("invalid_device", notSent, "device must be a URI such as tcp://host:9100?driver=escpos")
	}
	q := u.Query()
	get := func(k, def string) string {
		if v := q.Get(k); v != "" {
			return v
		}
		return def
	}
	num := func(k string, def int) int {
		n, err := strconv.Atoi(q.Get(k))
		if err != nil || n <= 0 {
			return def
		}
		return n
	}
	d := &Device{scheme: u.Scheme, driver: get("driver", ""), encoding: get("encoding", "cp437"),
		openLevel: get("openLevel", ""), devid: get("devid", "local_printer"),
		columns: num("columns", 48), dots: num("dots", 576)}
	switch u.Scheme {
	case "tcp":
		d.address = u.Host
		if u.Port() == "" {
			d.address = net.JoinHostPort(u.Hostname(), "9100")
		}
	case "serial", "file":
		d.address = u.Host + u.Path // serial://COM3 or serial:///dev/cu.x
		if runtime.GOOS == "windows" && u.Scheme == "file" {
			d.address = strings.TrimPrefix(d.address, "/")
		}
	case "epos", "eposs":
		d.address, d.driver = u.Host, "epos"
	case "spool":
		return nil, fail("unsupported", notSent, "OS print queue transport is not implemented in this sketch")
	default:
		return nil, fail("invalid_device", notSent, "unknown transport %q", u.Scheme)
	}
	if d.address == "" || u.Hostname() == "" && u.Scheme == "tcp" {
		return nil, fail("invalid_device", notSent, "device address is empty")
	}
	if d.driver != "epos" && dialects[d.driver] == nil {
		return nil, fail("invalid_device", notSent, "driver must be escpos, starprnt, starline, stargraphic or apg")
	}
	parity := map[string]serial.Parity{"n": serial.NoParity, "o": serial.OddParity, "e": serial.EvenParity}
	baud, bits, par := 9600, 8, "n"
	if d.driver == "apg" { // factory DIP setting of APG SerialPRO: 9600 7O1
		bits, par = 7, "o"
	}
	d.mode = serial.Mode{BaudRate: num("baud", baud), DataBits: num("data", bits), Parity: parity[get("parity", par)], StopBits: serial.OneStopBit}
	return d, nil
}

// lock serializes CLI processes on this machine that target the same device.
func (d *Device) lock(timeout time.Duration) (func(), error) {
	key := d.address
	if runtime.GOOS == "windows" {
		key = strings.ToUpper(key)
	}
	sum := sha256.Sum256([]byte(key))
	l := flock.New(filepath.Join(os.TempDir(), fmt.Sprintf("posdev-%x.lock", sum[:8])))
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if ok, err := l.TryLockContext(ctx, 50*time.Millisecond); !ok {
		return nil, fail("device_busy", notSent, "another process holds the device: %v", err)
	}
	return func() { _ = l.Unlock() }, nil
}

type port interface {
	io.ReadWriteCloser
	setTimeout(time.Duration)
}

type tcpPort struct{ net.Conn }

func (p tcpPort) setTimeout(t time.Duration) { _ = p.SetDeadline(time.Now().Add(t)) }

type serialPort struct{ serial.Port }

func (p serialPort) setTimeout(t time.Duration) { _ = p.SetReadTimeout(t) }
func (p serialPort) Read(b []byte) (int, error) {
	n, err := p.Port.Read(b)
	if n == 0 && err == nil {
		return 0, os.ErrDeadlineExceeded
	}
	return n, err
}
func (p serialPort) Write(b []byte) (total int, err error) {
	for len(b) > 0 {
		n, err := p.Port.Write(b[:min(len(b), 512)])
		total += n
		if err != nil {
			return total, err
		}
		if err = p.Port.Drain(); err != nil {
			return total, err
		}
		b = b[n:]
	}
	return total, nil
}

type filePort struct{ *os.File }

func (filePort) setTimeout(time.Duration) {}

func (d *Device) open(timeout time.Duration) (port, error) {
	switch d.scheme {
	case "tcp":
		c, err := net.DialTimeout("tcp", d.address, min(timeout, 5*time.Second))
		if err != nil {
			return nil, fail("connect_failed", notSent, "%v", err)
		}
		p := tcpPort{c}
		p.setTimeout(timeout)
		return p, nil
	case "serial":
		s, err := serial.Open(d.address, &d.mode)
		if err != nil {
			return nil, fail("connect_failed", notSent, "%v", err)
		}
		p := serialPort{s}
		p.setTimeout(3 * time.Second)
		return p, nil
	case "file": // dry runs and tests; never overwrites
		f, err := os.OpenFile(d.address, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, fail("connect_failed", notSent, "%v", err)
		}
		return filePort{f}, nil
	}
	return nil, fail("unsupported", notSent, "transport %s cannot stream bytes", d.scheme)
}
