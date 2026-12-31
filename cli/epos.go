// Epson ePOS-Print XML over HTTP(S).
package main

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func escape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func eposPulse(pin, ms int) string {
	step := min(max((ms+50)/100, 1), 5) * 100
	return fmt.Sprintf(`<pulse drawer="drawer_%d" time="pulse_%d"/>`, pin, step)
}

func eposBody(j *Job, d *Device) (string, error) {
	var b strings.Builder
	for _, op := range j.Ops {
		if _, ok := alignments[op.Align]; !ok {
			return "", fail("invalid_job", notSent, "unknown alignment")
		}
		align := op.Align
		if align == "" {
			align = "left"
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
			fmt.Fprintf(&b, `<text align="%s" em="%t" dw="%t" dh="%t">%s&#10;</text>`, align, op.Bold, op.Double, op.Double, escape(v))
		case "feed":
			fmt.Fprintf(&b, `<feed line="%d"/>`, op.Lines)
		case "qr":
			fmt.Fprintf(&b, `<symbol type="qrcode_model_2" level="level_m" width="%d" align="%s">%s</symbol>`, max(op.Size, 3), align, escape(op.Value))
		case "image":
			m, err := loadBitmap(op.Path, d.dots)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, `<image width="%d" height="%d" align="%s">%s</image>`, m.rowBytes*8, m.rows, align, base64.StdEncoding.EncodeToString(m.data))
		case "cut":
			b.WriteString(`<cut type="feed"/>`)
		case "drawer":
			b.WriteString(eposPulse(op.Pin, op.Ms))
		default:
			return "", unsupported("operation "+op.Op, "epos")
		}
	}
	return b.String(), nil
}

func eposSend(d *Device, body string, o options) (map[string]any, error) {
	timeout := time.Duration(o.timeoutMs) * time.Millisecond
	unlock, err := d.lock(timeout)
	if err != nil {
		return nil, err
	}
	defer unlock()
	scheme := map[string]string{"epos": "http", "eposs": "https"}[d.scheme]
	endpoint := fmt.Sprintf("%s://%s/cgi-bin/epos/service.cgi?devid=%s&timeout=%d",
		scheme, d.address, url.QueryEscape(d.devid), o.timeoutMs*8/10)
	envelope := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body>` +
		`<epos-print xmlns="http://www.epson-pos.com/schemas/2011/03/epos-print">` + body +
		`</epos-print></s:Body></s:Envelope>`
	client := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Post(endpoint, "text/xml; charset=utf-8", strings.NewReader(envelope))
	if err != nil {
		delivery := unknown
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" || body == "" {
			delivery = notSent
		}
		return nil, fail("http_failed", delivery, "%v", err)
	}
	defer res.Body.Close()
	var reply struct {
		Response struct {
			Success string `xml:"success,attr"`
			Code    string `xml:"code,attr"`
			Status  string `xml:"status,attr"`
		} `xml:"Body>response"`
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if err != nil || res.StatusCode != 200 || xml.Unmarshal(b, &reply) != nil || reply.Response.Success == "" {
		return nil, fail("invalid_response", unknown, "HTTP %d without an ePOS response", res.StatusCode)
	}
	r := reply.Response
	if r.Success != "true" && r.Success != "1" {
		delivery := unknown
		if r.Code == "SchemaError" || r.Code == "DeviceNotFound" || body == "" {
			delivery = notSent
		}
		return nil, fail("device_error", delivery, "ePOS code %q", r.Code)
	}
	v, _ := strconv.ParseUint(r.Status, 10, 32)
	status := &Status{Online: v&0x08 == 0, DrawerHigh: v&0x04 != 0, CoverOpen: v&0x20 != 0,
		PaperNearEnd: v&0x20000 != 0, PaperEnd: v&0x80000 != 0}
	return map[string]any{"delivery": processed, "status": status}, nil
}
