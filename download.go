package main

import (
	"crypto/md5"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

var defaultHTTPClient = &customHTTPClient{
	client: &http.Client{Timeout: 120 * time.Second},
	mu:     sync.Mutex{},
}

type customHTTPClient struct {
	client *http.Client
	mu     sync.Mutex
}

func (c *customHTTPClient) Get(url string) (*http.Response, error) {
	return c.client.Get(url)
}

type downloader struct {
	outDir    string
	cache     map[string]string
	mu        sync.Mutex
	framework string
}

func downloadSite(pageURL, outDir string) error {
	pURL, err := url.Parse(pageURL)
	if err != nil {
		return fmt.Errorf("parse url: %w", err)
	}
	os.MkdirAll(outDir, 0755)
	d := &downloader{
		outDir: outDir,
		cache:  map[string]string{},
	}
	return d.run(pURL)
}

func (d *downloader) run(pageURL *url.URL) error {
	result, err := capturePage(pageURL.String(), d.outDir)
	if err != nil {
		fmt.Printf("  Browser: %v\n", err)
	}
	if result == nil {
		return fmt.Errorf("capture failed")
	}
	allURLs := result.URLs
	d.framework = result.Framework

	fmt.Printf("  Analyzed %d network requests\n", len(allURLs))

	contentURL := pageURL
	if result.IframeURL != "" {
		fmt.Printf("  App iframe: %s\n", result.IframeURL)
		if u, err := url.Parse(result.IframeURL); err == nil {
			contentURL = u
		}
	} else {
		fmt.Println("  No iframe found, using provided URL")
	}

	generateScaffold(d.outDir, result.Framework)

	fmt.Println("  Downloading app resources...")
	d.downloadAll(contentURL, allURLs, result.RenderedHTML)

	fmt.Println("  Organizing files...")
	d.organizeAssets()

	return nil
}

func (d *downloader) downloadAll(pageURL *url.URL, loadedURLs []string, renderedHTML string) {
	baseURL := determineBaseURL(pageURL, loadedURLs)

	for _, u := range loadedURLs {
		d.downloadFromURL(u, baseURL)
	}

	if renderedHTML != "" {
		doc, err := html.Parse(strings.NewReader(renderedHTML))
		if err != nil {
			return
		}
		d.rewriteRefs(doc, baseURL)
		var htmlBuf strings.Builder
		html.Render(&htmlBuf, doc)
		os.WriteFile(filepath.Join(d.outDir, "index.html"), []byte(htmlBuf.String()), 0644)
		fmt.Println("  Saved index.html (rendered)")
		return
	}

	resp, err := defaultHTTPClient.Get(pageURL.String())
	if err != nil {
		fmt.Printf("  HTTP error: %v\n", err)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 30*1024*1024))

	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return
	}

	d.collectAssets(doc, baseURL)
	d.rewriteRefs(doc, baseURL)

	var aBuf strings.Builder
	html.Render(&aBuf, doc)
	os.WriteFile(filepath.Join(d.outDir, "index.html"), []byte(aBuf.String()), 0644)
	fmt.Println("  Saved index.html (http)")
}

func (d *downloader) downloadFromURL(raw string, baseURL *url.URL) {
	if raw == "" || strings.HasPrefix(raw, "data:") || strings.HasPrefix(raw, "blob:") {
		return
	}
	if !strings.HasPrefix(raw, "http") {
		return
	}
	if shouldSkipURL(raw) {
		return
	}

	u, err := url.Parse(raw)
	if err != nil {
		return
	}

	if baseURL != nil && u.Host != "" && u.Host != baseURL.Host {
		return
	}

	if d.cacheHas(raw) {
		return
	}

	resp, err := defaultHTTPClient.Get(raw)
	if err != nil || resp == nil || resp.Body == nil {
		return
	}
	defer resp.Body.Close()

	content, _ := io.ReadAll(io.LimitReader(resp.Body, 50*1024*1024))
	if len(content) == 0 {
		return
	}

	ext := filepath.Ext(u.Path)
	if ext == "" {
		ct := resp.Header.Get("Content-Type")
		ext = guessExtension(ct)
	}

	hash := fmt.Sprintf("%x", md5.Sum([]byte(raw)))[:10]
	fname := filepath.Base(u.Path)
	if fname == "" || fname == "." || fname == "/" {
		fname = "file"
	}
	if idx := strings.Index(fname, "?"); idx > 0 {
		fname = fname[:idx]
	}
	if ext != "" && !strings.HasSuffix(fname, ext) {
		fname += ext
	}

	local := filepath.Join(d.outDir, "assets", hash+"_"+sanitizeName(fname))
	if err := os.MkdirAll(filepath.Dir(local), 0755); err != nil {
		return
	}
	if err := os.WriteFile(local, content, 0644); err != nil {
		return
	}
	d.cacheSet(raw, local)
	fmt.Printf("  → %s\n", filepath.Base(local))
}

