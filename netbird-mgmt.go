package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ========== Helper Functions ========== //

func isValidDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func parseEnvLineValue(line, key string) string {
	prefix := key + "="
	if !strings.HasPrefix(line, prefix) {
		return ""
	}

	value := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	return strings.Trim(value, `"'`)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{})
	result := make([]string, 0, len(values))

	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}

	return result
}

func envFileCandidates() []string {
	var candidates []string

	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, ".env"))
	}

	if exePath, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exePath), ".env"))
	}

	candidates = append(candidates, ".env")
	return uniqueStrings(candidates)
}

func loadEnvValue(key string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return strings.Trim(value, `"'`)
	}

	for _, path := range envFileCandidates() {
		file, err := os.Open(path)
		if err != nil {
			continue
		}

		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			if value := parseEnvLineValue(scanner.Text(), key); value != "" {
				_ = file.Close()
				return value
			}
		}
		_ = file.Close()

		if err := scanner.Err(); err != nil {
			log.Printf("[warn] failed to read env file %s: %v", path, err)
		}
	}

	return ""
}

func getNetbirdDir() string {
	if dir := strings.TrimSpace(os.Getenv("NETBIRD_DIR")); dir != "" {
		dir = strings.Trim(dir, `"'`)
		if isValidDir(dir) {
			fmt.Printf("[info] Using Netbird directory from environment variable: %s\n", dir)
			return dir
		}
		fmt.Printf("[error] Invalid directory in environment variable: %s\n", dir)
	}

	if dir := loadEnvValue("NETBIRD_DIR"); dir != "" {
		if isValidDir(dir) {
			fmt.Printf("[info] Using Netbird directory from .env file: %s\n", dir)
			return dir
		}
		fmt.Printf("[error] Invalid directory in .env file: %s\n", dir)
	}

	return ""
}

func getBackupDir() string {
	if dir := strings.TrimSpace(os.Getenv("BACKUP_DIR")); dir != "" {
		dir = strings.Trim(dir, `"'`)
		fmt.Printf("[info] Using backup directory from environment variable: %s\n", dir)
		return dir
	}

	if dir := loadEnvValue("BACKUP_DIR"); dir != "" {
		fmt.Printf("[info] Using backup directory from .env file: %s\n", dir)
		return dir
	}

	return "./backups"
}

func getNetbirdVolumeFolders() ([]string, error) {
	cmd := exec.Command("sudo", "docker", "volume", "ls", "--format", "{{.Name}}")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("failed to list docker volumes: %w: %s", err, strings.TrimSpace(string(output)))
	}

	var matchedVolumes []string
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "netbird") {
			matchedVolumes = append(matchedVolumes, line)
		}
	}

	if len(matchedVolumes) == 0 {
		return nil, fmt.Errorf("no NetBird volumes found using docker volume ls")
	}

	return matchedVolumes, nil
}

func ensureBackupDirExists(backupDir string) error {
	if info, err := os.Stat(backupDir); os.IsNotExist(err) {
		if err := os.MkdirAll(backupDir, 0o755); err != nil {
			return fmt.Errorf("[error] failed to create backup directory: %v", err)
		}
		fmt.Printf("[info] Backup directory created: %s\n", backupDir)
	} else if err != nil {
		return fmt.Errorf("[error] failed to check backup directory: %v", err)
	} else if !info.IsDir() {
		return fmt.Errorf("[error] backup path exists but is not a directory: %s", backupDir)
	}

	return nil
}

func buildBackupFileName(prefix, timeStamp string) string {
	return fmt.Sprintf("%s_%s.tar.gz", prefix, timeStamp)
}

func bkpNetbirdConfig(netbirdDir, backupDir, timeStamp string) error {
	backupFileName := buildBackupFileName("netbird-config-backup", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)

	if err := runSudoCommand(netbirdDir, "tar", "-czf", backupFile, "--exclude=backups", "-C", netbirdDir, "."); err != nil {
		return fmt.Errorf("[error] failed to create backup: %w", err)
	}

	return nil
}

func bkpNetbirdVolumes(netbirdVolumesFolders []string, backupDir, timeStamp string) error {
	backupFileName := buildBackupFileName("netbird-volumes-backup", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)
	args := []string{"tar", "-czf", backupFile, "-C", "/var/lib/docker/volumes"}
	args = append(args, netbirdVolumesFolders...)

	if err := runSudoCommand("", args...); err != nil {
		return fmt.Errorf("[error] failed to create volume backup: %w", err)
	}

	return nil
}

