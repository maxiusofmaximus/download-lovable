package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func pushToGitHub(folder, ghRepo string, scanner *bufio.Scanner) error {
	fmt.Println("\n--- GitHub Setup ---")

	if err := exec.Command("gh", "auth", "status").Run(); err != nil {
		cmd := exec.Command("gh", "auth", "login", "--web", "--hostname", "github.com")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("gh login: %w", err)
		}
	}

	runGit(folder, "git", "init")
	runGit(folder, "git", "checkout", "-b", "main")
	runGit(folder, "git", "add", ".")
	runGit(folder, "git", "commit", "-m", "Lovable project downloaded with download-lovable")

	visibility := "--public"
	fmt.Print("Visibility? [pub/priv, default=pub]: ")
	scanner.Scan()
	if strings.ToLower(strings.TrimSpace(scanner.Text())) == "priv" {
		visibility = "--private"
	}

	cmd := exec.Command("gh", "repo", "create", ghRepo, visibility, "--source", ".", "--push")
	cmd.Dir = folder
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("create repo: %w", err)
	}

	parts := strings.Split(ghRepo, "/")
	if len(parts) == 2 {
		pageCmd := exec.Command("gh", "api",
			fmt.Sprintf("/repos/%s/%s/pages", parts[0], parts[1]),
			"--method", "POST",
			"-f", "source[branch]=main",
			"-f", "source[path]=/",
		)
		pageCmd.Stdout = os.Stdout
		pageCmd.Stderr = os.Stderr
		_ = pageCmd.Run()
		fmt.Printf("\nGitHub Pages: https://%s.github.io/%s\n", parts[0], parts[1])
	}

	fmt.Println("\nDone! Site pushed to GitHub.")
	return nil
}

func runGit(dir string, args ...string) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	_ = cmd.Run()
}