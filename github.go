package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func pushToGitHub(folder, ghRepo string, scanner *bufio.Scanner) {
	fmt.Println("\n--- GitHub Setup ---")

	if exec.Command("gh", "auth", "status").Run() != nil {
		cmd := exec.Command("gh", "auth", "login", "--web", "--hostname", "github.com")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		if err := cmd.Run(); err != nil {
			fmt.Printf("  GitHub login failed: %v\n", err)
			return
		}
	}

	runGit(folder, "git", "init")
	runGit(folder, "git", "checkout", "-b", "main")
	runGit(folder, "git", "add", ".")
	runGit(folder, "git", "commit", "-m", "Initial commit — downloaded with download-lovable")

	visibility := "--public"
	fmt.Print("  Visibility [pub/priv, default=pub]: ")
	scanner.Scan()
	if strings.ToLower(strings.TrimSpace(scanner.Text())) == "priv" {
		visibility = "--private"
	}

	createCmd := exec.Command("gh", "repo", "create", ghRepo, visibility, "--source", ".", "--push")
	createCmd.Dir = folder
	createCmd.Stdout = os.Stdout
	createCmd.Stderr = os.Stderr
	if err := createCmd.Run(); err != nil {
		fmt.Printf("  Create repo failed: %v\n", err)
		return
	}

	parts := strings.Split(ghRepo, "/")
	if len(parts) == 2 {
		pgCmd := exec.Command("gh", "api",
			fmt.Sprintf("/repos/%s/%s/pages", parts[0], parts[1]),
			"--method", "POST",
			"-f", "source[branch]=main",
			"-f", "source[path]=/",
		)
		pgCmd.Stdout = os.Stdout
		pgCmd.Stderr = os.Stderr
		pgCmd.Run()
		fmt.Printf("\n  Pages: https://%s.github.io/%s\n", parts[0], parts[1])
	}

	fmt.Println("  Done! Repository created and pushed.")
}

func runGit(dir string, args ...string) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Run()
}