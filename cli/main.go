// posdev: one-shot CLI for receipt printers and cash drawers.
// Contract: one JSON line; stdout+exit 0, or stderr+exit 2 (bad request) / 3 (device).
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"go.bug.st/serial"
)

const version = "21.0.5"

// Delivery tells the host whether repeating a request is safe.
const (
	notSent   = "not_sent"  // nothing left this machine: retry is safe
	sent      = "sent"      // bytes handed over, no device acknowledgement
	processed = "processed" // device answered after consuming the job
	unknown   = "unknown"   // failed part-way: never retry automatically
)

type Failure struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Delivery string `json:"delivery"`
}

func (f *Failure) Error() string { return f.Code + ": " + f.Message }

func fail(code, delivery, format string, a ...any) *Failure {
	return &Failure{code, fmt.Sprintf(format, a...), delivery}
}

type options struct {
	command, device, job, out string
	pin, pulseMs, timeoutMs   int
}

func parse(args []string) (o options, err error) {
	o = options{pin: 1, pulseMs: 100, timeoutMs: 15000}
	bad := fail("invalid_arguments", notSent, "usage: posdev <version|ports|capabilities|status|print|render|drawer-open|drawer-status> [--device URI] [--job FILE] [--out FILE] [--pin 1|2] [--pulse-ms N] [--timeout-ms N]")
	if len(args) == 1 && args[0] == "--version" {
		o.command = "version"
		return o, nil
	}
	if len(args) == 0 || len(args)%2 != 1 {
		return o, bad
	}
	o.command = args[0]
	seen := map[string]bool{}
	for i := 1; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		if seen[k] || v == "" {
			return o, bad
		}
		seen[k] = true
		var n *int
		switch k {
		case "--device":
			o.device = v
		case "--job":
			o.job = v
		case "--out":
			o.out = v
		case "--pin":
			n = &o.pin
		case "--pulse-ms":
			n = &o.pulseMs
		case "--timeout-ms":
			n = &o.timeoutMs
		default:
			return o, bad
		}
		if n != nil {
			if *n, err = strconv.Atoi(v); err != nil {
				return o, bad
			}
		}
	}
	// The ceiling stays below the component's 30 s process timeout, so the CLI,
	// not a killed process, reports what happened.
	if o.pin < 1 || o.pin > 2 || o.pulseMs < 20 || o.pulseMs > 500 || o.timeoutMs < 500 || o.timeoutMs > 25000 {
		return o, bad
	}
	return o, nil
}

func run(o options) (map[string]any, error) {
	switch o.command {
	case "version":
		return map[string]any{"version": version}, nil
	case "ports":
		ports, err := serial.GetPortsList()
		if err != nil {
			return nil, fail("enumeration_failed", notSent, "%v", err)
		}
		if ports == nil {
			ports = []string{}
		}
		return map[string]any{"ports": ports}, nil
	}
	dev, err := parseDevice(o.device)
	if err != nil {
		return nil, err
	}
	switch o.command {
	case "capabilities":
		return dev.capabilities(), nil
	case "print", "render":
		job, err := loadJob(o.job)
		if err != nil {
			return nil, err
		}
		if o.command == "render" {
			return render(dev, job, o.out)
		}
		return printJob(dev, job, o)
	case "drawer-open":
		return openDrawer(dev, o)
	case "status", "drawer-status":
		return queryStatus(dev, o)
	}
	return nil, fail("invalid_arguments", notSent, "unknown command %q", o.command)
}

func emit(f *os.File, v map[string]any) {
	v["protocol"] = 1
	b, _ := json.Marshal(v)
	fmt.Fprintln(f, string(b))
}

func exitWith(err error) {
	var f *Failure
	if !errors.As(err, &f) {
		f = fail("internal_error", unknown, "%v", err)
	}
	emit(os.Stderr, map[string]any{"error": f})
	switch f.Code {
	case "invalid_arguments", "invalid_device", "invalid_job", "unsupported":
		os.Exit(2)
	}
	os.Exit(3)
}

func main() {
	o, err := parse(os.Args[1:])
	if err != nil {
		exitWith(err)
	}
	// Serial writes can block forever on a stuck handshake line.
	time.AfterFunc(time.Duration(o.timeoutMs+2000)*time.Millisecond, func() {
		exitWith(fail("deadline_exceeded", unknown, "device did not respond in time"))
	})
	result, err := run(o)
	if err != nil {
		exitWith(err)
	}
	emit(os.Stdout, result)
}
