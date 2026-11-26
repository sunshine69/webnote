package app

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	m "github.com/sunshine69/webnote-go/models"
)

// onetimeRouter routes exactly like main.go, so the {secret_id} path value is
// populated when the handler runs.
func onetimeRouter() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("/nocsrf/onetimesec/generate", GenerateOnetimeSecURL)
	router.HandleFunc("/nocsrf/onetimesec/{secret_id}", GetOnetimeSecret)
	return router
}

// onetimeGenerate calls the generate handler and returns the share link handed
// back to the browser.
func onetimeGenerate(t *testing.T, secret string) *url.URL {
	t.Helper()
	form := url.Values{}
	form.Set("sec_content", secret)
	form.Set("base_url", "http://example.com")
	req := httptest.NewRequest("POST", "/nocsrf/onetimesec/generate", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	onetimeRouter().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("generate status %d body %s", rec.Code, rec.Body.String())
	}
	m2 := regexp.MustCompile(`"link":"([^"]+)"`).FindStringSubmatch(rec.Body.String())
	if m2 == nil {
		t.Fatalf("no link in response %s", rec.Body.String())
	}
	shareURL, e := url.Parse(m2[1])
	if e != nil {
		t.Fatalf("link is not a valid url: %v (%s)", e, m2[1])
	}
	return shareURL
}

// visitOnetime walks the browser path for a one time link: the display-<id>
// intermediate page, then the final page that decrypts the note. Returns the
// decrypted secret the browser received, the final URL, and the last response.
func visitOnetime(t *testing.T, shareURL *url.URL) (string, string, *http.Response) {
	t.Helper()
	router := onetimeRouter()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", shareURL.RequestURI(), nil))
	if rec.Code != http.StatusOK {
		return "", "", rec.Result()
	}
	href := regexp.MustCompile(`href="([^"]+)"`).FindStringSubmatch(rec.Body.String())
	if href == nil {
		t.Fatalf("no link in intermediate page: %s", rec.Body.String())
	}
	if !strings.Contains(href[1], "k=") {
		t.Fatalf("intermediate page dropped the k= key param: %s", href[1])
	}
	final, e := url.Parse(href[1])
	if e != nil {
		t.Fatalf("intermediate link not a url: %v", e)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", final.RequestURI(), nil))
	if rec.Code != http.StatusOK {
		return "", final.RequestURI(), rec.Result()
	}
	got := regexp.MustCompile(`id="secret-b64" style="display:none">([^<]*)<`).FindStringSubmatch(rec.Body.String())
	if got == nil {
		t.Fatalf("no secret payload in display page: %s", rec.Body.String())
	}
	plain, e := base64.StdEncoding.DecodeString(got[1])
	if e != nil {
		t.Fatalf("payload is not valid base64: %v", e)
	}
	return string(plain), final.RequestURI(), rec.Result()
}

// The full flow: link carries a 16 char key, and the secret comes back byte for
// byte after decryption (incl. markup, unicode, newlines, tab).
func TestOnetimeSecretEncryptedRoundTrip(t *testing.T) {
	secret := "p@ss <b>wörd</b> & \"quotes\"\nmulti line\tand a tab"
	shareURL := onetimeGenerate(t, secret)

	key := shareURL.Query().Get("k")
	if key == "" {
		t.Fatalf("share link has no k= param: %s", shareURL)
	}
	if len(key) != onetimeKeyLen {
		t.Fatalf("key length is %d, want %d", len(key), onetimeKeyLen)
	}
	if !strings.HasPrefix(shareURL.Path, "/nocsrf/onetimesec/display-") {
		t.Fatalf("unexpected share path: %s", shareURL.Path)
	}

	got, _, resp := visitOnetime(t, shareURL)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("display page status %d", resp.StatusCode)
	}
	if got != secret {
		t.Fatalf("decrypted secret mismatch\n got %q\nwant %q", got, secret)
	}
}

// The note row must only ever hold ciphertext, never the plaintext secret.
func TestOnetimeSecretStoredEncrypted(t *testing.T) {
	secret := "PLAINTEXT-MARKER-xyz"
	shareURL := onetimeGenerate(t, secret)
	noteID := strings.TrimPrefix(strings.Split(strings.TrimPrefix(shareURL.Path, "/nocsrf/onetimesec/display-"), "?")[0], "")

	note := m.GetNote(noteID)
	if note == nil {
		t.Fatalf("note %s not found", noteID)
	}
	defer note.Delete()
	if note.Content == "" {
		t.Fatalf("note content is empty")
	}
	if strings.Contains(note.Content, secret) {
		t.Fatalf("note still holds the plaintext secret: %q", note.Content)
	}
}

// Every link gets its own random key, even for identical secret text.
func TestOnetimeSecretUniqueKeyPerLink(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		k := onetimeGenerate(t, "same-secret-text").Query().Get("k")
		if seen[k] {
			t.Fatalf("key %q reused across links", k)
		}
		seen[k] = true
	}
}

// A corrupted key must not display the secret, and must still burn the note.
func TestOnetimeSecretWrongKeyRejected(t *testing.T) {
	shareURL := onetimeGenerate(t, "some secret")
	q := shareURL.Query()
	k := q.Get("k")
	if len(k) < 2 {
		t.Fatalf("unexpected key %q", k)
	}
	q.Set("k", "x"+k[1:]) // single character change
	shareURL.RawQuery = q.Encode()

	_, _, resp := visitOnetime(t, shareURL)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("wrong key gave status %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

// Without k= there is nothing to decrypt with.
func TestOnetimeSecretMissingKeyRejected(t *testing.T) {
	shareURL := onetimeGenerate(t, "another secret")
	noteID := strings.Split(strings.TrimPrefix(shareURL.Path, "/nocsrf/onetimesec/display-"), "?")[0]
	rec := httptest.NewRecorder()
	onetimeRouter().ServeHTTP(rec, httptest.NewRequest("GET", "/nocsrf/onetimesec/"+noteID, nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing key gave status %d, want %d", rec.Code, http.StatusBadRequest)
	}
	// The secret was still there to be read, so it is not consumed by a bad request.
	rec = httptest.NewRecorder()
	onetimeRouter().ServeHTTP(rec, httptest.NewRequest("GET", shareURL.RequestURI(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("intermediate page after missing key gave status %d", rec.Code)
	}
	href := regexp.MustCompile(`href="([^"]+)"`).FindStringSubmatch(rec.Body.String())
	rec = httptest.NewRecorder()
	onetimeRouter().ServeHTTP(rec, httptest.NewRequest("GET", strings.TrimPrefix(href[1], "http://example.com"), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("read after missing key gave status %d, want 200", rec.Code)
	}
}

// Still one-time-only: the second read of the same link finds no note.
func TestOnetimeSecretIsOneTime(t *testing.T) {
	shareURL := onetimeGenerate(t, "single use secret")
	_, finalURI, resp := visitOnetime(t, shareURL)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first read status %d", resp.StatusCode)
	}
	rec := httptest.NewRecorder()
	onetimeRouter().ServeHTTP(rec, httptest.NewRequest("GET", finalURI, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second read status %d, want %d", rec.Code, http.StatusNotFound)
	}
}
