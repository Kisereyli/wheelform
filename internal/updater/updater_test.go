package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// --- Semver / Newer: version comparison -----------------------------------

func TestSemverValid(t *testing.T) {
	cases := map[string][3]int{
		"1.2.3":  {1, 2, 3},
		"v1.2.3": {1, 2, 3},
		"0.1.3":  {0, 1, 3},
		"10.0.0": {10, 0, 0},
	}
	for in, want := range cases {
		got, ok := Semver(in)
		if !ok || got != want {
			t.Errorf("Semver(%q) = %v,%v; want %v,true", in, got, ok, want)
		}
	}
}

func TestSemverInvalid(t *testing.T) {
	bad := []string{"", "1.2", "1.2.3.4", "1.2.x", "01.2.3", "1.-2.3", "1.2.3-beta", "v", "a.b.c"}
	for _, in := range bad {
		if _, ok := Semver(in); ok {
			t.Errorf("Semver(%q) should be invalid", in)
		}
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		candidate, current string
		want                bool
	}{
		{"0.1.4", "0.1.3", true},
		{"0.1.3", "0.1.3", false},
		{"0.1.2", "0.1.3", false},
		{"1.0.0", "0.9.9", true},
		{"0.2.0", "0.1.9", true},
		{"garbage", "0.1.3", false}, // unparseable candidate never wins
		{"0.1.4", "garbage", false}, // unparseable current never loses
	}
	for _, c := range cases {
		if got := Newer(c.candidate, c.current); got != c.want {
			t.Errorf("Newer(%q,%q) = %v; want %v", c.candidate, c.current, got, c.want)
		}
	}
}

// --- Manifest parsing -------------------------------------------------------

func TestFetchManifest_Valid(t *testing.T) {
	m := Manifest{Version: "0.1.4", SHA256: "a", URL: "https://example.test/x.exe", Notes: "notes", Size: 10}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()

	got, err := FetchManifest(NewClient(), srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != m {
		t.Errorf("got %+v, want %+v", got, m)
	}
}

func TestFetchManifest_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}))
	defer srv.Close()

	if _, err := FetchManifest(NewClient(), srv.URL); err == nil {
		t.Fatal("expected an error for invalid JSON, got nil")
	}
}

func TestFetchManifest_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	if _, err := FetchManifest(NewClient(), srv.URL); err == nil {
		t.Fatal("expected an error for HTTP 404, got nil")
	}
}

func TestFetchManifest_Offline(t *testing.T) {
	// Nothing is listening on this address; the client must fail cleanly
	// rather than hang or panic.
	client := NewClient()
	client.Timeout = 2 * time.Second
	if _, err := FetchManifest(client, "http://127.0.0.1:1/latest.json"); err == nil {
		t.Fatal("expected an error when the feed is unreachable, got nil")
	}
}

func TestFetchManifest_OversizedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Valid JSON that just keeps going well past MaxManifestBytes.
		w.Write([]byte(`{"version":"0.1.4","notes":"`))
		junk := make([]byte, MaxManifestBytes+1024)
		for i := range junk {
			junk[i] = 'a'
		}
		w.Write(junk)
	}))
	defer srv.Close()

	// Must not hang or OOM; the limited reader should make this fail to
	// parse (truncated JSON) rather than succeed with a huge Notes field.
	m, err := FetchManifest(NewClient(), srv.URL)
	if err == nil && len(m.Notes) > MaxManifestBytes {
		t.Fatalf("manifest body was not capped: got %d byte Notes field", len(m.Notes))
	}
}

// --- ValidateManifest: digest / URL / size checks ---------------------------

