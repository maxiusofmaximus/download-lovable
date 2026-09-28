# Download Lovable

> A Go CLI tool to download Lovable.dev preview pages for local hosting and static archive.

## Features

- **Chrome headless rendering** — Renders the full SPA (React) via Chrome DevTools Protocol to capture the complete DOM after JavaScript execution
- **Iframe detection** — Lovable loads your project inside an iframe; this tool automatically discovers and downloads it
- **Full asset download** — CSS, JavaScript, fonts (.woff2), images (.png/.svg/.webp/.ico), `srcset`, `style="background-url()"`, CSS `url()` references
- **Path rewriting** — All references in HTML and CSS are rewritten to relative local paths for offline browsing
- **Scraping headers** — Respects same-origin policy to only download assets from the same domain
- **GitHub Pages ready** — Generates `README.md`, `robots.txt`, `404.html`, and optionally pushes to GitHub with Pages enabled via `gh` CLI
- **Built in Go** — Single binary, no runtime dependencies

## Installation

### Option 1: Download binary

Download `download-lovable.exe` from the [latest release](https://github.com/maxiusofmaximus/download-lovable/releases/latest).

### Option 2: Build from source

```bash
# Requires Go 1.21+
git clone https://github.com/maxiusofmaximus/download-lovable.git
cd download-lovable
go build -o download-lovable.exe .
```

## Usage

```powershell
.\download-lovable.exe
```

The tool will prompt you for:

1. **Lovable preview URL** — e.g. `https://lovable.dev/preview/a9d0akoL42uWK87PtOIYzX11SCiJa0TS`
2. **Output folder name** — where the site will be saved
3. **GitHub repo** _(optional)_ — e.g. `your-user/your-repo`; if provided, the tool will:
   - Login via `gh` OAuth
   - `git init`, commit, push
   - Enable GitHub Pages
4. **Visibility** — `pub` or `priv`

### Example workflow

```powershell
# Download a Lovable preview and push it to GitHub Pages
PS> .\download-lovable.exe
Lovable preview URL: https://lovable.dev/preview/...
Output folder name: my-lovable-project
GitHub repo (user/repo, or empty to skip): maxiusofmaximus/my-lovable-project
# ... downloads all assets ...
Visibility? [pub/priv, default=pub]: pub
# ... pushes to GitHub, enables Pages ...
GitHub Pages: https://maxiusofmaximus.github.io/my-lovable-project
```

## Roadmap

- [ ] Automatic extraction of the rendered app (not just the Lovable shell + iframe)
- [ ] CSS & JS minification for the downloaded assets
- [ ] **Integration with a custom AI model to reconstruct full, runnable static-export of dynamic apps**
- [ ] Support for multi-page crawls (discover and follow links)
- [ ] Headless Firefox support

## Purpose & Legal

This project is a **personal experimental tool** built for the purpose of:
- Learning how Processable renders pages through an observability layer
- Understanding web archiving and web crawling concepts
- Practicing Go programming (Chrome headless, HTML parsing, HTTP client)

This tool is **NOT** intended for:
- Mass scraping third-party website content
- Copying proprietary content for commercial purposes
- Reverse engineering Lovable or any other platform
- Violating any Terms of Service

> **Using this tool** to archive your own Lovable-defined previews for personal use is fine. **Using this tool** to discount resources from websites you don't own may violate their ToS and applicable laws. Use responsibly.

The Lovable platform is copyright by its respective owners. This tool does not claim any ownership or connection with Lovable.

This software is provided for **educational and research purposes** to understand how modern SPAs work at the protocol level.

For building projects from Lovable, use their [GitHub Sync feature](https://docs.lovable.dev/integrations/git-sync) — that's the proper way to own your code.

## License

MIT — see [LICENSE](./LICENSE) for full text.

---

Built with Go, [chromedp](https://github.com/chromedp/chromedp), and ❤️ by [Max](https://github.com/maxiusofmaximus).