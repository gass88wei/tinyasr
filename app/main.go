package main

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	webview "github.com/webview/webview_go"
)

//go:embed web
var webAssets embed.FS

var version = "dev"

const (
	appTitle       = "tinyasr"
	appWindowTitle = "tinyasr 本地语音识别"
	// Models live in the official Hugging Face mirror of the tinyasr repo
	// (TelegramMessenger/TinyASR, same files as the GitHub repo's models/).
	// The revision is pinned so sha256 checks stay valid.
	hfRepo = "TelegramMessenger/TinyASR"
	hfRev  = "0b8ad96c026b90e3d47e20fa2b3d7b0c87a68239"
)

// Order matters: a China-friendly mirror first, the official host second.
var remoteModelURLs = []string{
	"https://hf-mirror.com/" + hfRepo + "/resolve/" + hfRev + "/models/%s",
	"https://huggingface.co/" + hfRepo + "/resolve/" + hfRev + "/models/%s",
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("[tinyasr] ")

	selftest := flag.Bool("selftest", false, "端到端自检：加载页面、识别自带测试音频并校验文本")
	selftestUI := flag.Bool("selftest-ui", false, "只验证原生窗口与内嵌页面能启动（不加载模型）")
	debug := flag.Bool("debug", false, "打开 WebKit 开发者工具")
	flag.Parse()

	mode := ""
	if *selftest {
		mode = "full"
	} else if *selftestUI {
		mode = "ui"
	}

	baseDir, err := bundleDir()
	if err != nil {
		log.Fatalf("定位程序目录失败: %v", err)
	}

	// --selftest also checks that an SRT exported for a local source file is
	// written next to that file (not into ~/Downloads). Put a copy of the
	// sample audio into its own temporary folder for that.
	localSrcDir := ""
	cleanupLocalSrc := func() {
		if localSrcDir != "" {
			_ = os.RemoveAll(localSrcDir)
			localSrcDir = ""
		}
	}
	if mode == "full" {
		data, err := os.ReadFile(filepath.Join(baseDir, "selftest.wav"))
		if err != nil {
			fmt.Printf("SELFTEST_FAIL read selftest.wav: %v\n", err)
			os.Exit(1)
		}
		dir, err := os.MkdirTemp("", "tinyasr-selftest-src-")
		if err != nil {
			fmt.Printf("SELFTEST_FAIL temp dir: %v\n", err)
			os.Exit(1)
		}
		localSrcDir = dir
		if err := os.WriteFile(filepath.Join(dir, "jfk.wav"), data, 0o644); err != nil {
			cleanupLocalSrc()
			fmt.Printf("SELFTEST_FAIL write local source: %v\n", err)
			os.Exit(1)
		}
	}

	a := newApp(baseDir)

	mux := http.NewServeMux()
	mux.HandleFunc("/models/", a.handleModel)
	mux.HandleFunc("/local", a.handleLocal)
	mux.HandleFunc("/", a.handleStatic)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("监听本地端口失败: %v", err)
	}
	server := &http.Server{Handler: withIsolation(mux)}
	go func() { _ = server.Serve(ln) }()
	defer server.Close()

	pageURL := "http://" + ln.Addr().String() + "/"
	fmt.Printf("%s %s（界面 %s）\n", appTitle, version, pageURL)

	w := webview.New(*debug)
	defer w.Destroy()
	w.SetTitle(appWindowTitle)
	w.SetSize(1100, 860, webview.HintNone)

	if err := w.Bind("tinyasrSaveWav", saveWav); err != nil {
		log.Fatalf("绑定保存回调失败: %v", err)
	}
	if err := w.Bind("tinyasrSaveSrt", saveSrt); err != nil {
		log.Fatalf("绑定导出字幕回调失败: %v", err)
	}
	if err := w.Bind("tinyasrCopy", copyText); err != nil {
		log.Fatalf("绑定剪贴板回调失败: %v", err)
	}
	if err := w.Bind("tinyasrClipboardText", clipboardText); err != nil {
		log.Fatalf("绑定读取剪贴板回调失败: %v", err)
	}
	if err := w.Bind("tinyasrPickFile", func() (interface{}, error) {
		p, err := pickMediaFile(w.Window())
		if err != nil {
			return nil, err
		}
		if p == "" { // cancelled
			return nil, nil
		}
		info, err := registerLocalSource(p)
		if err != nil {
			return nil, err
		}
		return info, nil
	}); err != nil {
		log.Fatalf("绑定选择文件回调失败: %v", err)
	}
	if err := w.Bind("tinyasrOpenLocalPath", func(path string) (localInfo, error) {
		return registerLocalSource(path)
	}); err != nil {
		log.Fatalf("绑定本地文件回调失败: %v", err)
	}
	if err := w.Bind("tinyasrClearSource", func() {
		localSources.clearCurrent()
	}); err != nil {
		log.Fatalf("绑定清除来源回调失败: %v", err)
	}

	// Native window hooks: reject navigation away from the app origin, accept
	// media files dropped on the window, and evaluate JS from drop callbacks.
	pageEval = func(js string) {
		w.Dispatch(func() { w.Eval(js) })
	}
	installDesktopHooks(w.Window(), ln.Addr().(*net.TCPAddr).Port)

	var (
		reportMu sync.Mutex
		report   string
		got      bool
	)
	if mode != "" {
		if err := w.Bind("tinyasrReport", func(payload string) {
			reportMu.Lock()
			report = payload
			got = true
			reportMu.Unlock()
			w.Terminate()
		}); err != nil {
			log.Fatalf("绑定自检回调失败: %v", err)
		}
		init := fmt.Sprintf("window.__TINYASR_SELFTEST=%q;", mode)
		if localSrcDir != "" {
			init += fmt.Sprintf("window.__TINYASR_LOCAL_PATH=%q;", filepath.Join(localSrcDir, "jfk.wav"))
		}
		w.Init(init)
		go func() {
			time.Sleep(360 * time.Second)
			fmt.Println("SELFTEST_FAIL timeout waiting for page report")
			os.Exit(1)
		}()
	}

	w.Navigate(pageURL)
	w.Run()

	if mode != "" {
		reportMu.Lock()
		payload, ok := report, got
		reportMu.Unlock()
		if !ok {
			fmt.Println("SELFTEST_FAIL window closed before reporting")
			os.Exit(1)
		}
		var res struct {
			OK       bool   `json:"ok"`
			Error    string `json:"error"`
			SrtPath  string `json:"srtPath"`
			SrtLocal string `json:"srtLocalPath"`
		}
		if err := json.Unmarshal([]byte(payload), &res); err != nil || !res.OK {
			cleanupLocalSrc()
			fmt.Printf("SELFTEST_FAIL %s\n", payload)
			os.Exit(1)
		}
		// The page reports the paths of the SRT files it exported; make sure
		// they really exist on disk, are timecoded subtitle files, and that
		// the one exported for a local source file sits in that file's folder.
		if mode == "full" {
			if err := checkSrtFile(res.SrtPath); err != nil {
				cleanupLocalSrc()
				fmt.Printf("SELFTEST_FAIL srt: %v (payload: %s)\n", err, payload)
				os.Exit(1)
			}
			if err := checkSrtFile(res.SrtLocal); err != nil {
				cleanupLocalSrc()
				fmt.Printf("SELFTEST_FAIL srt next to source: %v (payload: %s)\n", err, payload)
				os.Exit(1)
			}
			if filepath.Dir(res.SrtLocal) != localSrcDir {
				cleanupLocalSrc()
				fmt.Printf("SELFTEST_FAIL srt folder %s != source folder %s (payload: %s)\n",
					filepath.Dir(res.SrtLocal), localSrcDir, payload)
				os.Exit(1)
			}
			if filepath.Base(res.SrtLocal) != "jfk.srt" {
				cleanupLocalSrc()
				fmt.Printf("SELFTEST_FAIL srt name %s != jfk.srt (payload: %s)\n", filepath.Base(res.SrtLocal), payload)
				os.Exit(1)
			}
		}
		cleanupLocalSrc()
		fmt.Printf("SELFTEST_OK %s\n", payload)
	}
}

func bundleDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		resolved = exe
	}
	return filepath.Dir(resolved), nil
}

// withIsolation adds the headers the page needs for crossOriginIsolated: with
// them SharedArrayBuffer exists and the wasm engine runs on worker threads.
func withIsolation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Embedder-Policy", "require-corp")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type app struct {
	baseDir   string
	webDir    string // where the wasm builds live (baseDir/web)
	modelsDir string // models shipped in the bundle
	cacheDir  string // models downloaded at runtime (~/.local/share/tinyasr/models)
	page      []byte
	client    *http.Client
	mu        sync.Mutex
	inflight  map[string]chan struct{}
}

func newApp(baseDir string) *app {
	webDir := os.Getenv("TINYASR_WEB_DIR")
	if webDir == "" {
		webDir = filepath.Join(baseDir, "web")
	}
	modelsDir := os.Getenv("TINYASR_MODELS_DIR")
	if modelsDir == "" {
		modelsDir = filepath.Join(baseDir, "models")
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		home, _ := os.UserHomeDir()
		dataHome = filepath.Join(home, ".local", "share")
	}
	page, err := fs.ReadFile(webAssets, "web/index.html")
	if err != nil {
		log.Fatalf("读取内嵌页面失败: %v", err)
	}
	// 解压目录里的 web/index.html 比程序二进制新（用户改过页面）时优先用它，
	// 这样以后改界面不必重新编译；升级二进制后旧目录的过期页面不会盖过内嵌页。
	if disk, ok := newerDiskPage(webDir); ok {
		log.Printf("使用磁盘页面 %s", filepath.Join(webDir, "index.html"))
		page = disk
	}
	return &app{
		baseDir:   baseDir,
		webDir:    webDir,
		modelsDir: modelsDir,
		cacheDir:  filepath.Join(dataHome, "tinyasr", "models"),
		page:      page,
		client:    &http.Client{},
		inflight:  map[string]chan struct{}{},
	}
}

