package httpapi

// These tests pin the last step of GET /photos/{photoId}/content, the step that used
// to answer 200 with an empty body. The reader from storage was wrapped in a fake
// seeker, http.ServeContent asked it how long the content was, was told zero, wrote
// Content-Length: 0 and copied nothing. The gallery saw a broken image while the
// original and the thumbnail were both on disk.
//
// Two properties matter and both are asserted: every byte of the stored file arrives,
// and the length the response declares is the length of the variant being served, not
// the size the row recorded for the original.

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
)

// originalSizeBytes is only a number in these tests: it is what item_photos.size_bytes
// holds for a real photo, and it must never end up in a thumbnail response.
const originalSizeBytes = 238797

// contentProbePhotoID is fixed so the ETag built in these tests is predictable.
var contentProbePhotoID = uuid.MustParse("77abb7a7-545b-450a-9831-2ccc77bf1aaa")

// thumbnailBytes stands in for a stored thumbnail. The handler sets the content type,
// so nothing here depends on the bytes being a decodable image.
var thumbnailBytes = append([]byte("jpeg-marker"), bytes.Repeat([]byte("x"), 4085)...)

// storedFile writes content to a file and opens it the way local storage does, so the
// reader under test is the *os.File the endpoint really receives.
func storedFile(t *testing.T, content []byte) *os.File {
	t.Helper()

	path := filepath.Join(t.TempDir(), "thumbnail.jpg")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Errorf("close %s: %v", path, err)
		}
	})

	return f
}

// newContentResponse runs servePhotoContent with the headers getPhotoContent sets
// before it hands the reader over.
func newContentResponse(t *testing.T, rc io.Reader, configure func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/photos/77abb7a7-545b-450a-9831-2ccc77bf1aaa/content?variant=thumbnail", nil)
	if configure != nil {
		configure(req)
	}

	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "image/jpeg")
	rec.Header().Set("Cache-Control", "private")
	rec.Header().Set("ETag", photoContentETag(contentProbePhotoID, "thumbnail", 3))

	servePhotoContent(rec, req, time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC), rc)

	return rec
}

func TestServePhotoContentSendsTheWholeFile(t *testing.T) {
	rec := newContentResponse(t, storedFile(t, thumbnailBytes), nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: want %d, got %d", http.StatusOK, rec.Code)
	}

	// The regression: this used to be an empty body under a 200.
	if got := rec.Body.Len(); got != len(thumbnailBytes) {
		t.Fatalf("body: want %d bytes, got %d", len(thumbnailBytes), got)
	}

	if !bytes.Equal(rec.Body.Bytes(), thumbnailBytes) {
		t.Error("body does not match the stored bytes")
	}

	// The declared length is the length of the thumbnail. The row's size_bytes
	// describes the original, and a response that used it truncated the image.
	if got, want := rec.Header().Get("Content-Length"), strconv.Itoa(len(thumbnailBytes)); got != want {
		t.Errorf("Content-Length: want %q, got %q", want, got)
	}
	if got := rec.Header().Get("Content-Length"); got == strconv.Itoa(originalSizeBytes) {
		t.Errorf("Content-Length carries the original's size_bytes (%d), not the thumbnail's", originalSizeBytes)
	}

	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("Content-Type: want image/jpeg, got %q", got)
	}

	if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
		t.Errorf("Accept-Ranges: want bytes, got %q (range requests would be answered with wrong bytes)", got)
	}
}

func TestServePhotoContentAnswersARangeRequest(t *testing.T) {
	rec := newContentResponse(t, storedFile(t, thumbnailBytes), func(req *http.Request) {
		req.Header.Set("Range", "bytes=4-10")
	})

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status: want %d, got %d", http.StatusPartialContent, rec.Code)
	}

	want := thumbnailBytes[4:11]
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Errorf("range body: want %q, got %q", want, rec.Body.Bytes())
	}
}

func TestServePhotoContentStreamsAReaderThatCannotSeek(t *testing.T) {
	rec := newContentResponse(t, io.NopCloser(bytes.NewReader(thumbnailBytes)), nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: want %d, got %d", http.StatusOK, rec.Code)
	}

	if !bytes.Equal(rec.Body.Bytes(), thumbnailBytes) {
		t.Errorf("body: want all %d bytes, got %d", len(thumbnailBytes), rec.Body.Len())
	}

	// Without a seek the length is unknown before the body is written, so the
	// response must not claim one and must not promise ranges it cannot serve.
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Errorf("Content-Length: want unset, got %q", got)
	}
	if got := rec.Header().Get("Accept-Ranges"); got != "" {
		t.Errorf("Accept-Ranges: want unset, got %q", got)
	}
}

func TestServePhotoContentHeadSendsHeadersOnly(t *testing.T) {
	req := httptest.NewRequest(http.MethodHead, "/api/v1/photos/77abb7a7-545b-450a-9831-2ccc77bf1aaa/content", nil)

	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "image/jpeg")

	servePhotoContent(rec, req, time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC),
		io.NopCloser(bytes.NewReader(thumbnailBytes)))

	if rec.Code != http.StatusOK {
		t.Fatalf("status: want %d, got %d", http.StatusOK, rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("HEAD body: want empty, got %d bytes", rec.Body.Len())
	}
	if rec.Header().Get("Last-Modified") == "" {
		t.Error("Last-Modified: want the photo's updated_at, got nothing (conditional requests cannot be answered)")
	}
}

func TestPhotoContentETagNamesTheVariantAndTheVersion(t *testing.T) {
	thumbnail := photoContentETag(contentProbePhotoID, "thumbnail", 3)

	// One URL path, two different files: the variant has to be part of the validator,
	// or a client that read the thumbnail would accept the original for it.
	if photoContentETag(contentProbePhotoID, "", 3) == thumbnail {
		t.Error("original and thumbnail share an ETag")
	}
	if photoContentETag(contentProbePhotoID, "original", 3) != photoContentETag(contentProbePhotoID, "", 3) {
		t.Error("variant=original and no variant must be the same resource")
	}

	// A re-upload replaces the bytes, so the validator has to move with the version.
	if photoContentETag(contentProbePhotoID, "thumbnail", 4) == thumbnail {
		t.Error("ETag does not change when the photo version does")
	}
}

func TestServePhotoContentAnswersAConditionalRequest(t *testing.T) {
	etag := photoContentETag(contentProbePhotoID, "thumbnail", 3)
	send := func(rc io.Reader) *httptest.ResponseRecorder {
		return newContentResponse(t, rc, func(req *http.Request) {
			req.Header.Set("If-None-Match", etag)
		})
	}

	for name, rc := range map[string]io.Reader{
		"seekable":     storedFile(t, thumbnailBytes),
		"not seekable": io.NopCloser(bytes.NewReader(thumbnailBytes)),
	} {
		rec := send(rc)

		if rec.Code != http.StatusNotModified {
			t.Errorf("%s: status: want %d, got %d", name, http.StatusNotModified, rec.Code)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("%s: body: want empty, got %d bytes", name, rec.Body.Len())
		}
		if got := rec.Header().Get("ETag"); got != etag {
			t.Errorf("%s: ETag: want %q, got %q", name, etag, got)
		}
	}
}
