package main

import (
	"fmt"
	"os"
)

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

	command := os.Args[1]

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
		default:
			fmt.Printf("Unknown command: %s\n", command)
			os.Exit(1)
	}

}