package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// localInfo describes a media file on this machine that the page can read
// through the local HTTP server (/local?id=...). Dir is the folder holding the
// file, so exported subtitles land next to the video/audio the user picked.
type localInfo struct {
	URL  string `json:"url"`
	Name string `json:"name"`
	Dir  string `json:"dir,omitempty"`
}

type localSourceStore struct {
	mu         sync.Mutex
	seq        uint64
	files      map[string]string
	order      []string
	currentDir string
}

var localSources = &localSourceStore{files: map[string]string{}}

var mediaExts = map[string]bool{
	// audio
	"mp3": true, "wav": true, "m4a": true, "aac": true, "flac": true,
	"ogg": true, "oga": true, "opus": true, "wma": true, "aif": true,
	"aiff": true, "amr": true, "weba": true, "mka": true,
	// video
	"mp4": true, "m4v": true, "mkv": true, "mov": true, "avi": true,
	"flv": true, "webm": true, "ts": true, "mts": true, "m2ts": true,
	"3gp": true, "mpg": true, "mpeg": true, "wmv": true, "ogv": true,
	"rmvb": true, "rm": true,
}

func isMediaPath(path string) bool {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	return mediaExts[ext]
}

// register exposes an existing media file to the page and remembers its
// folder as the destination for the next SRT export.
func (s *localSourceStore) register(path string) (localInfo, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return localInfo{}, errors.New("空文件路径")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return localInfo{}, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return localInfo{}, fmt.Errorf("找不到文件: %w", err)
	}
	if !st.Mode().IsRegular() {
		return localInfo{}, errors.New("不是普通文件")
	}
	if !isMediaPath(abs) {
		return localInfo{}, fmt.Errorf("只支持音频 / 视频文件：%s", filepath.Base(abs))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	id := strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatUint(s.seq, 36)
	s.files[id] = abs
	s.order = append(s.order, id)
	for len(s.order) > 8 {
		delete(s.files, s.order[0])
		s.order = s.order[1:]
	}
	s.currentDir = filepath.Dir(abs)
	return localInfo{URL: "/local?id=" + id, Name: filepath.Base(abs), Dir: s.currentDir}, nil
}

func (s *localSourceStore) lookup(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.files[id]
	return p, ok
}

// clearCurrent forgets the source folder (a new recording has no source file,
// so its SRT goes to the download folder again).
func (s *localSourceStore) clearCurrent() {
	s.mu.Lock()
	s.currentDir = ""
	s.mu.Unlock()
}

func (s *localSourceStore) current() string {
	s.mu.Lock()
	dir := s.currentDir
	s.mu.Unlock()
	if dir != "" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

func registerLocalSource(path string) (localInfo, error) {
	return localSources.register(path)
}

// handleLocal serves files picked in this app (drag & drop, file chooser) to
// the page under the same origin, so fetch() and decodeAudioData() work.
func (a *app) handleLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p, ok := localSources.lookup(r.URL.Query().Get("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, p)
}

// goFileDropped is the single entry point for files arriving through the
// native window (GTK drop data, or a file:// navigation that WebKitGTK tried
// to follow). It is called on the GTK main thread.
func goFileDropped(path string) {
	if !isMediaPath(path) {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	if st, err := os.Stat(abs); err != nil || !st.Mode().IsRegular() {
		return
	}
	// The same drop can arrive through more than one path (GTK drop signal,
	// decide-policy, DOM drop); act on it once.
	dropMu.Lock()
	if abs == lastDropPath && time.Since(lastDropAt) < 1500*time.Millisecond {
		dropMu.Unlock()
		return
	}
	lastDropPath, lastDropAt = abs, time.Now()
	dropMu.Unlock()
	info, err := registerLocalSource(abs)
	if err != nil {
		return
	}
	notifyPageLocal(info)
}

var (
	dropMu       sync.Mutex
	lastDropPath string
	lastDropAt   time.Time
)

func notifyPageLocal(info localInfo) {
	b, err := json.Marshal(info)
	if err != nil {
		return
	}
	pageEval("window.tinyasrOpenLocal&&window.tinyasrOpenLocal(" + string(b) + ")")
}

// pageEval runs JavaScript in the app window from any thread. main() sets it
// once the webview exists.
var pageEval = func(js string) {}
