package desktopui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Asking the release source about newer versions.
//
// The source answers with one small JSON document:
//
//	{"version": "0.2.0", "url": "https://example.com/download", "notes": "..."}
//
// or, when it is GitHub's "latest release" endpoint, with GitHub's own
// names: tag_name, html_url and body. Either is read with a timeout and a
// size limit: a settings page asking for a version must not be able to hang
// the app or fill its memory when the network or the server misbehaves.

// releaseTimeout bounds the whole check.
const releaseTimeout = 8 * time.Second

// maxReleaseBody bounds what is read from the source. The app's own
// document is a few hundred bytes; GitHub's release document is tens of
// kilobytes, because it lists every asset of the release, so the limit is
// generous while still keeping a wrong answer small.
const maxReleaseBody = 256 << 10

// fetchRelease reads the release document.
func fetchRelease(ctx context.Context, source string) (releaseInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return releaseInfo{}, fmt.Errorf("ask %s: %w", source, err)
	}
	request.Header.Set("Accept", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return releaseInfo{}, fmt.Errorf("ask %s: %w", source, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return releaseInfo{}, fmt.Errorf("ask %s: the server answered %s", source, response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxReleaseBody))
	if err != nil {
		return releaseInfo{}, fmt.Errorf("read %s: %w", source, err)
	}
	var release releaseInfo
	if err := json.Unmarshal(body, &release); err != nil {
		return releaseInfo{}, fmt.Errorf("read %s: %w", source, err)
	}
	release = release.normalized()
	if strings.TrimSpace(release.Version) == "" {
		return releaseInfo{}, fmt.Errorf("read %s: no version in the answer", source)
	}
	return release, nil
}

// normalized fills the version, url and notes from GitHub's release
// document when the app's own names are absent. The tag's "v" prefix is
// dropped, as this build reports its version without one.
func (r releaseInfo) normalized() releaseInfo {
	if r.Version == "" {
		r.Version = strings.TrimPrefix(strings.TrimSpace(r.TagName), "v")
	}
	if r.URL == "" {
		r.URL = r.HTMLURL
	}
	if r.Notes == "" {
		r.Notes = r.Body
	}
	return r
}

// newerThan reports whether candidate is a later version than current.
//
// Versions are compared number by number, so "0.10.0" is newer than
// "0.9.0" where a string comparison would say the opposite. A suffix, as
// in "1.0.0-beta", is ignored: a pre-release of the same numbers is not
// what a person waiting for an update wants offered as newer.
func newerThan(candidate, current string) bool {
	want := versionNumbers(candidate)
	have := versionNumbers(current)
	if len(want) == 0 || len(have) == 0 {
		return false
	}
	for i := 0; i < len(want) || i < len(have); i++ {
		var a, b int
		if i < len(want) {
			a = want[i]
		}
		if i < len(have) {
			b = have[i]
		}
		if a != b {
			return a > b
		}
	}
	return false
}

// versionNumbers reads the leading numbers of a version.
func versionNumbers(version string) []int {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		return nil
	}
	// A pre-release or build suffix ends the numbers that matter.
	if index := strings.IndexAny(version, "-+"); index >= 0 {
		version = version[:index]
	}
	parts := strings.Split(version, ".")
	numbers := make([]int, 0, len(parts))
	for _, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		numbers = append(numbers, number)
	}
	return numbers
}
