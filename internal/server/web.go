package server

import (
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"

	"sgcc-power/web"
)

type pageData struct {
	AssetHash string
}

type webAssets struct {
	dev      bool
	staticFS fs.FS
	tmpl     *template.Template
	hash     string
}

func loadWebAssets() (*webAssets, error) {
	if dir := strings.TrimSpace(os.Getenv("SGCC_WEB_DIR")); dir != "" {
		return loadWebAssetsFromFS(os.DirFS(dir), true)
	}
	return loadWebAssetsFromFS(web.Assets, false)
}

func loadWebAssetsFromFS(root fs.FS, dev bool) (*webAssets, error) {
	tmpl, err := template.ParseFS(root, "templates/*.html")
	if err != nil {
		return nil, err
	}
	staticFS, err := fs.Sub(root, "static")
	if err != nil {
		return nil, err
	}
	hash, err := computeStaticHash(staticFS)
	if err != nil {
		return nil, err
	}
	return &webAssets{
		dev:      dev,
		staticFS: staticFS,
		tmpl:     tmpl,
		hash:     hash,
	}, nil
}

func computeStaticHash(staticFS fs.FS) (string, error) {
	var paths []string
	err := fs.WalkDir(staticFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		data, err := fs.ReadFile(staticFS, p)
		if err != nil {
			return "", err
		}
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:8], nil
}

func registerWeb(mux *http.ServeMux) {
	assets, err := loadWebAssets()
	if err != nil {
		panic(err)
	}
	mux.HandleFunc("/static/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		cur := assets
		if dir := strings.TrimSpace(os.Getenv("SGCC_WEB_DIR")); dir != "" {
			if reloaded, err := loadWebAssetsFromFS(os.DirFS(dir), true); err == nil {
				cur = reloaded
			}
		}
		if !cur.dev && r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.StripPrefix("/static/", http.FileServer(http.FS(cur.staticFS))).ServeHTTP(w, r)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		cur := assets
		if dir := strings.TrimSpace(os.Getenv("SGCC_WEB_DIR")); dir != "" {
			reloaded, err := loadWebAssetsFromFS(os.DirFS(dir), true)
			if err != nil {
				log.Printf("web reload error: %v", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			cur = reloaded
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if err := cur.tmpl.ExecuteTemplate(w, "index.html", pageData{AssetHash: cur.hash}); err != nil {
			log.Printf("web render error: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
		}
	})
}
