package main

import (
	"crypto/md5"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

var httpClient = &http.Client{Timeout: 120 * time.Second}

type downloader struct {
	outDir    string
	assetsDir string
	baseURL   *url.URL
	cache     map[string]string
	mu        sync.Mutex
}

func downloadSite(pageURL, outDir string) error {
	pURL, err := url.Parse(pageURL)
	if err != nil {
		return fmt.Errorf("parse url: %w", err)
	}

	assetsDir := filepath.Join(outDir, "assets")
	os.MkdirAll(outDir, 0755)
	os.MkdirAll(assetsDir, 0755)

	d := &downloader{
		outDir:    outDir,
		assetsDir: assetsDir,
		baseURL:   pURL,
		cache:     map[string]string{},
	}

	return d.run(pURL)
}

func (d *downloader) run(pageURL *url.URL) error {
	var rawHTML string
	var effectiveURL *url.URL

	rendered, err := renderPage(pageURL.String())
	if err == nil && rendered != "" {
		fmt.Println("  Rendered with headless Chrome")
		rawHTML = rendered
		effectiveURL = pageURL
	} else {
		fmt.Println("  Chrome unavailable, using HTTP")
		if err != nil {
			fmt.Printf("  (Chrome error: %v)\n", err)
		}
		resp, fetchErr := httpClient.Get(pageURL.String())
		if fetchErr != nil {
			return fmt.Errorf("fetch: %w", fetchErr)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 30*1024*1024))
		rawHTML = string(body)
		effectiveURL = resp.Request.URL
	}

	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return fmt.Errorf("parse: %w", err)
	}

	d.collectAssets(doc, effectiveURL)
	d.rewriteRefs(doc, effectiveURL)

	var htmlBuf strings.Builder
	html.Render(&htmlBuf, doc)
	os.WriteFile(filepath.Join(d.outDir, "index.html"), []byte(htmlBuf.String()), 0644)
	fmt.Println("  Saved index.html")

	iframeSrc := findIframeSrc(rawHTML)
	if iframeSrc != "" {
		d.processIframe(iframeSrc, effectiveURL)
	}

	d.processCSSFiles()
	d.generateBoilerplate()

	return nil
}

func (d *downloader) processIframe(src string, pageURL *url.URL) {
	resolved := resolveURLString(src, pageURL)
	if resolved == "" {
		return
	}
	u, _ := url.Parse(resolved)
	fmt.Printf("  Downloading iframe: %s\n", u.String())

	resp, err := httpClient.Get(u.String())
	if err != nil {
		fmt.Printf("  Iframe unreachable: %v\n", err)
		return
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 30*1024*1024))
	finalURL := resp.Request.URL

	doc, _ := html.Parse(strings.NewReader(string(body)))
	if doc == nil {
		return
	}

	d.collectAssets(doc, finalURL)
	d.rewriteRefs(doc, finalURL)

	var htmlBuf strings.Builder
	html.Render(&htmlBuf, doc)
	os.WriteFile(filepath.Join(d.outDir, "app.html"), []byte(htmlBuf.String()), 0644)
	fmt.Println("  Saved app.html")
}

func (d *downloader) collectAssets(n *html.Node, pageURL *url.URL) {
	if n.Type == html.ElementNode {
		d.collectElementAssets(n, pageURL)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		d.collectAssets(c, pageURL)
	}
}

func (d *downloader) collectElementAssets(n *html.Node, pageURL *url.URL) {
	switch n.Data {
	case "link":
		href := getAttr(n, "href")
		rel := getAttr(n, "rel")
		if href != "" && (rel == "stylesheet" || rel == "preload" || rel == "modulepreload" || strings.Contains(rel, "icon") || rel == "apple-touch-icon") {
			d.downloadFile(href, pageURL)
		}
	case "script":
		if src := getAttr(n, "src"); src != "" {
			d.downloadFile(src, pageURL)
		}
	case "img":
		if src := getAttr(n, "src"); src != "" {
			d.downloadFile(src, pageURL)
		}
		if srcset := getAttr(n, "srcset"); srcset != "" {
			d.downloadSrcSet(srcset, pageURL)
		}
		if src := getAttr(n, "data-src"); src != "" {
			d.downloadFile(src, pageURL)
		}
	case "source":
		if src := getAttr(n, "src"); src != "" {
			d.downloadFile(src, pageURL)
		}
		if srcset := getAttr(n, "srcset"); srcset != "" {
			d.downloadSrcSet(srcset, pageURL)
		}
	case "video":
		if src := getAttr(n, "src"); src != "" {
			d.downloadFile(src, pageURL)
		}
		if poster := getAttr(n, "poster"); poster != "" {
			d.downloadFile(poster, pageURL)
		}
	case "audio":
		if src := getAttr(n, "src"); src != "" {
			d.downloadFile(src, pageURL)
		}
	case "track":
		if src := getAttr(n, "src"); src != "" {
			d.downloadFile(src, pageURL)
		}
	case "object":
		if data := getAttr(n, "data"); data != "" {
			d.downloadFile(data, pageURL)
		}
	case "embed":
		if src := getAttr(n, "src"); src != "" {
			d.downloadFile(src, pageURL)
		}
	}

	if style := getAttr(n, "style"); style != "" {
		d.extractCSSUrls(style, pageURL)
	}
}