func (a *app) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/" || p == "/index.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(a.page)
	case strings.HasPrefix(p, "/tinyasr") && strings.HasSuffix(p, ".wasm"):
		name := strings.TrimPrefix(p, "/")
		if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
			http.NotFound(w, r)
			return
		}
		file := filepath.Join(a.webDir, name)
		st, err := os.Stat(file)
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/wasm")
		http.ServeFile(w, r, file)
	case p == "/selftest.wav":
		file := filepath.Join(a.baseDir, "selftest.wav")
		st, err := os.Stat(file)
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		http.ServeFile(w, r, file)
	default:
		http.NotFound(w, r)
	}
}

func (a *app) localModel(name string) (string, bool) {
	for _, dir := range []string{a.modelsDir, a.cacheDir} {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p, true
		}
	}
	return "", false
}

func (a *app) handleModel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/models/")
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	if p, ok := a.localModel(name); ok {
		http.ServeFile(w, r, p)
		return
	}
	a.fetchRemoteModel(w, r, name)
}

// fetchRemoteModel downloads a model that is neither bundled nor cached yet,
// streaming it to the page and keeping a copy in the per-user cache so the
// language works offline next time. Concurrent requests for the same file
// wait for the first download instead of fetching it twice.
func (a *app) fetchRemoteModel(w http.ResponseWriter, r *http.Request, name string) {
	for {
		a.mu.Lock()
		ch, busy := a.inflight[name]
		if !busy {
			ch = make(chan struct{})
			a.inflight[name] = ch
			a.mu.Unlock()
			defer func() {
				a.mu.Lock()
				delete(a.inflight, name)
				a.mu.Unlock()
				close(ch)
			}()
			a.downloadModel(w, r, name)
			return
		}
		a.mu.Unlock()
		select {
		case <-ch:
		case <-r.Context().Done():
			return
		}
		if p, ok := a.localModel(name); ok {
			http.ServeFile(w, r, p)
			return
		}
		// The previous download failed; try it ourselves.
	}
}

