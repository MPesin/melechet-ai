package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// What an agent wrote is shown in place only when its bytes are a PDF or a
// picture that cannot hold a script; its name alone is not believed.
func TestOnlyPDFsAndPicturesAreSentInPlace(t *testing.T) {
	png := "\x89PNG\r\n\x1a\n and the rest"
	page := "<!doctype html><script>alert(1)</script>"
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	for _, c := range []struct {
		name, body string
		inPlace    bool
		want       string // Content-Type; anything but octet-stream is inline
	}{
		{"a/logo.png", png, true, "image/png"},
		{"logo.png", png, false, "application/octet-stream"},
		{"photo.jpg", png, true, "image/png"}, // what it is, not what it is called
		{"x.avif", "\x00\x00\x00\x20ftypavif....", true, "image/avif"},
		{"cv.pdf", "%PDF-1.7", true, "application/pdf"},
		{"logo.png", page, true, "application/octet-stream"},
		{"logo.png", svg, true, "application/octet-stream"},
		{"cv.pdf", page, true, "application/octet-stream"},
		{"index.html", page, true, "application/octet-stream"},
		{"logo.svg", svg, true, "application/octet-stream"},
		{"Rubik.ttf", "\x00\x01\x00\x00", true, "application/octet-stream"},
		{"notes.txt", png, true, "application/octet-stream"},
	} {
		rec := httptest.NewRecorder()
		sendFile(rec, c.name, []byte(c.body), c.inPlace)
		h := rec.Header()
		if got := h.Get("Content-Type"); got != c.want {
			t.Errorf("%s: Content-Type %q, want %q", c.name, got, c.want)
		}
		inline := c.want != "application/octet-stream"
		if got := strings.HasPrefix(h.Get("Content-Disposition"), "inline"); got != inline {
			t.Errorf("%s: %q, want inline %v", c.name, h.Get("Content-Disposition"), inline)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: the browser may guess another type", c.name)
		}
		if strings.HasPrefix(c.want, "image/") && !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s: a picture opened by itself is not held back", c.name)
		}
	}
}
