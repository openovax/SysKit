package common

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func TestSummarizeReadErrorsIsSilentWithoutErrors(t *testing.T) {
	if err := SummarizeReadErrors("process scan", nil); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	if err := SummarizeReadErrors("process scan", []error{nil, nil}); err != nil {
		t.Errorf("err = %v, want nil for nil causes", err)
	}
}

func TestSummarizeReadErrorsCountsCausesRatherThanLines(t *testing.T) {
	// The shape a scan of a real macOS machine produces: hundreds of
	// processes the system protects, all failing the same way.
	var errs []error
	for pid := 1; pid <= 300; pid++ {
		errs = append(errs, fmt.Errorf("read process %d command line: invalid argument", pid))
	}
	errs = append(errs, fmt.Errorf("read process 42 executable: %w", domain.ErrProcessNotFound))

	err := SummarizeReadErrors("process scan", errs)
	if err == nil {
		t.Fatal("no error for a partial scan")
	}
	if !errors.Is(err, domain.ErrPartialResult) {
		t.Errorf("err %v is not a partial result", err)
	}

	message := err.Error()
	if lines := strings.Count(message, "\n"); lines != 0 {
		t.Errorf("message spans %d lines, want one:\n%s", lines+1, message)
	}
	if !strings.Contains(message, "300× invalid argument") {
		t.Errorf("message does not count the common cause:\n%s", message)
	}
	if !strings.Contains(message, "1× process not found") {
		t.Errorf("message does not report the single other cause:\n%s", message)
	}
	if len(message) > 300 {
		t.Errorf("message is %d bytes, too long to read:\n%s", len(message), message)
	}
}

func TestSummarizeReadErrorsCountsTheSameCauseTogether(t *testing.T) {
	errs := []error{
		fmt.Errorf("read process 10 name: invalid argument"),
		fmt.Errorf("read process 11 command line: invalid argument"),
		fmt.Errorf("read process 12 name: invalid argument"),
	}
	err := SummarizeReadErrors("process scan", errs)
	if err == nil {
		t.Fatal("no error")
	}
	if got, want := err.Error(), "partial result: process scan: 3× invalid argument"; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
}

func TestSummarizeReadErrorsKeepsTheCauseInTheChain(t *testing.T) {
	cause := errors.New("memory read failed")
	err := SummarizeReadErrors("process scan", []error{fmt.Errorf("read total memory: %w", cause)})
	if !errors.Is(err, cause) {
		t.Errorf("err %v does not chain to its cause", err)
	}
	if !errors.Is(err, domain.ErrPartialResult) {
		t.Errorf("err %v does not report a partial result", err)
	}
}

func TestSummarizeReadErrorsBoundsTheCausesListed(t *testing.T) {
	var errs []error
	for i := 0; i < 10; i++ {
		errs = append(errs, fmt.Errorf("read process %d field: cause %c", i, 'a'+i))
	}
	err := SummarizeReadErrors("process scan", errs)
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), "other causes") {
		t.Errorf("message lists every cause instead of counting the rest:\n%s", err)
	}
	if parts := strings.Split(err.Error(), ", "); len(parts) > maxSummarizedCauses+2 {
		t.Errorf("%d parts, want at most %d:\n%s", len(parts), maxSummarizedCauses+2, err)
	}
}

func TestSummarizeScanErrorsFlattensNestedSummaries(t *testing.T) {
	// A per-process summary folded into a machine-wide one must not count
	// its own text as a cause: that is how "23× 1× no such file" happens.
	inner := SummarizeReadErrors("scan of PID 7", []error{
		fmt.Errorf("read process 7 a: operation not permitted"),
		fmt.Errorf("read process 7 b: operation not permitted"),
	})
	outer := SummarizeReadErrors("file scan", []error{inner})
	if outer == nil {
		t.Fatal("no error")
	}
	if got, want := outer.Error(), "partial result: file scan: 2× operation not permitted"; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
}

func TestSummarizeScanErrorsSeparatesRefusalFromPartialData(t *testing.T) {
	errs := []error{fmt.Errorf("read process 1 x: %w", domain.ErrPermissionDenied)}

	// Nothing was read, so this is a refusal: a script must not be told it
	// got part of the data.
	refusal := SummarizeScanErrors("file scan", errs, false)
	if refusal == nil {
		t.Fatal("no error")
	}
	if errors.Is(refusal, domain.ErrPartialResult) {
		t.Errorf("refusal %v reported as a partial result", refusal)
	}
	if !errors.Is(refusal, domain.ErrPermissionDenied) {
		t.Errorf("refusal %v lost its cause", refusal)
	}
	if strings.Contains(refusal.Error(), "partial result") {
		t.Errorf("refusal message says partial: %q", refusal.Error())
	}

	// Some data survived, so this is a partial answer.
	partial := SummarizeScanErrors("file scan", errs, true)
	if !errors.Is(partial, domain.ErrPartialResult) {
		t.Errorf("partial %v does not report a partial result", partial)
	}
	if !errors.Is(partial, domain.ErrPermissionDenied) {
		t.Errorf("partial %v lost its cause", partial)
	}
}
