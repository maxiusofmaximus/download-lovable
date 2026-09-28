package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

type captureResult struct {
	Framework    string
	URLs         []string
	RenderedHTML string
	IframeURL    string
}

func capturePage(pageURL, outDir string) (*captureResult, error) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", "new"),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.WindowSize(1920, 1080),
	)

	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer allocCancel()

	ctx, cancel := chromedp.NewContext(allocCtx)
	defer cancel()

	ctx, cancel = context.WithTimeout(ctx, 180*time.Second)
	defer cancel()

	var loadedURLs []string

	chromedp.ListenTarget(ctx, func(ev interface{}) {
		if e, ok := ev.(*network.EventResponseReceived); ok {
			loadedURLs = append(loadedURLs, e.Response.URL)
		}
	})

	err := chromedp.Run(ctx,
		network.Enable(),
		chromedp.Navigate(pageURL),
		chromedp.Sleep(10*time.Second),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.Sleep(5*time.Second),
	)

	if err != nil {
		fmt.Printf("  Navigation warning: %v\n", err)
	}

	var buf []byte
	chromedp.Run(ctx, chromedp.FullScreenshot(&buf, 90))
	if len(buf) > 0 {
		os.WriteFile(filepath.Join(outDir, "preview.png"), buf, 0644)
	}

	iframeURL := findIframeInURLs(loadedURLs)

	var renderedHTML string
	if iframeURL != "" {
		renderedHTML = navigateAndCapture(allocCtx, iframeURL, outDir)
	}

	if renderedHTML == "" {
		chromedp.Run(ctx, chromedp.OuterHTML("document.documentElement", &renderedHTML, chromedp.ByJSPath))
	}

	info := detectFramework(loadedURLs)
	fmt.Printf("  Detected: %s\n", info)

	return &captureResult{
		URLs:         loadedURLs,
		RenderedHTML: renderedHTML,
		Framework:    info,
		IframeURL:    iframeURL,
	}, nil
}

func navigateAndCapture(allocCtx context.Context, iframeURL, outDir string) string {
	ctx, cancel := chromedp.NewContext(allocCtx)
	defer cancel()

	ctx, cancel = context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	var extraURLs []string
	chromedp.ListenTarget(ctx, func(ev interface{}) {
		if e, ok := ev.(*network.EventResponseReceived); ok {
			extraURLs = append(extraURLs, e.Response.URL)
		}
	})

	var html string
	err := chromedp.Run(ctx,
		network.Enable(),
		chromedp.Navigate(iframeURL),
		chromedp.Sleep(8*time.Second),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.Sleep(4*time.Second),
		chromedp.OuterHTML("document.documentElement", &html, chromedp.ByJSPath),
	)

	// Try iframe extraction again inside this page
	if err != nil {
		fmt.Printf("  Inner navigation: %v\n", err)
	}
	if html == "" || strings.Contains(html, "Internal Lovable project") {
		innerIframe := findIframeInURLs(extraURLs)
		if innerIframe != "" && innerIframe != iframeURL {
			return navigateAndCapture(allocCtx, innerIframe, "")
		}
	}

	return html
}

func detectFramework(urls []string) string {
	all := strings.Join(urls, " ")
	has := func(kw string) bool { return strings.Contains(all, kw) }

	if has("vendor-react") && (has("vendor-schema") || has("rolldown")) {
		return "React (Vite/Rolldown)"
	}
	if has("angular") || has("zone.js") {
		return "Angular"
	}
	if has("@astro") || has("_astro") {
		return "Astro"
	}
	if has("vendor-motion") && has("vendor-tanstack") {
		return "React + TanStack Motion"
	}
	return "Vanilla JS / Unknown"
}

func generateScaffold(outDir, framework string) {
	os.MkdirAll(filepath.Join(outDir, "css"), 0755)
	os.MkdirAll(filepath.Join(outDir, "js"), 0755)
	os.MkdirAll(filepath.Join(outDir, "images"), 0755)
	os.MkdirAll(filepath.Join(outDir, "fonts"), 0755)
	os.MkdirAll(filepath.Join(outDir, "locales"), 0755)
	os.MkdirAll(filepath.Join(outDir, "libs"), 0755)

	generateExpress(outDir, framework)
	generateBoilerplate(outDir, framework)
}

func generateExpress(dir, framework string) {
	server := `const express = require('express');
const path = require('path');
const app = express();
const PORT = process.env.PORT || 3000;

app.use((req, res, next) => {
  const ext = path.extname(req.path);
  const mimeTypes = {
    '.css': 'text/css',
    '.js': 'application/javascript',
    '.mjs': 'application/javascript',
    '.woff2': 'font/woff2',
    '.woff': 'font/woff',
    '.ttf': 'font/ttf',
    '.svg': 'image/svg+xml',
    '.png': 'image/png',
    '.jpg': 'image/jpeg',
    '.jpeg': 'image/jpeg',
    '.webp': 'image/webp',
    '.ico': 'image/x-icon',
    '.json': 'application/json',
  };
  if (mimeTypes[ext]) {
    res.setHeader('Content-Type', mimeTypes[ext]);
  }
  res.setHeader('Access-Control-Allow-Origin', '*');
  next();
});

app.use(express.static('.'));

app.get('*', (req, res) => {
  res.sendFile('index.html', { root: __dirname });
});

app.listen(PORT, () => {
  console.log('` + fmt.Sprintf("Site running at http://localhost:%d", 3000) + `');
});
`
	os.WriteFile(filepath.Join(dir, "server.js"), []byte(server), 0644)

	pkg := fmt.Sprintf(`{
  "name": "%s",
  "version": "1.0.0",
  "private": true,
  "scripts": {
    "start": "node server.js",
    "dev": "node server.js"
  },
  "dependencies": {
    "express": "^4.21.0"
  }
}
`, filepath.Base(dir))
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0644)
}

func generateBoilerplate(dir, framework string) {
	readme := fmt.Sprintf(`# %s

> Downloaded using download-lovable
> Framework detected: %s

## Run locally
` + "```bash\nnpm install\nnpm start\n```" + `

Open http://localhost:3000

## Project structure
- **index.html** — Main page
- **css/** — Stylesheets
- **js/** — JavaScript files
- **images/** — Image assets
- **fonts/** — Font files
- **libs/** — Vendor/external libraries
- **locales/** — i18n translation files
- **server.js** — Express server

## AI / Future integration
This tool can be extended with AI to:
- Auto-organize files by component
- Generate TypeScript declarations
- Create component scaffolds for React / Vue / Svelte
`, filepath.Base(dir), framework)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte(readme), 0644)
}