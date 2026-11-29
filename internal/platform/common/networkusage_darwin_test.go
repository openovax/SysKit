//go:build darwin

package common

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// nettopSample is the shape nettop -P -L 1 -x printed on this project's
// own machine: a header, then time, name.pid, empty interface and state,
// and the cumulative counters.
const nettopSample = `time,,interface,state,bytes_in,bytes_out,rx_dupe,rx_ooo,re-tx,rtt_avg,rcvsize,tx_win,tc_class,tc_mgt,cc_algo,P,C,R,W,arch,
13:03:19.887631,launchd.1,,,0,0,0,0,0,,,,,,,,,,,,
13:03:19.887641,remoted.139,,,1033698,1434788,0,0,0,,,,,,,,,,,,
13:03:19.887645,Google Chrome H.1939,,,1745586,54305,0,0,0,,,,,,,,,,,,
`

func TestParseNettopReadsEachProcessesTotals(t *testing.T) {
	usage, err := parseNettop(nettopSample)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(usage) != 3 {
		t.Fatalf("%d rows, want three: %+v", len(usage), usage)
	}
	if usage[0].PID != 1 || usage[0].RecvBytes != 0 || usage[0].SendBytes != 0 {
		t.Errorf("first = %+v, want launchd's zero counters", usage[0])
	}
	if usage[1].PID != 139 || usage[1].RecvBytes != 1033698 || usage[1].SendBytes != 1434788 {
		t.Errorf("second = %+v, want remoted's counters", usage[1])
	}
	// The name is truncated and holds spaces; only the PID after the last
	// dot identifies the process.
	if usage[2].PID != 1939 || usage[2].RecvBytes != 1745586 || usage[2].SendBytes != 54305 {
		t.Errorf("third = %+v, want the Chrome helper's counters", usage[2])
	}
}

func TestParseNettopRejectsAMalformedRow(t *testing.T) {
	if _, err := parseNettop("garbage\n"); err == nil {
		t.Fatal("a malformed row was accepted")
	}
	if _, err := parseNettop("time,x\n13:00:00.0,remoted.notapid,,,1,2\n"); err == nil {
		t.Fatal("a row without a numeric PID was accepted")
	}
}

func TestParseNettopKeepsADotInTheNameOutOfThePID(t *testing.T) {
	usage, err := parseNettop("13:00:00.0,com.apple.WebKit.WebContent.4242,,,1,2\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(usage) != 1 || usage[0].PID != 4242 {
		t.Fatalf("usage = %+v, want the PID after the last dot", usage)
	}
}

func TestProcessNetworkUsageReportsTheCommandFailure(t *testing.T) {
	provider := &ProcessNetworkUsageProvider{run: func(context.Context) ([]byte, error) {
		return nil, errors.New("no nettop")
	}}
	if _, err := provider.ProcessNetworkUsage(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "nettop") {
		t.Fatalf("error = %v, want the nettop context", err)
	}
}

func TestProcessNetworkUsageStopsWhenTheCallerIsGone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &ProcessNetworkUsageProvider{run: func(context.Context) ([]byte, error) {
		t.Error("the command ran after the caller cancelled")
		return nil, nil
	}}
	if _, err := provider.ProcessNetworkUsage(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