func (d *downloader) rewriteRefs(n *html.Node, pageURL *url.URL) {
	if n.Type == html.ElementNode {
		d.rewriteElementRefs(n, pageURL)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		d.rewriteRefs(c, pageURL)
	}
}

func (d *downloader) rewriteElementRefs(n *html.Node, pageURL *url.URL) {
	switch n.Data {
	case "link":
		d.rewriteAttr(n, "href", pageURL)
	case "script":
		d.rewriteAttr(n, "src", pageURL)
	case "img":
		d.rewriteAttr(n, "src", pageURL)
		d.rewriteAttr(n, "data-src", pageURL)
		d.rewriteSrcSet(n, "srcset", pageURL)
	case "source":
		d.rewriteAttr(n, "src", pageURL)
		d.rewriteSrcSet(n, "srcset", pageURL)
	case "video":
		d.rewriteAttr(n, "src", pageURL)
		d.rewriteAttr(n, "poster", pageURL)
	case "audio":
		d.rewriteAttr(n, "src", pageURL)
	case "track":
		d.rewriteAttr(n, "src", pageURL)
	case "embed":
		d.rewriteAttr(n, "src", pageURL)
	case "object":
		d.rewriteAttr(n, "data", pageURL)
	}
}

func (d *downloader) rewriteAttr(n *html.Node, attrName string, pageURL *url.URL) {
	val := getAttr(n, attrName)
	if val == "" {
		return
	}
	localPath := d.lookup(val, pageURL)
	if localPath != "" {
		rel, _ := filepath.Rel(d.outDir, localPath)
		setAttr(n, attrName, filepath.ToSlash(rel))
	}
}

func (d *downloader) rewriteSrcSet(n *html.Node, attrName string, pageURL *url.URL) {
	srcset := getAttr(n, attrName)
	if srcset == "" {
		return
	}
	var newParts []string
	for _, s := range strings.Split(srcset, ",") {
		s = strings.TrimSpace(s)
		parts := strings.Fields(s)
		if len(parts) == 0 {
			newParts = append(newParts, s)
			continue
		}
		if local := d.lookup(parts[0], pageURL); local != "" {
			rel, _ := filepath.Rel(d.outDir, local)
			parts[0] = filepath.ToSlash(rel)
		}
		newParts = append(newParts, strings.Join(parts, " "))
	}
	setAttr(n, attrName, strings.Join(newParts, ", "))
}

func (d *downloader) lookup(raw string, pageURL *url.URL) string {
	resolved := resolveURLString(raw, pageURL)
	if resolved == "" {
		return ""
	}
	d.mu.Lock()
	path := d.cache[resolved]
	d.mu.Unlock()
	return path
}

func (d *downloader) downloadFile(raw string, pageURL *url.URL) {
	resolved := resolveURLString(raw, pageURL)
	if resolved == "" {
		return
	}

	d.mu.Lock()
	_, exists := d.cache[resolved]
	d.mu.Unlock()
	if exists {
		return
	}

	u, _ := url.Parse(resolved)
	if !sameHost(u, pageURL) {
		return
	}

	resp, err := httpClient.Get(resolved)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	content, _ := io.ReadAll(io.LimitReader(resp.Body, 100*1024*1024))

	ext := filepath.Ext(u.Path)
	if ext == "" {
		ext = guessExtension(resp)
	}

	h := md5.Sum([]byte(resolved))
	hashKey := fmt.Sprintf("%x", h)[:10]
	fname := path.Base(u.Path)
	if fname == "" || fname == "." || fname == "/" {
		fname = "file"
	}
	if ext != "" && !strings.HasSuffix(fname, ext) {
		fname += ext
	}
	filename := hashKey + "_" + sanitizeName(fname)
	localPath := filepath.Join(d.assetsDir, filename)

	os.WriteFile(localPath, content, 0644)

	d.mu.Lock()
	d.cache[resolved] = localPath
	d.mu.Unlock()

	fmt.Printf("  → %s\n", filename)
}

func (d *downloader) downloadSrcSet(srcset string, pageURL *url.URL) {
	for _, s := range strings.Split(srcset, ",") {
		s = strings.TrimSpace(s)
		parts := strings.SplitN(s, " ", 2)
		if len(parts) > 0 && parts[0] != "" {
			d.downloadFile(parts[0], pageURL)
		}
	}
}

func sameHost(u, pageURL *url.URL) bool {
	if u.Host == "" {
		return true
	}
	if pageURL == nil || pageURL.Host == "" {
		return true
	}
	return u.Host == pageURL.Host
}

