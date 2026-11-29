package common

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/openovax/syskit/internal/domain"
)

// A scan of a whole machine meets processes it may not read: on macOS the
// system protects its own, on Linux another user's are off limits. That is
// normal, and it is not a failure of the scan.
//
// Joining one error per process would print hundreds of lines for a
// machine doing nothing wrong, which buries the one warning that matters.
// These helpers group the errors by cause and print a count per cause.

// readErrorPattern matches the per-process prefix this package adds, so
// that the summary talks about causes rather than about PIDs: which
// process was unreadable is not what a person needs to decide whether to
// elevate, and the PIDs change from scan to scan.
var readErrorPattern = regexp.MustCompile(`^read process \d+ `)

// maxSummarizedCauses bounds how many distinct causes a warning lists: a
// scan that failed for a dozen different reasons has one problem, not
// twelve.
const maxSummarizedCauses = 4

// SummarizeReadErrors turns the errors of one scan into a single partial
// result error whose message is a count per cause, largest first.
//
// It returns nil for no errors, so a caller can decide on completeness by
// one check.
func SummarizeReadErrors(subject string, errs []error) error {
	return SummarizeScanErrors(subject, errs, true)
}

// SummarizeScanErrors summarizes a scan's errors, and says whether partial
// data was returned.
//
// The distinction matters to a caller and to the exit code: a scan that
// read nothing because everything was refused is a permission error, not a
// partial answer, and reporting it as partial would tell a script that it
// got some of the data when it got none.
func SummarizeScanErrors(subject string, errs []error, partial bool) error {
	if len(errs) == 0 {
		return nil
	}

	counts := make(map[string]int, len(errs))
	for _, err := range flattenCauses(errs) {
		counts[causeOf(err)]++
	}
	if len(counts) == 0 {
		return nil
	}

	type cause struct {
		text  string
		count int
	}
	ranked := make([]cause, 0, len(counts))
	for text, count := range counts {
		ranked = append(ranked, cause{text: text, count: count})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].count != ranked[j].count {
			return ranked[i].count > ranked[j].count
		}
		return ranked[i].text < ranked[j].text
	})

	parts := make([]string, 0, maxSummarizedCauses)
	for i, item := range ranked {
		if i == maxSummarizedCauses {
			parts = append(parts, fmt.Sprintf("%d other causes", len(ranked)-i))
			break
		}
		parts = append(parts, fmt.Sprintf("%d× %s", item.count, item.text))
	}

	// The message is the summary; the errors themselves stay in the
	// chain, so a caller can still ask errors.Is about a specific cause
	// while a person reads a count.
	return &partialError{
		subject: subject,
		summary: strings.Join(parts, ", "),
		causes:  errs,
		partial: partial,
	}
}

// partialError is a partial result whose message is a count per cause and
// whose chain holds the errors that made it partial.
type partialError struct {
	subject string
	summary string
	causes  []error
	partial bool
}

func (e *partialError) Error() string {
	if !e.partial {
		return fmt.Sprintf("%s: %s", e.subject, e.summary)
	}
	return fmt.Sprintf("%s: %s: %s", domain.ErrPartialResult.Error(), e.subject, e.summary)
}

// Is reports the partial result, when there was one, and every error that
// caused it.
func (e *partialError) Is(target error) bool {
	if target == domain.ErrPartialResult {
		return e.partial
	}
	for _, cause := range e.causes {
		if errors.Is(cause, target) {
			return true
		}
	}
	return false
}

// Unwrap exposes the causes to errors.Is and errors.As.
func (e *partialError) Unwrap() []error {
	if !e.partial {
		return e.causes
	}
	return append([]error{domain.ErrPartialResult}, e.causes...)
}

// flattenCauses expands joined errors into their individual causes, so
// that summarizing a summary does not count the summary's text as a cause.
// A joined error's message is its children's messages one per line, which
// is readable once and nonsense twice.
func flattenCauses(errs []error) []error {
	out := make([]error, 0, len(errs))
	for _, err := range errs {
		if err == nil {
			continue
		}
		if err == domain.ErrPartialResult {
			continue
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			out = append(out, flattenCauses(joined.Unwrap())...)
			continue
		}
		out = append(out, err)
	}
	return out
}

// causeOf strips the part of a message that varies per process, leaving
// what went wrong.
func causeOf(err error) string {
	message := err.Error()
	message = readErrorPattern.ReplaceAllString(message, "")
	// A per-process wrapper ends with the same words whatever the PID:
	// keep the reason, drop the rest of the sentence before it.
	if index := strings.LastIndex(message, ": "); index >= 0 && index+2 < len(message) {
		reason := strings.TrimSpace(message[index+2:])
		if reason != "" {
			return reason
		}
	}
	return message
}

// isPartial reports whether err is a partial result this package produced,
// for a caller that wants to tell "some processes were unreadable" from
// "the scan failed".
func isPartial(err error) bool {
	return errors.Is(err, domain.ErrPartialResult)
}
