// Package webclient serves the game client (stars-modernclient) to browsers.
package webclient

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/klauspost/compress/gzhttp"
)

// Path is where the client is. Its pages are public: they have no data, and ask the API with a token.
const Path = "/play/"

// LobbyPath is the page around the turns: account, sessions, races. The one to open first.
const LobbyPath = Path + "lobby/"

//go:embed all:dist
var embedded embed.FS

// contentSecurityPolicy only allows the files of the client and the API of this server. The client places its panels and
// colors with style attributes: they cannot run code nor load from elsewhere, the other rules still apply to them.
const contentSecurityPolicy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; style-src-attr 'unsafe-inline'; " +
	"img-src 'self' data: blob:; object-src 'none'; base-uri 'none'; form-action 'none'"

// lobbySecurityPolicy also forbids other sites to show the lobby in a frame: it has buttons that delete things, and it
// gives tokens to the page of the turns. That one can be in a frame, of astrum for example: it asks a token to its parent.
const lobbySecurityPolicy = contentSecurityPolicy + "; frame-ancestors 'self'"

// Handler serves the client that was copied in dist when Neper was built
func Handler() (http.Handler, error) {
	files, err := fs.Sub(embedded, "dist")
	if err != nil {
		return nil, err
	}
	return newHandler(files)
}

func newHandler(files fs.FS) (http.Handler, error) {
	if _, err := fs.Stat(files, "index.html"); errors.Is(err, fs.ErrNotExist) {
		return http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
			http.Error(rw, "this build of neper does not have the client", http.StatusNotFound)
		}), nil
	}
	tags, err := entityTags(files)
	if err != nil {
		return nil, err
	}
	server := http.StripPrefix(Path, http.FileServerFS(files))
	return gzhttp.GzipHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[len(Path):]
		if name == "" || strings.HasSuffix(name, "/") {
			name += "index.html"
		}
		tag, ok := tags[name]
		if !ok { // no list of the directories either
			if r.URL.Path+"/" == LobbyPath {
				http.Redirect(rw, r, LobbyPath, http.StatusFound)
				return
			}
			http.NotFound(rw, r)
			return
		}
		policy := contentSecurityPolicy
		if strings.HasPrefix(r.URL.Path, LobbyPath) {
			policy = lobbySecurityPolicy
		}
		header := rw.Header()
		header.Set("ETag", tag)
		// Names do not change with their content: browsers ask each time if it changed
		header.Set("Cache-Control", "no-cache")
		header.Set("Content-Security-Policy", policy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		server.ServeHTTP(rw, r)
	})), nil
}

// entityTags tells the files apart by their content: embedded files have no date
func entityTags(files fs.FS) (map[string]string, error) {
	tags := map[string]string{}
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		tags[name] = fmt.Sprintf("%q", hex.EncodeToString(sum[:16]))
		return nil
	})
	return tags, err
}
