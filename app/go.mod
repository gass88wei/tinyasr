module tinyasr-app

go 1.22

require github.com/webview/webview_go v0.0.0-20240831120633-6173450d4dd6

// 本地 vendored 副本：把 cgo 的 pkg-config 改成 webkit2gtk-4.1，
// 并放行页面的麦克风权限（getUserMedia）与启用媒体流/WebAudio
replace github.com/webview/webview_go => ./third_party/webview_go