func (a *app) downloadModel(w http.ResponseWriter, r *http.Request, name string) {
	if err := os.MkdirAll(a.cacheDir, 0o755); err != nil {
		http.Error(w, "无法创建模型缓存目录: "+err.Error(), http.StatusInternalServerError)
		return
	}
	var lastErr error
	for _, pattern := range remoteModelURLs {
		src := fmt.Sprintf(pattern, url.PathEscape(name))
		wrote, err := a.downloadOne(w, r, src, name)
		if wrote {
			if err != nil {
				log.Printf("模型 %s 传输中断: %v", name, err)
			}
			return
		}
		lastErr = err
		if r.Context().Err() != nil {
			return
		}
		log.Printf("模型 %s 从 %s 获取失败: %v", name, src, err)
	}
	http.Error(w, fmt.Sprintf("无法获取模型 %s：本机没有内置，远程下载也失败（%v）", name, lastErr), http.StatusBadGateway)
}

// downloadOne returns wrote=true once status/headers have been sent to the
// page (after that the response cannot be replaced by an error page).
func (a *app) downloadOne(w http.ResponseWriter, r *http.Request, src, name string) (wrote bool, err error) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, src, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", "tinyasr-desktop/"+version)
	client := a.client
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(a.cacheDir, name+".*.part")
	if err != nil {
		return false, err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		_ = tmp.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if resp.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(io.MultiWriter(w, tmp), resp.Body); err != nil {
		return true, err
	}
	if err := tmp.Close(); err != nil {
		return true, err
	}
	if err := os.Rename(tmpPath, filepath.Join(a.cacheDir, name)); err != nil {
		return true, err
	}
	cleanup = false
	return true, nil
}

// saveWav writes a WAV recording into the user's download folder and returns
// the absolute path. WebKitGTK's webview shell has no download handler, so the
// page calls this binding instead of an <a download> link.
func saveWav(name, encoded string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("音频数据解码失败: %w", err)
	}
	if len(data) < 44 || string(data[:4]) != "RIFF" {
		return "", errors.New("音频数据无效")
	}
	dir := downloadDir()
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "tinyasr.wav"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".wav") {
		name += ".wav"
	}
	return writeUnique(dir, name, data)
}

// saveSrt writes an SRT subtitle file next to the source audio/video when the
// transcript came from a local file, else into the user's download folder, and
// returns the absolute path. Used by the "导出 SRT" button.
func saveSrt(name, content string) (string, error) {
	if strings.TrimSpace(content) == "" {
		return "", errors.New("没有可导出的字幕内容")
	}
	if !strings.Contains(content, "-->") {
		return "", errors.New("字幕内容不是有效的 SRT")
	}
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "tinyasr.srt"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".srt") {
		name += ".srt"
	}
	dir := downloadDir()
	if d := localSources.current(); d != "" {
		dir = d
	}
	return writeUnique(dir, name, []byte(content))
}

// writeUnique writes data to dir/name; on a name clash it adds -1, -2, ...
func writeUnique(dir, name string, data []byte) (string, error) {
	path := filepath.Join(dir, name)
	for i := 1; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		ext := filepath.Ext(name)
		path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), i, ext))
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("写入文件失败: %w", err)
	}
	return path, nil
}

// checkSrtFile verifies an exported subtitle file for --selftest.
func checkSrtFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("empty path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(data)
	if !strings.Contains(text, "-->") || !strings.Contains(text, "00:00:") {
		return fmt.Errorf("%s is not a timecoded SRT file", path)
	}
	if len(strings.TrimSpace(strings.SplitN(text, "\n", 2)[0])) == 0 {
		return fmt.Errorf("%s has no cue index", path)
	}
	return nil
}

// newerDiskPage returns web/index.html when it is newer than the running
// executable (i.e. edited by hand after the build), else nil.
func newerDiskPage(webDir string) ([]byte, bool) {
	pagePath := filepath.Join(webDir, "index.html")
	st, err := os.Stat(pagePath)
	if err != nil || st.IsDir() {
		return nil, false
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, false
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	exeSt, err := os.Stat(exe)
	if err != nil {
		return nil, false
	}
	if !st.ModTime().After(exeSt.ModTime()) {
		return nil, false
	}
	data, err := os.ReadFile(pagePath)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return nil, false
	}
	return data, true
}

func downloadDir() string {
	if out, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output(); err == nil {
		p := strings.TrimSpace(string(out))
		if p != "" && p != os.Getenv("HOME") {
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				return p
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		downloads := filepath.Join(home, "Downloads")
		if st, err := os.Stat(downloads); err == nil && st.IsDir() {
			return downloads
		}
		return home
	}
	return os.TempDir()
}
