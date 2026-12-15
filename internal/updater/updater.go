// Package updater holds WheelForm Studio's update-check and verified-download
// logic. It is shared by the installed app (app/main.go) and the bootstrap
// web installer (bootstrap/main.go), which previously carried two separate,
// slightly-diverging copies of this logic. Keeping it in one place means a
// fix, or a stricter check, only has to be made once, and it means this
// logic can be unit tested on any platform even though the two programs that
// call it are Windows-only.
package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Manifest is the shape of latest.json in the shared update feed
// (Kisereyli/app-updates).
type Manifest struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	URL     string `json:"url"`
	Notes   string `json:"notes"`
	Size    int64  `json:"size"`
}

const (
	// MaxManifestBytes caps how much of the manifest response we'll ever
	// read. latest.json is a few hundred bytes; this is a sanity ceiling,
	// not a realistic expectation.
	MaxManifestBytes = 1 << 20 // 1 MiB

	// MaxInstallerBytes is the hard ceiling on a downloaded installer,
	// independent of whatever size the manifest claims. A manifest lying
	// about size can't make us read more than this.
	MaxInstallerBytes = 200 << 20 // 200 MiB
)

// ValidationError marks a reason a manifest or download was rejected,
// distinct from a transport error (network down, DNS failure, etc.), so
// callers - and tests - can tell "nothing to install" apart from
// "something was wrong with what we were offered".
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// NewClient returns an http.Client configured the way every update-related
// request should be made: a bounded timeout so a stalled connection can't
// hang the app forever, and a redirect policy that refuses to follow a
// redirect off HTTPS or through more than a few hops - so a compromised or
// misconfigured mirror can't silently redirect a download somewhere
// unexpected.
func NewClient() *http.Client {
	return &http.Client{
		Timeout: 45 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
            return fmt.Errorf("refusing update redirect to %s",req.URL)
		},
	}
}

// Semver parses a strict MAJOR.MINOR.PATCH version string (an optional
// leading "v" is accepted). It rejects anything with a pre-release or
// build suffix, empty components, negative numbers, or zero-padding
// ("01") - WheelForm's feed only ever carries plain stable versions, and
// being strict here means a malformed version is treated as unparseable
// rather than silently misordered.
func Semver(s string) (v [3]int, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return v, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// Newer reports whether candidate is a strictly greater semantic version
// than current. If either side fails to parse, it returns false - an
// update is only ever offered when both versions are unambiguous, never
// on a guess.
func Newer(candidate, current string) bool {
	a, ok1 := Semver(candidate)
	b, ok2 := Semver(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// FetchManifest downloads and parses latest.json from manifestURL using
// client. A non-200 response or a body that doesn't parse as a Manifest is
// reported as an error; no partial or best-effort manifest is ever returned.
func FetchManifest(client *http.Client, manifestURL string) (Manifest, error) {
	var m Manifest
	resp, err := client.Get(manifestURL)
	if err != nil {
		return m, fmt.Errorf("could not reach the update feed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return m, fmt.Errorf("update feed returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, MaxManifestBytes)).Decode(&m); err != nil {
		return m, fmt.Errorf("update feed response could not be parsed: %w", err)
	}
	return m, nil
}

// ValidateManifest checks that m plausibly describes a verifiable installer
// before anything is downloaded: its URL must live under assetPrefix (the
// exact feed folder, not some other path or host - this is what stops a
// manifest from pointing the updater at an arbitrary URL), its digest must
// be a well-formed lowercase SHA-256 hex string, and any stated size must be
// positive and within maxSize. It returns the normalized (lowercased,
// trimmed) digest on success.
func ValidateManifest(m Manifest, assetPrefix string, maxSize int64) (sha string, err error) {
	if m.Version == "" {
		return "", ValidationError("manifest is missing a version")
	}
	v,ok:=Semver(m.Version)
 if !ok||m.Version!=fmt.Sprintf("%d.%d.%d",v[0],v[1],v[2]) {return "",ValidationError("manifest version must be a canonical stable version")}
 if m.URL!=assetPrefix+"WheelForm%20Studio%20Setup%20"+m.Version+".exe" {
  return "",ValidationError("installer URL does not match the official versioned filename")
 }
	sha = strings.ToLower(strings.TrimSpace(m.SHA256))
	if len(sha) != 64 {
		return "", ValidationError("installer digest is not a valid SHA-256 hex string")
	}
	for _, c := range sha {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", ValidationError("installer digest contains non-hex characters")
		}
	}
	if m.Size <= 0 || m.Size > maxSize {
		return "", ValidationError("installer size is missing or exceeds the maximum allowed")
	}
	return sha, nil
}

// Download fetches url with client, enforcing wantSize (when nonzero) and a
// hard ceiling of maxSize, then verifies the result's SHA-256 against
// wantSHA256 (expected as lowercase hex). It returns the downloaded bytes
// only if every check passes; on any mismatch - wrong size, truncated body,
// digest mismatch - it returns an error and the caller must not install
// anything. A response larger than the limit is detected without reading
// the whole thing into memory first.
func Download(client *http.Client, url string, wantSHA256 string, wantSize int64, maxSize int64) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}

	limit := maxSize
	if wantSize > 0 && wantSize < limit {
		limit = wantSize
	}

	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download interrupted: %w", err)
	}
	if int64(len(b)) > limit {
		return nil, ValidationError("download exceeded the expected size")
	}
	if wantSize != 0 && int64(len(b)) != wantSize {
		return nil, ValidationError(fmt.Sprintf("download size %d does not match the %d stated in the manifest", len(b), wantSize))
	}
	sum := sha256.Sum256(b)
	got := hex.EncodeToString(sum[:])
	want := strings.ToLower(strings.TrimSpace(wantSHA256))
	if got != want {
		return nil, ValidationError("downloaded file failed SHA-256 verification")
	}
	return b, nil
}

// Guard prevents two update attempts from running at once (e.g. the launch
// check and the 6-hourly background check firing close together, or the
// manual "check now" button being pressed mid-check). TryEnter reports
// whether the caller acquired the guard; if it returns false, an attempt is
// already in progress and the caller should not start another. Exit must be
// called exactly once for every TryEnter that returned true.
type Guard struct {
	mu sync.Mutex
}

func (g *Guard) TryEnter() bool { return g.mu.TryLock() }
func (g *Guard) Exit()          { g.mu.Unlock() }

// CheckResult is what a single update check found.
type CheckResult struct {
	Available bool
	Manifest  Manifest
}

// Check performs one full update check: fetch the manifest, decide whether
// it describes a genuinely newer, well-formed release than currentVersion.
// It does not download or install anything - that is a separate, explicit
// step so a caller can show release notes and get user approval first (per
// WheelForm's update policy: approval before download/install).
func Check(client *http.Client, manifestURL, assetPrefix, currentVersion string, maxSize int64) (CheckResult, error) {
	m, err := FetchManifest(client, manifestURL)
	if err != nil {
		return CheckResult{}, err
	}
	if !Newer(m.Version, currentVersion) {
		return CheckResult{Available: false, Manifest: m}, nil
	}
	if _, err := ValidateManifest(m, assetPrefix, maxSize); err != nil {
		return CheckResult{}, err
	}
	return CheckResult{Available: true, Manifest: m}, nil
}
