package blog

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var imageExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif"}
var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func validImage(mime string, b []byte) bool {
	switch mime {
	case "image/png":
		return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
	case "image/jpeg":
		return bytes.HasPrefix(b, []byte("\xff\xd8\xff"))
	case "image/gif":
		return bytes.HasPrefix(b, []byte("GIF87a")) || bytes.HasPrefix(b, []byte("GIF89a"))
	case "image/webp":
		return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
	}
	return false
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) error {
	body, err := s.body(r)
	if err != nil {
		return err
	}
	mime := strings.ToLower(field(body, "type"))
	ext, ok := imageExt[mime]
	if !ok {
		return fail(400, "Only PNG, JPG, WEBP and GIF images are supported.")
	}
	data := field(body, "data")
	if _, raw, ok := strings.Cut(data, ","); ok {
		data = raw
	}
	b, err := base64.StdEncoding.Strict().DecodeString(data)
	if err != nil || strings.ContainsAny(data, "\r\n") {
		return fail(400, "Invalid image data")
	}
	if len(b) == 0 || len(b) > s.cfg.ImageLimit {
		return fail(400, "Image is empty or larger than the configured upload limit.")
	}
	if !validImage(mime, b) {
		return fail(400, "Invalid image data")
	}
	if err = os.MkdirAll(s.cfg.UploadDir, 0750); err != nil {
		return err
	}
	name := filepath.Base(field(body, "name"))
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	safe := first(clipped(strings.Trim(unsafeName.ReplaceAllString(stem, "-"), "-"), 48), "image")
	filename := fmt.Sprintf("%d-%s-%s%s", now().UnixMilli(), randomHex(8), safe, ext)
	target := filepath.Join(s.cfg.UploadDir, filename)
	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if err != nil {
		return err
	}
	_, err = file.Write(b)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return reply(w, 201, object{"image": object{"url": "/assets/uploads/" + filename, "filename": filename, "size": len(b), "type": mime}})
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) error {
	missing := fail(404, "Route not found")
	if r.Method != "GET" && r.Method != "HEAD" {
		return missing
	}
	root := s.cfg.DistDir
	name := strings.TrimPrefix(r.URL.Path, "/")
	prefix, _, _ := strings.Cut(strings.ToLower(name), "/")
	switch prefix {
	case "api", "app", "backend", "frontend", "blog", "docs", "legacy", "every_tasks_harness", "scripts", "tests", "turboblog", "data", "node_modules":
		return missing
	}
	switch {
	case name == "assets/avatar-blue-anime.png":
		name = "art/avatar.png"
	case strings.HasPrefix(name, "assets/uploads/"):
		root = s.cfg.UploadDir
		name = strings.TrimPrefix(name, "assets/uploads/")
		switch strings.ToLower(path.Ext(name)) {
		case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		default:
			return missing
		}
	case prefix == "assets" || prefix == "art":
	case path.Ext(name) == "":
		name = "index.html"
	}
	if !fs.ValidPath(name) {
		return missing
	}
	// Only the Vite output and the dedicated uploads directory are public.
	file, err := os.OpenInRoot(root, filepath.FromSlash(name))
	if err != nil {
		return missing
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return missing
	}
	http.ServeContent(w, r, name, info.ModTime(), file)
	return nil
}