func getAvailableBackups(backupDir string) ([]string, error) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read backup directory: %w", err)
	}

	timestampMap := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()

		if strings.HasPrefix(name, "netbird-config-backup_") && strings.HasSuffix(name, ".tar.gz") {
			ts := strings.TrimPrefix(name, "netbird-config-backup_")
			ts = strings.TrimSuffix(ts, ".tar.gz")
			timestampMap[ts] = true
		} else if strings.HasPrefix(name, "netbird-volumes-backup_") && strings.HasSuffix(name, ".tar.gz") {
			ts := strings.TrimPrefix(name, "netbird-volumes-backup_")
			ts = strings.TrimSuffix(ts, ".tar.gz")
			timestampMap[ts] = true
		}
	}

	var timestamps []string
	for ts := range timestampMap {
		timestamps = append(timestamps, ts)
	}

	if len(timestamps) == 0 {
		return nil, fmt.Errorf("no backup files found in %s", backupDir)
	}

	sort.Slice(timestamps, func(i, j int) bool {
		return timestamps[i] > timestamps[j]
	})

	return timestamps, nil
}

func selectBackupInteractively(timestamps []string) (string, error) {
	pageSize := 5
	totalPages := (len(timestamps) + pageSize - 1) / pageSize
	currentPage := 0

	scanner := bufio.NewScanner(os.Stdin)

	for {
		startIdx := currentPage * pageSize
		endIdx := startIdx + pageSize
		if endIdx > len(timestamps) {
			endIdx = len(timestamps)
		}

		fmt.Printf("\n=== Available Backups (Page %d/%d) ===\n", currentPage+1, totalPages)
		for i := startIdx; i < endIdx; i++ {
			fmt.Printf("  [%d] Backup: %s\n", i+1, timestamps[i])
		}
		fmt.Println("---------------------------------------")

		var options []string
		if currentPage < totalPages-1 {
			options = append(options, "'n' next page")
		}
		if currentPage > 0 {
			options = append(options, "'p' previous page")
		}
		options = append(options, "'q' cancel")

		fmt.Printf("Enter backup index to restore (%s): ", strings.Join(options, ", "))

		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return "", fmt.Errorf("error reading input: %w", err)
			}
			return "", fmt.Errorf("restore canceled")
		}

		input := strings.TrimSpace(scanner.Text())
		inputLower := strings.ToLower(input)

		if inputLower == "q" || inputLower == "cancel" || inputLower == "exit" {
			return "", fmt.Errorf("restore canceled by user")
		} else if inputLower == "n" || inputLower == "next" {
			if currentPage < totalPages-1 {
				currentPage++
			} else {
				fmt.Println("[warn] You are already on the last page.")
			}
		} else if inputLower == "p" || inputLower == "prev" || inputLower == "previous" {
			if currentPage > 0 {
				currentPage--
			} else {
				fmt.Println("[warn] You are already on the first page.")
			}
		} else {
			choice, err := strconv.Atoi(input)
			if err != nil || choice < 1 || choice > len(timestamps) {
				fmt.Printf("[error] Invalid choice '%s'. Enter a number between 1 and %d.\n", input, len(timestamps))
				continue
			}
			return timestamps[choice-1], nil
		}
	}
}

func confirmAction(prompt string) bool {
	fmt.Printf("%s [Y/n]: ", prompt)

	scanner := bufio.NewScanner(os.Stdin)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			log.Printf("[warn] failed to read input: %v", err)
		}
		return false
	}

	input := strings.TrimSpace(strings.ToLower(scanner.Text()))
	return input == "" || input == "y" || input == "yes"
}

