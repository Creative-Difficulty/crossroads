package uploads_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/scherepi/crossroads-backend/uploads"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// mp4Bytes is the start of an MP4 video: its ftyp box.
var mp4Bytes = []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom\x00\x00\x00\x08free")

// fileOf is data as uploads.Read hands it on.
func fileOf(data []byte, contentType string) uploads.File {
	return uploads.File{File: nopCloser{bytes.NewReader(data)}, Size: int64(len(data)), ContentType: contentType}
}

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

// read sends data as a form's field to uploads.Read.
func read(t *testing.T, field string, data []byte) (int, []byte) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile(field, "shot.png")
	part.Write(data)
	form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/uploads", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	f, ok := uploads.Read(rec, req)
	if !ok {
		return rec.Code, nil
	}
	defer f.Close()
	got, _ := io.ReadAll(f)
	return http.StatusOK, got
}

func TestRead(t *testing.T) {
	data := pngBytes(t)
	for name, file := range map[string][]byte{"a PNG": data, "an MP4": mp4Bytes} {
		if code, got := read(t, "file", file); code != http.StatusOK || !bytes.Equal(got, file) {
			t.Errorf("%s: status %d", name, code)
		}
	}
	for name, c := range map[string]struct {
		field string
		data  []byte
		want  int
	}{
		"no file field": {"picture", data, http.StatusBadRequest},
		"too big":       {"file", append(data, make([]byte, uploads.MaxBytes)...), http.StatusRequestEntityTooLarge},
		"a page":        {"file", []byte("<html><script>alert(1)</script>"), http.StatusUnprocessableEntity},
		"an SVG":        {"file", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), http.StatusUnprocessableEntity},
		"a QuickTime":   {"file", []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00qt  "), http.StatusUnprocessableEntity},
	} {
		if code, _ := read(t, c.field, c.data); code != c.want {
			t.Errorf("%s: status %d, want %d", name, code, c.want)
		}
	}
}

// On disk, a file is named after its uploader, served, and deleted.
func TestDisk(t *testing.T) {
	s := &uploads.Store{Dir: t.TempDir(), BaseURL: "http://localhost:8080/uploads/"}
	ctx := context.Background()
	data := pngBytes(t)
	url, err := s.Save(ctx, 42, fileOf(data, "image/png"))
	if err != nil || !strings.HasPrefix(url, "http://localhost:8080/uploads/42/") || !strings.HasSuffix(url, ".png") {
		t.Fatalf("saved at %q: %v", url, err)
	}
	if again, _ := s.Save(ctx, 42, fileOf(data, "image/png")); again == url {
		t.Error("the same image twice got the same name")
	}
	key, ok := s.Key(url, 42)
	if !ok || !strings.HasPrefix(key, "42/") {
		t.Fatalf("Key(%q) = %q, %v", url, key, ok)
	}
	if _, ok := s.Key(url, 4); ok {
		t.Error("someone else's upload has a key")
	}
	for _, other := range []string{"https://elsewhere.example.com/" + key, "http://localhost:8080/uploads/42/../../go.mod", "http://localhost:8080/uploads/" + strings.Repeat("a", 64) + ".png"} {
		if _, ok := s.Key(other, 42); ok {
			t.Errorf("Key(%q) is ok", other)
		}
	}

	serve := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.Files().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	if rec := serve("/" + key); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Errorf("serving it: %d", rec.Code)
	}
	// Videos stream: a range of one is served on its own.
	video, _ := s.Save(ctx, 42, fileOf(mp4Bytes, "video/mp4"))
	videoKey, _ := s.Key(video, 42)
	req := httptest.NewRequest(http.MethodGet, "/"+videoKey, nil)
	req.Header.Set("Range", "bytes=4-7")
	rec := httptest.NewRecorder()
	s.Files().ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "ftyp" || rec.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("a range of a video: %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}

	if err := s.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if rec := serve("/" + key); rec.Code != http.StatusNotFound {
		t.Errorf("after deleting it: %d", rec.Code)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Errorf("deleting it twice: %v", err)
	}
}

func TestFilesOnlyServesStoredNames(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/secret.txt", []byte("no"), 0o644)
	os.MkdirAll(dir+"/42", 0o755)
	os.WriteFile(dir+"/42/secret.txt", []byte("no"), 0o644)
	s := &uploads.Store{Dir: dir}
	for _, path := range []string{"/", "/42/", "/secret.txt", "/42/secret.txt", "/../go.mod", "/" + strings.Repeat("a", 64) + ".html"} {
		rec := httptest.NewRecorder()
		s.Files().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, rec.Code)
		}
	}
}

// In a bucket, Save puts the file there, public at the bucket's URL, and
// Delete deletes it. A stand-in for R2's S3 API keeps the files.
func TestBucket(t *testing.T) {
	var mu sync.Mutex
	stored := map[string][]byte{}
	r2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			if r.Header.Get("Content-Type") != "image/png" {
				t.Errorf("stored as %q", r.Header.Get("Content-Type"))
			}
			stored[r.URL.Path], _ = io.ReadAll(r.Body)
		case http.MethodDelete:
			delete(stored, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer r2.Close()
	client := s3.New(s3.Options{
		BaseEndpoint: &r2.URL, Region: "auto", UsePathStyle: true,
		Credentials: credentials.NewStaticCredentialsProvider("key", "secret", ""),
	})
	s := &uploads.Store{Bucket: &uploads.Bucket{Client: client, Name: "pictures", PublicURL: "https://pictures.example.com"}}
	ctx := context.Background()

	data := pngBytes(t)
	url, err := s.Save(ctx, 7, fileOf(data, "image/png"))
	if err != nil || !strings.HasPrefix(url, "https://pictures.example.com/7/") {
		t.Fatalf("saved at %q: %v", url, err)
	}
	key, ok := s.Key(url, 7)
	if !ok || !bytes.Equal(stored["/pictures/"+key], data) {
		t.Fatalf("Key %q, ok %v; %d stored", key, ok, len(stored))
	}
	if err := s.Delete(ctx, key); err != nil || len(stored) != 0 {
		t.Errorf("deleting: %v, %d files left", err, len(stored))
	}
}
