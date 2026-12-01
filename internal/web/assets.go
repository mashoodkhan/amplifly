package web

import (
	_ "embed"
	"net/http"
)

//go:embed assets/icon.svg
var iconSVG []byte

//go:embed assets/apple-touch-icon.png
var touchIcon []byte

func serveAsset(body []byte, ctype string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Cache-Control", "public, max-age=604800")
		w.Write(body)
	}
}