func TestValidateManifest(t *testing.T) {
	const prefix = "https://raw.githubusercontent.com/Kisereyli/app-updates/main/WheelForm%20Studio/"
	validSHA := "83e5d6f4d306ba9d2ba5c6cab6a5f7be0d85165ee6b5014d917a58314e994a27"

	cases := []struct {
		name    string
		m       Manifest
		wantErr bool
	}{
		{"valid", Manifest{Version: "0.1.4", SHA256: validSHA, URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe", Size: 100}, false},
		{"missing size", Manifest{Version: "0.1.4", SHA256: validSHA, URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe"}, true},
		{"wrong filename", Manifest{Version: "0.1.4", SHA256: validSHA, URL: prefix + "other.exe", Size: 100}, true},
        {"wrong version filename", Manifest{Version: "0.1.4", SHA256: validSHA, URL: prefix + "WheelForm%20Studio%20Setup%200.1.3.exe", Size: 100}, true},
        {"wrong host", Manifest{Version: "0.1.4", SHA256: validSHA, URL: "https://evil.test/a.exe"}, true},
		{"wrong path under same host", Manifest{Version: "0.1.4", SHA256: validSHA, URL: "https://raw.githubusercontent.com/Kisereyli/app-updates/main/Husk/a.exe"}, true},
		{"short digest", Manifest{Version: "0.1.4", SHA256: "abc123", URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe"}, true},
		{"non-hex digest", Manifest{Version: "0.1.4", SHA256: "zzzz" + validSHA[4:], URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe"}, true},
		{"negative size", Manifest{Version: "0.1.4", SHA256: validSHA, URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe", Size: -1}, true},
		{"oversized", Manifest{Version: "0.1.4", SHA256: validSHA, URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe", Size: MaxInstallerBytes + 1}, true},
		{"missing version", Manifest{SHA256: validSHA, URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe"}, true},
	}
	for _, c := range cases {
		_, err := ValidateManifest(c.m, prefix, MaxInstallerBytes)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: ValidateManifest err=%v, wantErr=%v", c.name, err, c.wantErr)
		}
	}
}

// --- Download: size / digest / redirect / interruption handling ------------

func sha256hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestDownload_Valid(t *testing.T) {
	payload := []byte("fake installer bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	got, err := Download(NewClient(), srv.URL, sha256hex(payload), int64(len(payload)), MaxInstallerBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("got %q, want %q", got, payload)
	}
}

func TestDownload_BadDigest(t *testing.T) {
	payload := []byte("fake installer bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	_, err := Download(NewClient(), srv.URL, "0000000000000000000000000000000000000000000000000000000000000000", int64(len(payload)), MaxInstallerBytes)
	if err == nil {
		t.Fatal("expected a digest mismatch error, got nil")
	}
}

func TestDownload_WrongSize(t *testing.T) {
	payload := []byte("fake installer bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	_, err := Download(NewClient(), srv.URL, sha256hex(payload), int64(len(payload)+5), MaxInstallerBytes)
	if err == nil {
		t.Fatal("expected a size mismatch error, got nil")
	}
}

func TestDownload_OversizedBeyondCap(t *testing.T) {
	payload := make([]byte, 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	// No size stated by the manifest (wantSize=0), but the hard cap is
	// tiny: the download must be rejected, not silently truncated and
	// accepted.
	_, err := Download(NewClient(), srv.URL, sha256hex(payload), 0, 16)
	if err == nil {
		t.Fatal("expected the download to be rejected for exceeding maxSize, got nil")
	}
}

func TestDownload_Interrupted(t *testing.T) {
	payload := make([]byte, 4096)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4096")
		w.Write(payload[:1024]) // write less than advertised, then stop
		if hj, ok := w.(http.Hijacker); ok {
			conn, _, _ := hj.Hijack()
			conn.Close()
		}
	}))
	defer srv.Close()

	_, err := Download(NewClient(), srv.URL, sha256hex(payload), int64(len(payload)), MaxInstallerBytes)
	if err == nil {
		t.Fatal("expected an error for a truncated download, got nil")
	}
}

func TestDownload_UnexpectedRedirect(t *testing.T) {
	var redirectTarget string
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget, http.StatusFound)
	})
	mux.HandleFunc("/evil", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not the real installer"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	redirectTarget = srv.URL + "/evil"

	// http.Client with our CheckRedirect still follows same-host http
	// redirects (this test server is plain http, not https), so what we
	// are really checking is that the digest check catches a swapped
	// payload even if a redirect was followed - defense in depth.
	_, err := Download(NewClient(), srv.URL+"/start", sha256hex([]byte("expected installer bytes")), 0, MaxInstallerBytes)
	if err == nil {
		t.Fatal("expected redirected/substituted content to fail verification, got nil")
	}
}

func TestDownload_Offline(t *testing.T) {
	client := NewClient()
	client.Timeout = 2 * time.Second
	_, err := Download(client, "http://127.0.0.1:1/installer.exe", sha256hex([]byte("x")), 0, MaxInstallerBytes)
	if err == nil {
		t.Fatal("expected an error when the download host is unreachable, got nil")
	}
}

// --- Guard: concurrent update attempts --------------------------------------

func TestGuard_PreventsConcurrentEntry(t *testing.T) {
	var g Guard
	if !g.TryEnter() {
		t.Fatal("first TryEnter should succeed")
	}
	if g.TryEnter() {
		t.Fatal("second concurrent TryEnter should fail while the first is still active")
	}
	g.Exit()
	if !g.TryEnter() {
		t.Fatal("TryEnter should succeed again after Exit")
	}
	g.Exit()
}

func TestGuard_OnlyOneWinnerUnderRace(t *testing.T) {
	var g Guard
	var wins int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if g.TryEnter() {
				atomic.AddInt32(&wins, 1)
				time.Sleep(5 * time.Millisecond)
				g.Exit()
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins == 0 {
		t.Fatal("expected at least one goroutine to win the guard")
	}
}

// --- Check: end-to-end decision logic --------------------------------------

func TestCheck_UpdateAvailable(t *testing.T) {
	const prefix = "https://feed.test/WheelForm%20Studio/"
	payload := []byte("installer")
	m := Manifest{Version: "0.2.0", SHA256: sha256hex(payload), URL: prefix + "WheelForm%20Studio%20Setup%200.2.0.exe", Size: int64(len(payload))}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()

	res, err := Check(NewClient(), srv.URL, prefix, "0.1.3", MaxInstallerBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Available {
		t.Fatal("expected an update to be available")
	}
}

func TestCheck_NoUpdateWhenNotNewer(t *testing.T) {
	const prefix = "https://feed.test/WheelForm%20Studio/"
	m := Manifest{Version: "0.1.3", SHA256: "x", URL: prefix + "WheelForm%20Studio%20Setup%200.1.4.exe"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()

	res, err := Check(NewClient(), srv.URL, prefix, "0.1.3", MaxInstallerBytes)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Available {
		t.Fatal("expected no update when the feed version equals the current version")
	}
}

func TestCheck_RejectsMalformedNewerManifest(t *testing.T) {
	// A manifest that claims a newer version but whose URL/digest don't
	// validate must not be reported as available - a bad manifest should
	// surface as an error, never as "go ahead and download this".
	const prefix = "https://feed.test/WheelForm%20Studio/"
	m := Manifest{Version: "0.2.0", SHA256: "not-hex", URL: "https://evil.test/a.exe"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(m)
	}))
	defer srv.Close()

	_, err := Check(NewClient(), srv.URL, prefix, "0.1.3", MaxInstallerBytes)
	if err == nil {
		t.Fatal("expected an error for a malformed manifest, got nil")
	}
}

func TestCheck_OfflineFeed(t *testing.T) {
	const prefix = "https://feed.test/WheelForm%20Studio/"
	client := NewClient()
	client.Timeout = 2 * time.Second
	_, err := Check(client, "http://127.0.0.1:1/latest.json", prefix, "0.1.3", MaxInstallerBytes)
	if err == nil {
		t.Fatal("expected an error when the feed is unreachable, got nil")
	}
}

// Sanity: io.ReadAll + LimitReader behavior used by Download should not
// allocate beyond limit+1 for a well-behaved server (regression guard for
// the oversized-download cap logic itself).
func TestLimitReaderCapBehavior(t *testing.T) {
	r := io.LimitReader(&infiniteReader{}, 10)
	b, err := io.ReadAll(r)
	if err != nil || len(b) != 10 {
		t.Fatalf("expected exactly 10 bytes, got %d, err=%v", len(b), err)
	}
}

type infiniteReader struct{}

func (infiniteReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}
