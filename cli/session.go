// Operations: lock, encode, open, write, confirm.
package main

import (
	"os"
	"time"
)

func (d *Device) capabilities() map[string]any {
	features := []string{"text", "row", "qr", "image", "cut", "drawer", "status", "fence"}
	if d.driver != "epos" {
		features = dialects[d.driver].Features()
	}
	return map[string]any{"driver": d.driver, "transport": d.scheme, "features": features, "columns": d.columns, "dots": d.dots}
}

func deliver(d *Device, data []byte, o options) (map[string]any, error) {
	timeout := time.Duration(o.timeoutMs) * time.Millisecond
	unlock, err := d.lock(timeout)
	if err != nil {
		return nil, err
	}
	defer unlock()
	p, err := d.open(timeout)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	if n, err := p.Write(data); err != nil {
		return nil, fail("write_failed", unknown, "after %d of %d bytes: %v", n, len(data), err)
	}
	delivery := sent
	if d.scheme != "file" {
		ok, err := dialects[d.driver].Fence(p)
		if err != nil {
			return nil, fail("no_confirmation", unknown, "data was written but the device did not answer: %v", err)
		}
		if ok {
			delivery = processed
		}
	}
	return map[string]any{"delivery": delivery, "bytes": len(data)}, nil
}

func printJob(d *Device, j *Job, o options) (map[string]any, error) {
	if d.driver == "epos" {
		body, err := eposBody(j, d)
		if err != nil {
			return nil, err
		}
		return eposSend(d, body, o)
	}
	data, err := dialects[d.driver].Encode(j, d)
	if err != nil {
		return nil, err
	}
	return deliver(d, data, o)
}

// render writes the exact payload to a new file without touching the device.
func render(d *Device, j *Job, out string) (map[string]any, error) {
	var data []byte
	var err error
	if d.driver == "epos" {
		var s string
		s, err = eposBody(j, d)
		data = []byte(s)
	} else {
		data, err = dialects[d.driver].Encode(j, d)
	}
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fail("invalid_arguments", notSent, "--out must name a new file: %v", err)
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return nil, fail("write_failed", notSent, "%v", err)
	}
	return map[string]any{"delivery": notSent, "bytes": len(data)}, nil
}

func openDrawer(d *Device, o options) (map[string]any, error) {
	if d.driver == "epos" {
		return eposSend(d, eposPulse(o.pin, o.pulseMs), o)
	}
	return deliver(d, dialects[d.driver].Pulse(o.pin, o.pulseMs), o)
}

func queryStatus(d *Device, o options) (map[string]any, error) {
	var result map[string]any
	var status *Status
	if d.driver == "epos" { // an empty document returns the status word
		r, err := eposSend(d, "", o)
		if err != nil {
			return nil, err
		}
		status, result = r["status"].(*Status), r
	} else {
		if d.scheme == "file" {
			return nil, unsupported("status", "file transport")
		}
		timeout := time.Duration(o.timeoutMs) * time.Millisecond
		unlock, err := d.lock(timeout)
		if err != nil {
			return nil, err
		}
		defer unlock()
		p, err := d.open(timeout)
		if err != nil {
			return nil, err
		}
		defer p.Close()
		p.setTimeout(min(timeout, 3*time.Second))
		if status, err = dialects[d.driver].Status(p); err != nil {
			if f, ok := err.(*Failure); ok {
				return nil, f
			}
			return nil, fail("status_failed", notSent, "%v", err)
		}
		result = map[string]any{"status": status}
	}
	// Signal polarity depends on the drawer's wiring, so never guess "open".
	if d.openLevel == "high" || d.openLevel == "low" {
		open := status.DrawerHigh == (d.openLevel == "high")
		status.DrawerOpen = &open
	}
	result["delivery"] = sent
	return result, nil
}
