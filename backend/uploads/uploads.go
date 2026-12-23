// Package uploads stores files people upload (project screenshots, pictures
// and videos in journal entries) in an R2 bucket, through its S3 API, or
// without one on disk, which is for development. Both serve range requests,
// so videos stream.
//
// Each file is named after who uploaded it, <user id>/<random>.<ext>, so who
// may delete it is in its name and needs no table. Only PNG, JPEG, GIF, WebP
// and MP4 are accepted, judged by the bytes rather than the name or the
// browser's claimed type, so nothing that could run as a page (HTML, SVG) is
// ever served from here.
package uploads

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/scherepi/crossroads-backend/respond"
)

// cacheControl lets browsers and CDNs keep an upload for a day: a name is
// never used for anything else, but a deleted file shouldn't stay reachable
// for long.
const cacheControl = "public, max-age=86400"

// MaxBytes is the largest file accepted.
const MaxBytes = 20 << 20

var extensions = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
	// Only MP4 for videos: it plays in every browser. QuickTime (MOV), which
	// iPhones record, is often HEVC, which Chrome and Firefox can't always play.
	"video/mp4": ".mp4",
}

// File is an upload Read accepted. Close it when done.
type File struct {
	multipart.File
	Size        int64
	ContentType string
}

type Store struct {
	// On disk: the directory files are written to (created if missing), and
	// the URL Files is mounted at, like "https://crossroads.hackclub.com/uploads/".
	// Links have to be absolute http(s) URLs, so this can't be a bare path.
	Dir, BaseURL string
	// In R2, instead of Dir, when set.
	Bucket *Bucket
}

// Bucket is an R2 bucket, or any S3 one, whose files are public at PublicURL.
type Bucket struct {
	Client          *s3.Client
	Name, PublicURL string
}

// Read takes the file in a multipart form's "file" field. Anything over 1 MB
// waits in a temporary file rather than in memory, which net/http removes
// after the request. If there isn't a usable file, Read answers the request
// itself and ok is false.
func Read(w http.ResponseWriter, r *http.Request) (f File, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBytes+64<<10) // room for the form's own headers
	var tooBig *http.MaxBytesError
	if err := r.ParseMultipartForm(1 << 20); errors.As(err, &tooBig) {
		respond.Error(w, http.StatusRequestEntityTooLarge, "That file is too big. The limit is 20 MB.")
		return f, false
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		respond.Error(w, http.StatusBadRequest, `Send the file as a form field called "file".`)
		return f, false
	}
	head := make([]byte, 512) // all DetectContentType looks at
	n, _ := io.ReadFull(file, head)
	f = File{File: file, Size: header.Size, ContentType: http.DetectContentType(head[:n])}
	_, err = file.Seek(0, io.SeekStart)
	switch {
	case err != nil:
		respond.Error(w, http.StatusBadRequest, "Couldn't read that file. Please try again.")
	case f.Size > MaxBytes:
		respond.Error(w, http.StatusRequestEntityTooLarge, "That file is too big. The limit is 20 MB.")
	case extensions[f.ContentType] == "":
		respond.Error(w, http.StatusUnprocessableEntity, "That isn't a file we can use. Upload a PNG, JPEG, GIF or WebP picture, or an MP4 video.")
	default:
		return f, true
	}
	file.Close()
	return File{}, false
}

// Save stores f, which Read accepted, as a new file of owner's and returns
// its URL.
func (s *Store) Save(ctx context.Context, owner int64, f File) (string, error) {
	key := fmt.Sprintf("%d/%s%s", owner, rand.Text(), extensions[f.ContentType])
	if s.Bucket != nil {
		_, err := s.Bucket.Client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: &s.Bucket.Name, Key: &key, Body: f, ContentLength: &f.Size,
			ContentType: &f.ContentType, CacheControl: new(cacheControl),
		})
		return s.URL() + key, err
	}
	return s.URL() + key, s.save(key, f)
}

// Key is the file an upload's URL names. ok is false for any URL but one of
// owner's uploads.
func (s *Store) Key(url string, owner int64) (key string, ok bool) {
	key, ok = strings.CutPrefix(url, s.URL())
	return key, ok && ownedName.MatchString(key) && strings.HasPrefix(key, strconv.FormatInt(owner, 10)+"/")
}

// Delete deletes the file at key. A file that's already gone isn't an error.
// A cache in front of the bucket can still serve it for up to a day (see
// cacheControl).
func (s *Store) Delete(ctx context.Context, key string) error {
	if s.Bucket != nil {
		_, err := s.Bucket.Client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.Bucket.Name, Key: &key})
		return err
	}
	if err := os.Remove(filepath.Join(s.Dir, filepath.FromSlash(key))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// URL is where new uploads are served from, ending in "/": the bucket's
// public address, or BaseURL.
func (s *Store) URL() string {
	if s.Bucket != nil {
		return strings.TrimSuffix(s.Bucket.PublicURL, "/") + "/"
	}
	return strings.TrimSuffix(s.BaseURL, "/") + "/"
}

// save writes src to key on disk. Nobody knows its URL until it's written.
func (s *Store) save(key string, src io.Reader) error {
	path := filepath.Join(s.Dir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, src)
	if err = errors.Join(err, file.Close()); err != nil {
		os.Remove(path)
	}
	return err
}

var (
	// <user id>/<random>.<ext>, what Save names files.
	ownedName = regexp.MustCompile(`^[0-9]{1,19}/[A-Z2-7]{26}\.(png|jpg|gif|webp|mp4)$`)
	// <sha256>.<ext>, what files were named before they had owners.
	hashName = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|gif|webp)$`)
)

// Files serves files stored on disk, with range requests for streaming. Mount
// it at the path BaseURL points to, with that prefix stripped. There are no
// directory listings, and only names this package could have written are
// looked up.
func (s *Store) Files() http.Handler {
	files := http.FileServer(http.Dir(s.Dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if !ownedName.MatchString(name) && !hashName.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'")
		h.Set("Cache-Control", cacheControl)
		files.ServeHTTP(w, r)
	})
}