func runSudoCommand(dir string, args ...string) error {
	cmd := exec.Command("sudo", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func restoreNetbirdConfig(backupDir, netbirdDir, timeStamp string) error {
	backupFileName := buildBackupFileName("netbird-config-backup", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)

	if info, err := os.Stat(backupFile); os.IsNotExist(err) {
		return fmt.Errorf("[error] config backup file not found: %s", backupFile)
	} else if err != nil {
		return fmt.Errorf("[error] failed to check backup file: %w", err)
	} else if info.IsDir() {
		return fmt.Errorf("[error] expected a file but found directory: %s", backupFile)
	}

	if err := runSudoCommand("", "tar", "-xzf", backupFile, "-C", netbirdDir); err != nil {
		return fmt.Errorf("[error] failed to extract config backup: %w", err)
	}

	fmt.Println("[info] Configuration restored successfully.")
	return nil
}

func restoreNetbirdVolumes(backupDir, timeStamp string) error {
	backupFileName := buildBackupFileName("netbird-volumes-backup", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)

	if info, err := os.Stat(backupFile); os.IsNotExist(err) {
		return fmt.Errorf("[error] volumes backup file not found: %s", backupFile)
	} else if err != nil {
		return fmt.Errorf("[error] failed to check volumes backup file: %w", err)
	} else if info.IsDir() {
		return fmt.Errorf("[error] expected a file but found directory: %s", backupFile)
	}

	if err := runSudoCommand("", "tar", "-xzf", backupFile, "-C", "/var/lib/docker/volumes"); err != nil {
		return fmt.Errorf("[error] failed to extract volumes backup: %w", err)
	}

	fmt.Println("[info] Volumes restored successfully.")
	return nil
}

// ========== Main Functions ========== //

func startNetbird(netbirdDir string) error {
	if err := runSudoCommand(netbirdDir, "docker", "compose", "up", "-d"); err != nil {
		return fmt.Errorf("[error] failed to start Netbird: %w", err)
	}

	fmt.Println("[info] Netbird services started successfully.")
	return nil
}

func stopNetbird(netbirdDir string) error {
	if err := runSudoCommand(netbirdDir, "docker", "compose", "down"); err != nil {
		return fmt.Errorf("[error] failed to stop Netbird: %w", err)
	}

	fmt.Println("[info] Netbird services stopped successfully.")
	return nil
}

func restartNetbird(netbirdDir string) error {
	if err := stopNetbird(netbirdDir); err != nil {
		return err
	}
	if err := startNetbird(netbirdDir); err != nil {
		return err
	}
	fmt.Println("[info] Netbird services restarted successfully.")
	return nil
}

func backupNetbird(netbirdDir, backupDir string, isSafetyBackup bool) error {
	timeStamp := time.Now().Format("2006-01-02_15-04-05")
	if err := ensureBackupDirExists(backupDir); err != nil {
		return err
	}

	netbirdVolumesFolders, err := getNetbirdVolumeFolders()
	if err != nil {
		return fmt.Errorf("[error] failed to discover NetBird volumes: %w", err)
	}

	fmt.Println("[info] Stopping Netbird services before backup...")
	if err := stopNetbird(netbirdDir); err != nil {
		return fmt.Errorf("[error] failed to stop Netbird before backup: %w", err)
	}

	fmt.Println("[info] Backing up Netbird configuration")
	if err := bkpNetbirdConfig(netbirdDir, backupDir, timeStamp); err != nil {
		return err
	}

	fmt.Println("[info] Backing up Netbird volumes")
	if err := bkpNetbirdVolumes(netbirdVolumesFolders, backupDir, timeStamp); err != nil {
		return err
	}

	if !isSafetyBackup {
		fmt.Println("[info] Starting Netbird services after backup...")
		if err := startNetbird(netbirdDir); err != nil {
			return fmt.Errorf("[error] failed to start Netbird after backup: %w", err)
		}
	}

	fmt.Println("[info] Backup completed successfully.")
	return nil
}

func restoreNetbird(netbirdDir, backupDir string, force bool) error {
	timestamps, err := getAvailableBackups(backupDir)
	if err != nil {
		return err
	}
	if len(timestamps) == 0 {
		return fmt.Errorf("[error] no available backups to restore")
	}

	selectedTimestamp, err := selectBackupInteractively(timestamps)
	if err != nil {
		return err
	}
	fmt.Printf("[info] Selected backup timestamp: %s\n", selectedTimestamp)

	if !force {
		fmt.Println("[info] Before restoring, it is recommended to create a safety backup.")
		if confirmAction("Do you want to create a safety backup before restoring?") {
			if err := backupNetbird(netbirdDir, backupDir, true); err != nil {
				return fmt.Errorf("[error] failed to create safety backup before restoration: %w", err)
			}
		}
	}

	fmt.Println("[info] Restoring configuration...")
	if err := restoreNetbirdConfig(backupDir, netbirdDir, selectedTimestamp); err != nil {
		return fmt.Errorf("[error] failed to restore configuration: %w", err)
	}

	fmt.Println("[info] Restoring volumes...")
	if err := restoreNetbirdVolumes(backupDir, selectedTimestamp); err != nil {
		return fmt.Errorf("[error] failed to restore volumes: %w", err)
	}

	fmt.Println("[info] Starting Netbird services after restoration...")
	if err := startNetbird(netbirdDir); err != nil {
		return fmt.Errorf("[error] failed to start Netbird after restoration: %w", err)
	}

	return nil
}

func upgradeNetbird(netbirdDir, backupDir string) error {
	fmt.Println("[info] Creating a safety backup before pulling updates...")
	if err := backupNetbird(netbirdDir, backupDir, true); err != nil {
		return fmt.Errorf("[error] safety backup failed, aborting upgrade: %w", err)
	}

	fmt.Println("[info] Pulling latest Netbird Docker images via compose...")
	if err := runSudoCommand(netbirdDir, "docker", "compose", "pull"); err != nil {
		return fmt.Errorf("[error] failed to pull Docker Compose images: %w", err)
	}

	fmt.Println("[info] Recreating and restarting Netbird containers...")
	if err := runSudoCommand(netbirdDir, "docker", "compose", "up", "-d", "--force-recreate"); err != nil {
		return fmt.Errorf("[error] failed to start updated containers: %w", err)
	}

	fmt.Println("[info] Netbird upgrade completed successfully!")
	return nil
}

func printUsage() {
	fmt.Println("Usage: nb <command> [options]")
	fmt.Println("Options:")
	fmt.Println("  - start")
	fmt.Println("  - stop")
	fmt.Println("  - restart")
	fmt.Println("  - backup")
	fmt.Println("  - restore")
	fmt.Println("  - upgrade")
	fmt.Println()
	fmt.Println("Additional options:")
	fmt.Println("  -netbird-dir <path>")
	fmt.Println("  -backup-dir <path>")
	fmt.Println("  -force")
	fmt.Println("  -dry-run")
}

func main() {
	var netbirdDir string
	var backupDir string
	var force bool
	var dryRun bool

	flag.StringVar(&netbirdDir, "netbird-dir", "", "caminho do diretório do NetBird")
	flag.StringVar(&backupDir, "backup-dir", "", "caminho do diretório de backups")
	flag.BoolVar(&force, "force", false, "não pedir confirmação em operações destrutivas")
	flag.BoolVar(&dryRun, "dry-run", false, "executar em modo de simulação")
	flag.Parse()

	if flag.NArg() < 1 {
		printUsage()
		os.Exit(1)
	}

	command := flag.Arg(0)
	if netbirdDir == "" {
		netbirdDir = getNetbirdDir()
	}
	if netbirdDir == "" {
		log.Fatal("[error] Failed to determine Netbird directory.")
	}

	if backupDir == "" {
		backupDir = getBackupDir()
	}
	if backupDir == "" {
		log.Fatal("[error] Failed to determine backup directory.")
	}

	if dryRun {
		fmt.Printf("[info] Dry run enabled. The command '%s' would be executed.\n", command)
		return
	}

	switch command {
	case "start":
		fmt.Println("[info] Starting Netbird services...")
		if err := startNetbird(netbirdDir); err != nil {
			log.Fatalf("Error: %v", err)
		}
	case "stop":
		fmt.Println("[info] Stopping Netbird services...")
		if err := stopNetbird(netbirdDir); err != nil {
			log.Fatalf("Error: %v", err)
		}
	case "restart":
		fmt.Println("[info] Restarting Netbird services...")
		if err := restartNetbird(netbirdDir); err != nil {
			log.Fatalf("Error: %v", err)
		}
	case "backup", "bkp":
		fmt.Println("[info] Starting Netbird backup process...")
		if err := backupNetbird(netbirdDir, backupDir, false); err != nil {
			log.Fatalf("Error during backup: %v", err)
		}
	case "restore":
		fmt.Println("[info] Start Netbird restoration process...")
		if err := restoreNetbird(netbirdDir, backupDir, force); err != nil {
			log.Fatalf("Error during restoration: %v", err)
		}
		fmt.Println("[info] Netbird restoration completed successfully.")
	case "upgrade", "update":
		fmt.Println("[info] Starting Netbird upgrade process...")
		if err := upgradeNetbird(netbirdDir, backupDir); err != nil {
			log.Fatalf("Error during upgrade: %v", err)
		}
	default:
		log.Fatalf("[error] Unknown command: %s", command)
	}
}