func determineBaseURL(pageURL *url.URL, loadedURLs []string) *url.URL {
	candidates := []string{}
	seen := map[string]bool{}
	for _, u := range loadedURLs {
		parsed, err := url.Parse(u)
		if err != nil {
			continue
		}
		host := parsed.Host
		if host == "" || host == "localhost" {
			continue
		}
		if strings.HasSuffix(host, "lovable.app") && strings.Contains(host, "id-preview") {
			key := parsed.Scheme + "://" + host
			if !seen[key] {
				seen[key] = true
				candidates = append(candidates, key)
			}
		}
	}
	for _, c := range candidates {
		if u, err := url.Parse(c); err == nil {
			return u
		}
	}
	return pageURL
}

func (d *downloader) collectAssets(n *html.Node, pageURL *url.URL) {
	if n.Type == html.ElementNode {
		switch n.Data {
		case "link":
			href := getAttr(n, "href")
			rel := getAttr(n, "rel")
			if href != "" && (rel == "stylesheet" || rel == "preload" || rel == "modulepreload" || strings.Contains(rel, "icon")) {
				d.downloadAsset(href, pageURL)
			}
		case "script":
			if src := getAttr(n, "src"); src != "" {
				d.downloadAsset(src, pageURL)
			}
		case "img":
			if src := getAttr(n, "src"); src != "" {
				d.downloadAsset(src, pageURL)
			}
		case "source":
			if src := getAttr(n, "src"); src != "" {
				d.downloadAsset(src, pageURL)
			}
		}
		if style := getAttr(n, "style"); style != "" {
			d.extractCSSURLs(style, pageURL)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		d.collectAssets(c, pageURL)
	}
}

func (d *downloader) downloadAsset(raw string, pageURL *url.URL) {
	resolved := resolveURLString(raw, pageURL)
	if resolved == "" {
		return
	}
	d.downloadFromURL(resolved, pageURL)
}

func shouldSkipURL(u string) bool {
	noise := []string{
		"previewInteractionToolbar", "TrailingActionButton", "useAnnotationAge",
		"AnnotationProvider", "AnnotationThread", "sandboxThread",
		"collaborationContext", "useIframeComm", "useIframeMessages",
		"useActiveThreadHead", "managedAppsHostUrl", "reportError",
		"useHasActiveLock", "createForm", "toolbar.constants",
		"TextEditIcon", "PointerDashedSquareIcon", "MessageIcon",
		"MessageTextIcon", "PaddingBottomIcon", "SidebarIcon",
		"CursorIcon", "BanIcon", "EllipsisHorizontal", "EllipsisVertical",
		"EmojiPlusIcon", "EmojiPickerPopover", "PaperPlaneIcon", "AtIcon",
		"TrashIcon", "CommandPalette", "useCommandPalette", "registry-command",
		"ConsentUI", "ConsentPreferences", "sentry-client", "FullStory",
		"MaliciousExtensionReporter", "collectWebVitals", "castle.browser",
		"shine-border", "SurveyPopover", "SurveyQuestionnaire", "ReferralDialog",
		"RewardCompletedToast", "RewardsDialog", "ImpactProvider", "engineerMid",
		"statusTheme", "securityKeys", "miscKeys", "ClockFadingIcon",
		"BoltIcon", "ArrowLeftMediumIcon", "LinkIcon", "ShareIcon",
		"QRCodeSVG", "useWebShare", "useCommitHash", "_alert", "ui-alert",
		"projectFile", "fetchProjectFileSeam", "emailVerified",
		"usePlanShowFileContent", "planPreviewData", "documentUtils",
		"codeEditorContext", "enOnly", "es-", "download-button", "editorNav",
		"ColorPaletteIcon", "CreditCardIcon", "EyeIcon", "EyeOffIcon",
		"FileSearchIcon", "MonitorHeartIcon", "HalfMoonIcon",
		"SquaresStackedIcon", "PlusMinusSquareIcon", "MailIcon",
		"MaximizeIcon", "StorageIcon", "SunIcon", "UndoIcon", "CodeIcon",
		"CrownIcon", "elonly", "_authBridge", "auth-bridge",
		"useHasLoginSessionId", "useTailscaleConnection", "urlHelpers",
	}
	lower := strings.ToLower(u)
	for _, pattern := range noise {
		if strings.Contains(lower, strings.ToLower(pattern)) {
			return true
		}
	}
	return false
}

func (d *downloader) organizeAssets() {
	in := filepath.Join(d.outDir, "assets")
	if _, err := os.Stat(in); err != nil {
		return
	}

	entries, _ := os.ReadDir(in)
	typeMap := map[string]string{
		".css": "css", ".js": "js", ".mjs": "js",
		".png": "images", ".jpg": "images", ".jpeg": "images",
		".gif": "images", ".webp": "images", ".svg": "images", ".ico": "images",
		".woff2": "fonts", ".woff": "fonts", ".ttf": "fonts", ".otf": "fonts",
	}

	renameMap := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		oldPath := filepath.Join(in, e.Name())
		ext := filepath.Ext(e.Name())
		dest := typeMap[ext]
		if dest == "" {
			dest = "libs"
		}
		clean := removeHashPrefix(e.Name())
		newPath := filepath.Join(d.outDir, dest, clean)
		renameMap[oldPath] = newPath
	}

	d.mu.Lock()
	for oldPath, newPath := range renameMap {
		os.MkdirAll(filepath.Dir(newPath), 0755)
		os.Rename(oldPath, newPath)
		for k, v := range d.cache {
			if v == oldPath {
				d.cache[k] = newPath
			}
		}
	}
	d.mu.Unlock()

	fmt.Println("  Assets organized → css/, js/, images/, fonts/, libs/")
}

