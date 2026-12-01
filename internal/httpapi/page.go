package httpapi

import (
	"crypto/sha256"
	_ "embed" // index.html is part of the binary
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
)

//go:embed index.html
var indexHTML []byte

// pageCSP computes the Content-Security-Policy of the embedded page. The
// page has one inline script and one inline style, each allowed by the SHA-256
// of its exact content, so 'unsafe-inline' is not needed for either, and any
// script injected into the page would not run. Everything else is denied
// except fetches to the page's own origin.
func pageCSP(doc string) (string, error) {
	script, err := inlineBlock(doc, "script")
	if err != nil {
		return "", err
	}
	style, err := inlineBlock(doc, "style")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("default-src 'none'; script-src %s; style-src %s; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
		sha256Source(script), sha256Source(style)), nil
}

// inlineBlock returns the content of the one <tag>...</tag> element in doc.
func inlineBlock(doc, tag string) (string, error) {
	open, closing := "<"+tag+">", "</"+tag+">"
	if strings.Count(doc, open) != 1 || strings.Count(doc, closing) != 1 {
		return "", fmt.Errorf("httpapi: page must hold exactly one %s element", tag)
	}
	start := strings.Index(doc, open) + len(open)
	end := strings.Index(doc, closing)
	if end < start {
		return "", fmt.Errorf("httpapi: malformed %s element", tag)
	}
	return doc[start:end], nil
}

func sha256Source(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// page serves the embedded document on the exact path "/".
func (rs responder) page(csp string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			rs.writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", csp)
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		if _, err := w.Write(indexHTML); err != nil {
			rs.log.Warn("write page", "err", err)
		}
	}
}