func (d *downloader) extractCSSUrls(css string, pageURL *url.URL) {
	re := regexp.MustCompile(`url\s*\(\s*["']?([^"')]+)["']?\s*\)`)
	for _, m := range re.FindAllStringSubmatch(css, -1) {
		ref := m[1]
		if strings.HasPrefix(ref, "data:") {
			continue
		}
		d.downloadFile(ref, pageURL)
	}
}

func (d *downloader) processCSSFiles() {
	entries, err := os.ReadDir(d.assetsDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		fname := e.Name()
		if filepath.Ext(fname) != ".css" {
			continue
		}
		fpath := filepath.Join(d.assetsDir, fname)
		content, _ := os.ReadFile(fpath)
		css := string(content)

		re := regexp.MustCompile(`url\(\s*["']?([^"')]+)["']?\s*\)`)

		pageURL := d.baseURL
		for _, m := range re.FindAllStringSubmatch(css, -1) {
			ref := m[1]
			if strings.HasPrefix(ref, "data:") {
				continue
			}
			d.downloadFile(ref, pageURL)
		}

		rewritten := re.ReplaceAllStringFunc(css, func(match string) string {
			sub := re.FindStringSubmatch(match)
			if len(sub) < 2 {
				return match
			}
			ref := sub[1]
			if strings.HasPrefix(ref, "data:") {
				return match
			}
			resolved := resolveURLString(ref, pageURL)

			d.mu.Lock()
			localPath := d.cache[resolved]
			d.mu.Unlock()

			if localPath == "" {
				return match
			}
			rel, _ := filepath.Rel(d.outDir, localPath)
			return fmt.Sprintf("url(%s)", filepath.ToSlash(rel))
		})

		os.WriteFile(fpath, []byte(rewritten), 0644)
		fmt.Printf("  Processed CSS: %s\n", fname)
	}
}

func (d *downloader) generateBoilerplate() {
	writeREADME(d.outDir)
	os.WriteFile(filepath.Join(d.outDir, "robots.txt"), []byte("User-agent: *\nAllow: /\n"), 0644)
	html404 := "<!DOCTYPE html><html lang=\"en\"><head><meta charset=\"utf-8\"/><title>404 - Not Found</title><style>body{font-family:sans-serif;display:flex;align-items:center;justify-content:center;height:100vh;margin:0;text-align:center}h1{font-size:3em;margin:0}a{color:#4B73FF}</style></head><body><div><h1>404</h1><p>Page not found</p><p><a href=\"./\">Go home</a></p></div></body></html>"
	os.WriteFile(filepath.Join(d.outDir, "404.html"), []byte(html404), 0644)
}

func findIframeSrc(html string) string {
	re := regexp.MustCompile(`<iframe[^>]*src="([^"]+)"`)
	m := re.FindStringSubmatch(html)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

func resolveURL(raw string, base *url.URL) string {
	u, err := base.Parse(raw)
	for err != nil {
		return ""
	}
	return u.String()
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func guessExtension(resp *http.Response) string {
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	switch {
	case strings.Contains(ct, "css"):
		return ".css"
	case strings.Contains(ct, "javascript"), strings.Contains(ct, "ecmascript"):
		return ".js"
	case strings.Contains(ct, "svg"):
		return ".svg"
	case strings.Contains(ct, "png"):
		return ".png"
	case strings.Contains(ct, "jpeg") || strings.Contains(ct, "jpg"):
		return ".jpg"
	case strings.Contains(ct, "gif"):
		return ".gif"
	case strings.Contains(ct, "webp"):
		return ".webp"
	case strings.Contains(ct, "woff2"):
		return ".woff2"
	case strings.Contains(ct, "woff"):
		return ".woff"
	case strings.Contains(ct, "truetype"):
		return ".ttf"
	case strings.Contains(ct, "opentype"):
		return ".otf"
	case strings.Contains(ct, "icon"):
		return ".ico"
	case strings.Contains(ct, "mp4"):
		return ".mp4"
	case strings.Contains(ct, "webm"):
		return ".webm"
	case strings.Contains(ct, "pdf"):
		return ".pdf"
	case strings.Contains(ct, "json"):
		return ".json"
	default:
		return ""
	}
}

func sanitizeName(n string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, n)
}

func writeREADME(dir string) {
	name := filepath.Base(dir)
	content := fmt.Sprintf(
		`# %s

> Downloaded using download-lovable

## Local Preview
Open **app.html** in your browser. For JS-based apps:
`+"```bash\nnpx serve .\n```"+`

## GitHub Pages
Push to a repo and enable Pages in Settings > Pages.

## Files
- **index.html** — Lovable shell page
- **app.html** — Your app (content from iframe)
- **assets/** — All CSS, JS, images, and fonts
`,
		name)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte(content), 0644)
}

func correctHostCheck(u, pageURL *url.URL) bool {
	if u.Host == "" {
		return true
	}
	if pageURL == nil || pageURL.Host == "" {
		return true
	}
	return u.Host == pageURL.Host
}

func resolveURLString(raw string, base *url.URL) string {
	u, err := base.Parse(raw)
	if err != nil {
		return ""
	}
	return u.String()
}