package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	scanner := bufio.NewScanner(os.Stdin)

	fmt.Print("Lovable preview URL: ")
	scanner.Scan()
	pageURL := strings.TrimSpace(scanner.Text())
	if pageURL == "" {
		fmt.Fprintln(os.Stderr, "No URL provided")
		os.Exit(1)
	}

	fmt.Print("Output folder name: ")
	scanner.Scan()
	outputName := strings.TrimSpace(scanner.Text())
	if outputName == "" {
		outputName = "lovable-site"
	}

	fmt.Print("GitHub repo (user/repo, or empty to skip): ")
	scanner.Scan()
	ghRepo := strings.TrimSpace(scanner.Text())

	outDir, _ := filepath.Abs(outputName)

	fmt.Printf("\n=== Downloading %s ===\n\n", pageURL)

	if err := downloadSite(pageURL, outDir); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\n=== Done! ===\n")
	fmt.Printf("Site saved to: %s\n", outDir)

	if ghRepo != "" {
		pushToGitHub(outDir, ghRepo, scanner)
	}
}