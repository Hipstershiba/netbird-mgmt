package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ==========  Helper Functions ========== //

func isValidDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func getNetbirdDir() string {
	if dir := os.Getenv("NETBIRD_DIR"); dir != "" && isValidDir(dir) {
		fmt.Printf("[info] Using Netbird directory from environment variable: %s\n", dir)
		return dir
	} else if dir != "" {
		fmt.Printf("[error] Invalid directory in environment variable: %s\n", dir)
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
					fmt.Printf("[info] Using Netbird directory from .env file: %s\n", dir)
					return dir
				} else {
					fmt.Printf("[error] Invalid directory in .env file: %s\n", dir)
				}
			}
		}
	}
	return ""
}

func getBackupDir() string {
	if dir := os.Getenv("BACKUP_DIR"); dir != "" {
		dir = strings.Trim(dir, `"'`)
		fmt.Printf("[info] Using backup directory from environment variable: %s\n", dir)
		return dir
	}

	file, err := os.Open(".env")
	if err == nil {
		defer file.Close()
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "BACKUP_DIR=") {
				dir := strings.TrimPrefix(line, "BACKUP_DIR=")
				dir = strings.Trim(dir, `"'`)
				if dir != "" {
					fmt.Printf("[info] Using backup directory from .env file: %s\n", dir)
					return dir
				}
			}
		}
	}

	defaultDir := "./backups"
	return defaultDir
}

func getNetbirdVolumeFolders() ([]string, error) {
	cmd := exec.Command("sudo", "ls", "/var/lib/docker/volumes")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("failed to list docker volumes: %w", err)
	}

	var matchedVolumes []string
	lines := strings.Split(string(output), "\n")

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "netbird") {
			matchedVolumes = append(matchedVolumes, line)
		}
	}

	if len(matchedVolumes) == 0 {
		return nil, fmt.Errorf("no NetBird volumes found in /var/lib/docker/volumes")
	}

	return matchedVolumes, nil
}

func ensureBackupDirExists(backupDir string) error {
	if info, err := os.Stat(backupDir); os.IsNotExist(err) {
		if err := os.MkdirAll(backupDir, 0755); err != nil {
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

func bkpNetbirdConfig(netbirdDir, backupDir, timeStamp string) error {
	backupFileName := fmt.Sprintf("netbird-config-backup_%s.tar.gz", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)
	cmd := exec.Command("sudo", "tar", "-czf", backupFile, "--exclude=backups", "-C", netbirdDir, ".")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("[error] failed to create backup: %v", err)
	}
	return nil
}

func bkpNetbirdVolumes(netbirdVolumesFolders []string, backupDir, timeStamp string) error {
	backupFileName := fmt.Sprintf("netbird-volumes-backup_%s.tar.gz", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)
	args := []string{"tar", "-czf", backupFile, "-C", "/var/lib/docker/volumes"}
	args = append(args, netbirdVolumesFolders...)
	cmd := exec.Command("sudo", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("[error] failed to create volume backup: %v", err)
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

		// Extrai o timestamp dos arquivos de configuracao ou volumes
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

	// Ordena em ordem decrescente (mais recente primeiro)
	sort.Slice(timestamps, func(i, j int) bool {
		return timestamps[i] > timestamps[j]
	})

	return timestamps, nil
}

func selectBackupInteractively(timestamps []string) (string, error) {
	pageSize := 5 // Quantidade de backups exibidos por pagina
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

		// Monta as opcoes de navegacao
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
			// Tenta converter a escolha para numero de indice
			choice, err := strconv.Atoi(input)
			if err != nil || choice < 1 || choice > len(timestamps) {
				fmt.Printf("[error] Invalid choice '%s'. Enter a number between 1 and %d.\n", input, len(timestamps))
				continue
			}
			return timestamps[choice-1], nil
		}
	}
}

func restoreNetbirdConfig(backupDir, netbirdDir, timeStamp string) error {
	// 1. Monta o nome do arquivo exatamente no mesmo padrão gerado no backup
	backupFileName := fmt.Sprintf("netbird-config-backup_%s.tar.gz", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)

	// 2. Valida se o arquivo de backup realmente existe
	if info, err := os.Stat(backupFile); os.IsNotExist(err) {
		return fmt.Errorf("[error] config backup file not found: %s", backupFile)
	} else if err != nil {
		return fmt.Errorf("[error] failed to check backup file: %w", err)
	} else if info.IsDir() {
		return fmt.Errorf("[error] expected a file but found directory: %s", backupFile)
	}

	// 3. Executa o tar para descompactar os arquivos na pasta do NetBird (-C netbirdDir)
	cmd := exec.Command("sudo", "tar", "-xzf", backupFile, "-C", netbirdDir)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("[error] failed to extract config backup: %w", err)
	}

	fmt.Println("[info] Configuration restored successfully.")
	return nil
}

func restoreNetbirdVolumes(backupDir, timeStamp string) error {
	// 1. Monta o nome do arquivo de backup dos volumes
	backupFileName := fmt.Sprintf("netbird-volumes-backup_%s.tar.gz", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)

	// 2. Valida se o arquivo de backup realmente existe no disco
	if info, err := os.Stat(backupFile); os.IsNotExist(err) {
		return fmt.Errorf("[error] volumes backup file not found: %s", backupFile)
	} else if err != nil {
		return fmt.Errorf("[error] failed to check volumes backup file: %w", err)
	} else if info.IsDir() {
		return fmt.Errorf("[error] expected a file but found directory: %s", backupFile)
	}

	// 3. Executa o tar com sudo para descompactar diretamente em /var/lib/docker/volumes
	cmd := exec.Command("sudo", "tar", "-xzf", backupFile, "-C", "/var/lib/docker/volumes")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("[error] failed to extract volumes backup: %w", err)
	}

	fmt.Println("[info] Volumes restored successfully.")
	return nil
}