func removeHashPrefix(name string) string {
	parts := strings.SplitN(name, "_", 2)
	if len(parts) == 2 {
		return parts[1]
	}
	return name
}

func sanitizeName(name string) string {
	return strings.ReplaceAll(name, " ", "-")
}

func (d *downloader) extractCSSURLs(css string, pageURL *url.URL) {
	re := regexp.MustCompile(`url\s*\(\s*["']?([^"')\s]+)["']?\s*\)`)
	for _, m := range re.FindAllStringSubmatch(css, -1) {
		if len(m) < 2 {
			continue
		}
		ref := m[1]
		if strings.HasPrefix(ref, "data:") {
			continue
		}
		resolved := resolveURLString(ref, pageURL)
		if resolved != "" {
			d.downloadFromURL(resolved, pageURL)
		}
	}
}

func (d *downloader) rewriteRefs(n *html.Node, pageURL *url.URL) {
	if n.Type == html.ElementNode {
		switch n.Data {
		case "link":
			d.rewriteAttr(n, "href", pageURL)
		case "script":
			d.rewriteAttr(n, "src", pageURL)
		case "img":
			d.rewriteAttr(n, "src", pageURL)
		case "source":
			d.rewriteAttr(n, "src", pageURL)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		d.rewriteRefs(c, pageURL)
	}
}

func (d *downloader) rewriteAttr(n *html.Node, attrName string, pageURL *url.URL) {
	val := getAttr(n, attrName)
	if val == "" {
		return
	}
	resolved := resolveURLString(val, pageURL)
	local := d.cacheLookup(resolved)
	if local == "" {
		return
	}
	rel, _ := filepath.Rel(d.outDir, local)
	setAttr(n, attrName, filepath.ToSlash(rel))
}

func (d *downloader) cacheSet(k, v string) {
	d.mu.Lock()
	d.cache[k] = v
	d.mu.Unlock()
}

func (d *downloader) cacheHas(k string) bool {
	d.mu.Lock()
	_, ok := d.cache[k]
	d.mu.Unlock()
	return ok
}

func (d *downloader) cacheLookup(k string) string {
	d.mu.Lock()
	v := d.cache[k]
	d.mu.Unlock()
	return v
}

func findIframeInURLs(urls []string) string {
	for _, u := range urls {
		if strings.Contains(u, "id-preview--") {
			return stripToken(u)
		}
	}
	re := regexp.MustCompile(`https://[^/]+\.lovable\.app/.*\?__lovable`)
	for _, u := range urls {
		if re.MatchString(u) {
			return u
		}
	}
	return ""
}

func stripToken(u string) string {
	if idx := strings.Index(u, "?"); idx > 0 {
		return u[:idx]
	}
	return u
}

func resolveURLString(raw string, base *url.URL) string {
	u, err := base.Parse(raw)
	if err != nil {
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

func createHTML(url string) string {
	return ""
}

func guessExtension(ct string) string {
	ct = strings.ToLower(ct)
	if strings.Contains(ct, "text/css") {
		return ".css"
	}
	if strings.Contains(ct, "application/javascript") || strings.Contains(ct, "text/javascript") {
		return ".js"
	}
	if strings.Contains(ct, "image/png") {
		return ".png"
	}
	if strings.Contains(ct, "image/jpeg") || strings.Contains(ct, "image/jpg") {
		return ".jpg"
	}
	if strings.Contains(ct, "image/gif") {
		return ".gif"
	}
	if strings.Contains(ct, "image/webp") {
		return ".webp"
	}
	if strings.Contains(ct, "image/svg") {
		return ".svg"
	}
	if strings.Contains(ct, "font/woff2") {
		return ".woff2"
	}
	if strings.Contains(ct, "font/woff") {
		return ".woff"
	}
	if strings.Contains(ct, "font/ttf") || strings.Contains(ct, "truetype") {
		return ".ttf"
	}
	if strings.Contains(ct, "font/otf") || strings.Contains(ct, "opentype") {
		return ".otf"
	}
	if strings.Contains(ct, "icon") {
		return ".ico"
	}
	return ".bin"
}