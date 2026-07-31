package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func isValidDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func getNetbirdDir() string {
	if dir := os.Getenv("NETBIRD_DIR"); dir != "" && isValidDir(dir) {
		fmt.Printf("Using Netbird directory from environment variable: %s\n", dir)
		return dir
	} else if dir != "" {
		fmt.Printf("Invalid directory in environment variable: %s\n", dir)
	}
	
	file, err := os.Open(".env")
	if err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "NETBIRD_DIR=") {
				dir := strings.TrimPrefix(line, "NETBIRD_DIR=")
				dir = strings.Trim(dir, `"'`)
				if isValidDir(dir) {
					fmt.Printf("Using Netbird directory from .env file: %s\n", dir)
					return dir
				} else {
					fmt.Printf("Invalid directory in .env file: %s\n", dir)
				}
			}
		}
	}

	stdinScanner := bufio.NewScanner(os.Stdin)
	for i := 0; i < 3; i++ {
		fmt.Print("Enter the path to the Netbird directory: ")
		if stdinScanner.Scan() {
			dir := strings.TrimSpace(stdinScanner.Text())
			if isValidDir(dir) {
				return dir
			}
			fmt.Println("Invalid directory. Please try again.")
		}
	}
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: nb <command>")
		fmt.Println("Options:")
		fmt.Println("  - start")
		fmt.Println("  - stop")
		fmt.Println("  - restart")
		fmt.Println("  - backup")
		fmt.Println("  - restore")
		os.Exit(1)
	}

	netbirdDir := getNetbirdDir()
	backupDir := filepath.Join(netbirdDir, "backups")
	
	command := os.Args[1]

	fmt.Printf("Netbird directory: %s\n", netbirdDir)
	fmt.Printf("Backup directory: %s\n", backupDir)

	switch command {
		case "start":
			fmt.Println("Starting Netbird services...")
			// Add logic to start the service here
		case "stop":
			fmt.Println("Stopping Netbird services...")
			// Add logic to stop the service here
		case "restart":
			fmt.Println("Restarting Netbird services...")
			// Add logic to restart the service here
		case "backup", "bkp":
			fmt.Println("Backing up Netbird files...")
			// Add logic to backup the service here
		case "restore":
			fmt.Println("Restoring Netbird...")
			// Add logic to restore the service here
		case "update":
			fmt.Println("Updating Netbird...")
			// Add logic to update the service here
		default:
			fmt.Printf("Unknown command: %s\n", command)
			os.Exit(1)
	}

}