// ========== Main Functions ========== //

func startNetbird(netbirdDir string) error {
	cmd := exec.Command("sudo", "docker", "compose", "up", "-d")
	cmd.Dir = netbirdDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("[error] failed to start Netbird: %v", err)
	}

	fmt.Println("[info] Netbird services started successfully.")
	return nil
}

func stopNetbird(netbirdDir string) error {
	cmd := exec.Command("sudo", "docker", "compose", "down")
	cmd.Dir = netbirdDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("[error] failed to stop Netbird: %v", err)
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
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[info] Stopping Netbird services before backup...")
	if err := stopNetbird(netbirdDir); err != nil {
		fmt.Fprintf(os.Stderr, "Error stopping Netbird: %v\n", err)
		os.Exit(1)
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
			fmt.Fprintf(os.Stderr, "Error starting Netbird: %v\n", err)
			os.Exit(1)
		}
	}
	fmt.Println("[info] Backup completed successfully.")
	return nil
}

func restoreNetbird(netbirdDir, backupDir string) error {
	timestamps, err := getAvailableBackups(backupDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if len(timestamps) == 0 {
		fmt.Println("[info] No available backups to restore.")
		os.Exit(1)
	}
	selectedTimestamp, err := selectBackupInteractively(timestamps)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("[info] Selected backup timestamp: %s\n", selectedTimestamp)
	fmt.Println("[info] Stopping Netbird services before restoration...")
	if err := stopNetbird(netbirdDir); err != nil {
		fmt.Fprintf(os.Stderr, "Error stopping Netbird: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[info] Restoring configuration...")
	if err := restoreNetbirdConfig(backupDir, netbirdDir, selectedTimestamp); err != nil {
		fmt.Fprintf(os.Stderr, "Error restoring configuration: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[info] Restoring volumes...")
	if err := restoreNetbirdVolumes(backupDir, selectedTimestamp); err != nil {
		fmt.Fprintf(os.Stderr, "Error restoring volumes: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("[info] Starting Netbird services after restoration...")
	if err := startNetbird(netbirdDir); err != nil {
		fmt.Fprintf(os.Stderr, "Error starting Netbird: %v\n", err)
		os.Exit(1)
	}
	return nil
}

func upgradeNetbird(netbirdDir, backupDir string) error {
	// 1. Executa o backup de segurança automático antes do upgrade
	fmt.Println("[info] Creating a safety backup before pulling updates...")
	if err := backupNetbird(netbirdDir, backupDir, true); err != nil {
		return fmt.Errorf("[error] safety backup failed, aborting upgrade: %w", err)
	}

	// 2. Baixa as imagens definidas no docker-compose.yml
	fmt.Println("[info] Pulling latest Netbird Docker images via compose...")
	cmdPull := exec.Command("sudo", "docker", "compose", "pull")
	cmdPull.Dir = netbirdDir
	cmdPull.Stdout = os.Stdout
	cmdPull.Stderr = os.Stderr

	if err := cmdPull.Run(); err != nil {
		return fmt.Errorf("[error] failed to pull Docker Compose images: %w", err)
	}

	// 4. Força a recriação de todos os contêineres com as novas imagens
	fmt.Println("[info] Recreating and restarting Netbird containers...")
	cmdUp := exec.Command("sudo", "docker", "compose", "up", "-d", "--force-recreate")
	cmdUp.Dir = netbirdDir
	cmdUp.Stdout = os.Stdout
	cmdUp.Stderr = os.Stderr

	if err := cmdUp.Run(); err != nil {
		return fmt.Errorf("[error] failed to start updated containers: %w", err)
	}

	fmt.Println("[info] Netbird upgrade completed successfully!")
	return nil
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
		fmt.Println("  - upgrade")
		os.Exit(1)
	}

	command := os.Args[1]

	netbirdDir := getNetbirdDir()
	if netbirdDir == "" {
		fmt.Println("[error] Failed to determine Netbird directory.")
		os.Exit(1)
	}
	backupDir := getBackupDir()
	if backupDir == "" {
		fmt.Println("[error] Failed to determine backup directory.")
		os.Exit(1)
	}
	
	switch command {
		case "start":
			fmt.Println("[info] Starting Netbird services...")
			if err := startNetbird(netbirdDir); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
		case "stop":
			fmt.Println("[info] Stopping Netbird services...")
			if err := stopNetbird(netbirdDir); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
		case "restart":
			fmt.Println("[info] Restarting Netbird services...")
			if err := restartNetbird(netbirdDir); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
		case "backup", "bkp":
			fmt.Println("[info] Starting Netbird backup process...")
			if err := backupNetbird(netbirdDir, backupDir, false); err != nil {
				fmt.Fprintf(os.Stderr, "Error during backup: %v\n", err)
				os.Exit(1)
			}
		case "restore":
			fmt.Println("[info] Start Netbird restoration process...")
			if err := restoreNetbird(netbirdDir, backupDir); err != nil {
				fmt.Fprintf(os.Stderr, "Error during restoration: %v\n", err)
				os.Exit(1)
			}
			fmt.Println("[info] Netbird restoration completed successfully.")
		case "upgrade", "update":
			fmt.Println("[info] Starting Netbird upgrade process...")
			if err := upgradeNetbird(netbirdDir, backupDir); err != nil {
				fmt.Fprintf(os.Stderr, "Error during upgrade: %v\n", err)
				os.Exit(1)
			}
		default:
			fmt.Printf("[error] Unknown command: %s\n", command)
			os.Exit(1)
	}

}