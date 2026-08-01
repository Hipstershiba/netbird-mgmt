package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	verboseLevel  int
	appLogger     *log.Logger
	logFilePath   string
	logFileHandle *os.File
)

type appConfig struct {
	BaseDir    string `json:"base_dir"`
	NetbirdDir string `json:"netbird_dir"`
	BackupDir  string `json:"backup_dir"`
	LogDir     string `json:"log_dir"`
	LogFile    string `json:"log_file"`
	Verbose    int    `json:"verbose"`
}

func ensureDirExists(path string) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", path, err)
	}
	return nil
}

type logWriter struct{}

func (w logWriter) Write(p []byte) (int, error) {
	text := strings.TrimSpace(string(p))
	if text == "" {
		return len(p), nil
	}
	if appLogger != nil {
		appLogger.Print(text)
	}
	return len(p), nil
}

// ========== Helper Functions ========== //

func isValidDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func normalizePath(path string) string {
	path = strings.TrimSpace(strings.Trim(path, `"'`))
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return path
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absPath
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
			emit(1, "[warn] failed to read env file %s: %v", path, err)
		}
	}

	return ""
}

func defaultBaseDir() string {
	if dir := strings.TrimSpace(os.Getenv("NETBIRD_MGMT_DIR")); dir != "" {
		return normalizePath(dir)
	}

	if exePath, err := os.Executable(); err == nil {
		return filepath.Dir(exePath)
	}

	if wd, err := os.Getwd(); err == nil {
		return wd
	}

	return "."
}

func configFileCandidates() []string {
	var candidates []string
	if exePath, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exePath), "config.json"))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "config.json"))
	}
	candidates = append(candidates, filepath.Join(defaultBaseDir(), "config.json"))
	candidates = append(candidates, "config.json")
	return uniqueStrings(candidates)
}

func loadConfigFromPath(path string) (appConfig, error) {
	var cfg appConfig
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("failed to parse config file %s: %w", path, err)
	}
	return cfg, nil
}

func loadConfig() (appConfig, string, bool, error) {
	var cfg appConfig
	for _, path := range configFileCandidates() {
		loaded, err := loadConfigFromPath(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return cfg, path, false, fmt.Errorf("failed to read config file %s: %w", path, err)
		}
		return loaded, path, true, nil
	}
	return cfg, "", false, nil
}

func writeConfig(path string, cfg appConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func askForValue(prompt string, defaultValue string) string {
	if defaultValue != "" {
		fmt.Fprintf(os.Stdout, "%s [%s]: ", prompt, defaultValue)
	} else {
		fmt.Fprintf(os.Stdout, "%s: ", prompt)
	}

	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return defaultValue
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return defaultValue
	}
	return strings.Trim(value, `"'`)
}

func isInteractiveSession() bool {
	stdinInfo, err := os.Stdin.Stat()
	stdoutInfo, outErr := os.Stdout.Stat()
	return err == nil && outErr == nil && (stdinInfo.Mode()&os.ModeCharDevice) != 0 && (stdoutInfo.Mode()&os.ModeCharDevice) != 0
}

func ensureConfig(cfg *appConfig, baseDir string) error {
	if cfg == nil {
		return nil
	}

	if cfg.BaseDir == "" {
		cfg.BaseDir = baseDir
	}
	cfg.BaseDir = normalizePath(cfg.BaseDir)

	interactive := isInteractiveSession()
	if cfg.BaseDir == "" || cfg.NetbirdDir == "" || cfg.BackupDir == "" || cfg.LogDir == "" {
		if interactive {
			fmt.Fprintln(os.Stdout, "")
			fmt.Fprintln(os.Stdout, "First execution: configure the required paths.")
			if cfg.BaseDir == "" || cfg.BaseDir == "." {
				cfg.BaseDir = askForValue("Base directory", baseDir)
			}
			if cfg.NetbirdDir == "" {
				cfg.NetbirdDir = askForValue("NetBird directory", filepath.Join(cfg.BaseDir, "compose"))
			}
			if cfg.BackupDir == "" {
				cfg.BackupDir = askForValue("Backup directory", filepath.Join(cfg.BaseDir, "backups"))
			}
			if cfg.LogDir == "" {
				cfg.LogDir = askForValue("Log directory", filepath.Join(cfg.BaseDir, "logs"))
			}
			fmt.Fprintln(os.Stdout, "")
		} else {
			if cfg.BaseDir == "" || cfg.BaseDir == "." {
				cfg.BaseDir = baseDir
			}
			if cfg.NetbirdDir == "" {
				cfg.NetbirdDir = filepath.Join(cfg.BaseDir, "compose")
			}
			if cfg.BackupDir == "" {
				cfg.BackupDir = filepath.Join(cfg.BaseDir, "backups")
			}
			if cfg.LogDir == "" {
				cfg.LogDir = filepath.Join(cfg.BaseDir, "logs")
			}
		}
	}

	cfg.BaseDir = normalizePath(cfg.BaseDir)
	cfg.NetbirdDir = normalizePath(cfg.NetbirdDir)
	cfg.BackupDir = normalizePath(cfg.BackupDir)
	cfg.LogDir = normalizePath(cfg.LogDir)
	return nil
}

func configureInteractive(baseDir string) (appConfig, string, error) {
	cfg := appConfig{BaseDir: baseDir}
	fmt.Fprintln(os.Stdout, "")
	fmt.Fprintln(os.Stdout, "=== NetBird management configuration ===")
	fmt.Fprintln(os.Stdout, "Enter the values you want to use. Press Enter to keep the current value.")
	cfg.BaseDir = askForValue("Base directory", baseDir)
	cfg.NetbirdDir = askForValue("NetBird directory", filepath.Join(cfg.BaseDir, "compose"))
	cfg.BackupDir = askForValue("Backup directory", filepath.Join(cfg.BaseDir, "backups"))
	cfg.LogDir = askForValue("Log directory", filepath.Join(cfg.BaseDir, "logs"))
	cfg.LogFile = askForValue("Log file name", "netbird-mgmt.log")
	fmt.Fprintf(os.Stdout, "Verbose level [0-2] (%d): ", cfg.Verbose)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err == nil || err == io.EOF {
		line = strings.TrimSpace(line)
		if line != "" {
			if level, parseErr := strconv.Atoi(line); parseErr == nil && level >= 0 && level <= 2 {
				cfg.Verbose = level
			}
		}
	}
	fmt.Fprintln(os.Stdout, "")

	configPath := filepath.Join(cfg.BaseDir, "config.json")
	if err := ensureDirExists(filepath.Dir(configPath)); err != nil {
		return cfg, configPath, err
	}
	if err := writeConfig(configPath, cfg); err != nil {
		return cfg, configPath, err
	}
	return cfg, configPath, nil
}

func buildLogFilePath(logDir, logFile string) string {
	dateSuffix := time.Now().Format("2006-01-02")
	if logFile == "" {
		return filepath.Join(logDir, fmt.Sprintf("netbird-mgmt-%s.log", dateSuffix))
	}

	if filepath.IsAbs(logFile) {
		dir := filepath.Dir(logFile)
		base := filepath.Base(logFile)
		name := strings.TrimSuffix(base, filepath.Ext(base))
		return filepath.Join(dir, fmt.Sprintf("%s-%s%s", name, dateSuffix, filepath.Ext(base)))
	}

	if logDir == "" {
		logDir = "."
	}
	base := filepath.Base(logFile)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	return filepath.Join(logDir, fmt.Sprintf("%s-%s%s", name, dateSuffix, filepath.Ext(base)))
}

func initLogging(logDir, logFile string) (string, error) {
	if logDir == "" {
		logDir = filepath.Join(defaultBaseDir(), "logs")
	}
	logDir = normalizePath(logDir)

	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create log directory: %w", err)
	}

	logFile = buildLogFilePath(logDir, logFile)
	if !filepath.IsAbs(logFile) {
		logFile = filepath.Join(logDir, logFile)
	}

	logFile = normalizePath(logFile)
	file, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return "", fmt.Errorf("failed to open log file: %w", err)
	}

	if logFileHandle != nil {
		_ = logFileHandle.Close()
	}
	logFileHandle = file
	appLogger = log.New(file, "", log.Ldate|log.Ltime|log.Lmicroseconds)
	logFilePath = logFile
	return logFile, nil
}

func emit(level int, format string, args ...interface{}) {
	message := fmt.Sprintf(format, args...)
	if !strings.HasSuffix(message, "\n") {
		message += "\n"
	}

	if appLogger != nil {
		appLogger.Print(strings.TrimSuffix(message, "\n"))
	}

	if verboseLevel >= level {
		fmt.Print(message)
	} else if level == 0 {
		fmt.Print(message)
	}
}

func emitSuccess(format string, args ...interface{}) {
	message := fmt.Sprintf(format, args...)
	if !strings.HasSuffix(message, "\n") {
		message += "\n"
	}

	if appLogger != nil {
		appLogger.Print(strings.TrimSuffix(message, "\n"))
	}
	fmt.Print(message)
}

func emitPrompt(format string, args ...interface{}) {
	message := fmt.Sprintf(format, args...)
	if !strings.HasSuffix(message, "\n") {
		message += "\n"
	}

	if appLogger != nil {
		appLogger.Print(strings.TrimSuffix(message, "\n"))
	}
	fmt.Print(message)
}

func writeSessionLine(w io.Writer, format string, args ...interface{}) error {
	message := fmt.Sprintf(format, args...)
	if !strings.HasSuffix(message, "\n") {
		message += "\n"
	}

	if w != nil {
		if _, err := io.WriteString(w, message); err != nil {
			return err
		}
	}
	if verboseLevel >= 1 {
		fmt.Print(message)
	}
	return nil
}

func writeSessionHeader(command string) {
	_ = writeSessionLine(logFileHandle, "============================================================")
	_ = writeSessionLine(logFileHandle, "= NetBird management session")
	_ = writeSessionLine(logFileHandle, "= Started: %s", time.Now().Format("2006-01-02 15:04:05"))
	_ = writeSessionLine(logFileHandle, "= Command: %s", command)
	_ = writeSessionLine(logFileHandle, "= Log file: %s", logFilePath)
	_ = writeSessionLine(logFileHandle, "============================================================")
}

func writeSessionFooter() {
	_ = writeSessionLine(logFileHandle, "============================================================")
	_ = writeSessionLine(logFileHandle, "= Session finished: %s", time.Now().Format("2006-01-02 15:04:05"))
	_ = writeSessionLine(logFileHandle, "============================================================")
}

func fail(format string, args ...interface{}) {
	emit(0, format, args...)
	writeSessionFooter()
	if logFileHandle != nil {
		_ = logFileHandle.Close()
	}
	os.Exit(1)
}

func getNetbirdDir() string {
	if dir := strings.TrimSpace(os.Getenv("NETBIRD_DIR")); dir != "" {
		dir = strings.Trim(dir, `"'`)
		if isValidDir(dir) {
			emit(1, "[info] Using Netbird directory from environment variable: %s", dir)
			return dir
		}
		emit(0, "[error] Invalid directory in environment variable: %s", dir)
	}

	if dir := loadEnvValue("NETBIRD_DIR"); dir != "" {
		if isValidDir(dir) {
			emit(1, "[info] Using Netbird directory from .env file: %s", dir)
			return dir
		}
		emit(0, "[error] Invalid directory in .env file: %s", dir)
	}

	return ""
}

func getBackupDir(baseDir string) string {
	if dir := strings.TrimSpace(os.Getenv("BACKUP_DIR")); dir != "" {
		dir = normalizePath(strings.Trim(dir, `"'`))
		emit(1, "[info] Using backup directory from environment variable: %s", dir)
		return dir
	}

	if dir := loadEnvValue("BACKUP_DIR"); dir != "" {
		dir = normalizePath(dir)
		emit(1, "[info] Using backup directory from .env file: %s", dir)
		return dir
	}

	return filepath.Join(baseDir, "backups")
}

func getLogDir(baseDir string) string {
	if dir := strings.TrimSpace(os.Getenv("LOG_DIR")); dir != "" {
		return normalizePath(strings.Trim(dir, `"'`))
	}
	if dir := strings.TrimSpace(os.Getenv("NETBIRD_LOG_DIR")); dir != "" {
		return normalizePath(strings.Trim(dir, `"'`))
	}
	return filepath.Join(baseDir, "logs")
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
		emit(1, "[info] Backup directory created: %s", backupDir)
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

func runSudoCommand(dir string, streamOutput bool, args ...string) error {
	cmd := exec.Command("sudo", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdin = os.Stdin

	if streamOutput {
		var writers []io.Writer
		if verboseLevel >= 1 {
			writers = append(writers, os.Stdout)
		}
		writers = append(writers, logWriter{})
		cmd.Stdout = io.MultiWriter(writers...)
		cmd.Stderr = io.MultiWriter(writers...)
		if err := cmd.Run(); err != nil {
			if verboseLevel == 0 {
				emit(0, "[warn] docker command failed: %s", strings.Join(args, " "))
			}
			return err
		}
		return nil
	}

	output, err := cmd.CombinedOutput()
	if len(output) > 0 {
		text := strings.TrimSpace(string(output))
		if text != "" {
			if err != nil {
				emit(0, "%s", text)
			} else {
				emit(2, "%s", text)
			}
		}
	}
	if err != nil {
		return err
	}
	return nil
}

func bkpNetbirdConfig(netbirdDir, backupDir, timeStamp string) error {
	backupFileName := buildBackupFileName("netbird-config-backup", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)

	if err := runSudoCommand(netbirdDir, false, "tar", "-czf", backupFile, "--exclude=backups", "-C", netbirdDir, "."); err != nil {
		return fmt.Errorf("[error] failed to create backup: %w", err)
	}

	return nil
}

func bkpNetbirdVolumes(netbirdVolumesFolders []string, backupDir, timeStamp string) error {
	backupFileName := buildBackupFileName("netbird-volumes-backup", timeStamp)
	backupFile := filepath.Join(backupDir, backupFileName)
	args := []string{"tar", "-czf", backupFile, "-C", "/var/lib/docker/volumes"}
	args = append(args, netbirdVolumesFolders...)

	if err := runSudoCommand("", false, args...); err != nil {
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

	for {
		startIdx := currentPage * pageSize
		endIdx := startIdx + pageSize
		if endIdx > len(timestamps) {
			endIdx = len(timestamps)
		}

		emitPrompt("\n=== Available Backups (Page %d/%d) ===", currentPage+1, totalPages)
		for i := startIdx; i < endIdx; i++ {
			emitPrompt("  [%d] Backup: %s", i+1, timestamps[i])
		}
		emitPrompt("---------------------------------------")

		var options []string
		if currentPage < totalPages-1 {
			options = append(options, "'n' next page")
		}
		if currentPage > 0 {
			options = append(options, "'p' previous page")
		}
		options = append(options, "'q' cancel")

		fmt.Fprintf(os.Stdout, "Enter backup index to restore (%s): ", strings.Join(options, ", "))
		reader := bufio.NewReader(os.Stdin)
		input, err := reader.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("error reading input: %w", err)
		}
		if err == io.EOF {
			return "", fmt.Errorf("restore canceled")
		}

		input = strings.TrimSpace(input)
		inputLower := strings.ToLower(input)

		if inputLower == "q" || inputLower == "cancel" || inputLower == "exit" {
			return "", fmt.Errorf("restore canceled by user")
		} else if inputLower == "n" || inputLower == "next" {
			if currentPage < totalPages-1 {
				currentPage++
			} else {
				emitPrompt("[warn] You are already on the last page.")
			}
		} else if inputLower == "p" || inputLower == "prev" || inputLower == "previous" {
			if currentPage > 0 {
				currentPage--
			} else {
				emitPrompt("[warn] You are already on the first page.")
			}
		} else {
			choice, err := strconv.Atoi(input)
			if err != nil || choice < 1 || choice > len(timestamps) {
				emitPrompt("[error] Invalid choice '%s'. Enter a number between 1 and %d.", input, len(timestamps))
				continue
			}
			return timestamps[choice-1], nil
		}
	}
}

func confirmAction(prompt string) bool {
	fmt.Fprintf(os.Stdout, "%s [Y/n]: ", prompt)

	reader := bufio.NewReader(os.Stdin)
	input, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		emit(1, "[warn] failed to read input: %v", err)
		return false
	}

	input = strings.TrimSpace(strings.ToLower(input))
	return input == "" || input == "y" || input == "yes"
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

	if err := runSudoCommand("", false, "tar", "-xzf", backupFile, "-C", netbirdDir); err != nil {
		return fmt.Errorf("[error] failed to extract config backup: %w", err)
	}

	emit(1, "[info] Configuration restored successfully.")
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

	if err := runSudoCommand("", false, "tar", "-xzf", backupFile, "-C", "/var/lib/docker/volumes"); err != nil {
		return fmt.Errorf("[error] failed to extract volumes backup: %w", err)
	}

	emit(1, "[info] Volumes restored successfully.")
	return nil
}

// ========== Main Functions ========== //

func startNetbird(netbirdDir string) error {
	if err := runSudoCommand(netbirdDir, true, "docker", "compose", "up", "-d"); err != nil {
		return fmt.Errorf("[error] failed to start Netbird: %w", err)
	}

	emitSuccess("[ok] Netbird services started successfully.")
	return nil
}

func stopNetbird(netbirdDir string) error {
	if err := runSudoCommand(netbirdDir, true, "docker", "compose", "down"); err != nil {
		return fmt.Errorf("[error] failed to stop Netbird: %w", err)
	}

	emitSuccess("[ok] Netbird services stopped successfully.")
	return nil
}

func restartNetbird(netbirdDir string) error {
	if err := stopNetbird(netbirdDir); err != nil {
		return err
	}
	if err := startNetbird(netbirdDir); err != nil {
		return err
	}
	emitSuccess("[ok] Netbird services restarted successfully.")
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

	emit(1, "[info] Stopping Netbird services before backup...")
	if err := stopNetbird(netbirdDir); err != nil {
		return fmt.Errorf("[error] failed to stop Netbird before backup: %w", err)
	}

	emit(1, "[info] Backing up Netbird configuration")
	if err := bkpNetbirdConfig(netbirdDir, backupDir, timeStamp); err != nil {
		return err
	}

	emit(1, "[info] Backing up Netbird volumes")
	if err := bkpNetbirdVolumes(netbirdVolumesFolders, backupDir, timeStamp); err != nil {
		return err
	}

	if !isSafetyBackup {
		emit(1, "[info] Starting Netbird services after backup...")
		if err := startNetbird(netbirdDir); err != nil {
			return fmt.Errorf("[error] failed to start Netbird after backup: %w", err)
		}
	}

	emitSuccess("[ok] Backup completed successfully.")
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
	emit(1, "[info] Selected backup timestamp: %s", selectedTimestamp)

	if !force {
		emit(1, "[info] Before restoring, it is recommended to create a safety backup.")
		if confirmAction("Do you want to create a safety backup before restoring?") {
			if err := backupNetbird(netbirdDir, backupDir, true); err != nil {
				return fmt.Errorf("[error] failed to create safety backup before restoration: %w", err)
			}
		}
	}

	emit(1, "[info] Restoring configuration...")
	if err := restoreNetbirdConfig(backupDir, netbirdDir, selectedTimestamp); err != nil {
		return fmt.Errorf("[error] failed to restore configuration: %w", err)
	}

	emit(1, "[info] Restoring volumes...")
	if err := restoreNetbirdVolumes(backupDir, selectedTimestamp); err != nil {
		return fmt.Errorf("[error] failed to restore volumes: %w", err)
	}

	emit(1, "[info] Starting Netbird services after restoration...")
	if err := startNetbird(netbirdDir); err != nil {
		emit(0, "[error] Restore completed the backup extraction, but starting the containers failed.")
		emit(0, "[error] This is usually caused by docker compose, permissions, or a broken compose file.")
		return fmt.Errorf("[error] failed to start Netbird after restoration: %w", err)
	}

	emitSuccess("[ok] Restore completed successfully.")
	return nil
}

func upgradeNetbird(netbirdDir, backupDir string) error {
	emit(1, "[info] Creating a safety backup before pulling updates...")
	if err := backupNetbird(netbirdDir, backupDir, true); err != nil {
		return fmt.Errorf("[error] safety backup failed, aborting upgrade: %w", err)
	}

	emit(1, "[info] Pulling latest Netbird Docker images via compose...")
	if err := runSudoCommand(netbirdDir, true, "docker", "compose", "pull"); err != nil {
		return fmt.Errorf("[error] failed to pull Docker Compose images: %w", err)
	}

	emit(1, "[info] Recreating and restarting Netbird containers...")
	if err := runSudoCommand(netbirdDir, true, "docker", "compose", "up", "-d", "--force-recreate"); err != nil {
		return fmt.Errorf("[error] failed to start updated containers: %w", err)
	}

	emitSuccess("[ok] Netbird upgrade completed successfully!")
	return nil
}

func printUsage() {
	emitSuccess("Usage: nbm <command> [options]")
	emitSuccess("Commands:")
	emitSuccess("  start              Start NetBird services")
	emitSuccess("  stop               Stop NetBird services")
	emitSuccess("  restart            Restart NetBird services")
	emitSuccess("  backup, bkp        Create a backup")
	emitSuccess("  restore            Restore from a backup")
	emitSuccess("  upgrade, update    Pull updates and recreate containers")
	emitSuccess("  config             Configure paths and settings interactively")
	emitSuccess("  help               Show this help message")
	emitSuccess("")
	emitSuccess("Additional options:")
	emitSuccess("  -base-dir <path>")
	emitSuccess("  -netbird-dir <path>")
	emitSuccess("  -backup-dir <path>")
	emitSuccess("  -log-dir <path>")
	emitSuccess("  -log-file <path>")
	emitSuccess("  -force")
	emitSuccess("  -dry-run")
	emitSuccess("  -verbose <0|1|2>")
	emitSuccess("")
	emitSuccess("Examples:")
	emitSuccess("  nbm start")
	emitSuccess("  nbm start -base-dir /path/to/netbird")
	emitSuccess("  nbm -base-dir /path/to/netbird start")
}

func isFlagWithValue(flagName string) bool {
	switch flagName {
	case "-base-dir", "-netbird-dir", "-backup-dir", "-log-dir", "-log-file", "-verbose":
		return true
	default:
		return false
	}
}

func parseCommandAndFlags(args []string) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, nil
	}

	var command string
	var flagArgs []string

	for i := 0; i < len(args); i++ {
		token := args[i]
		if token == "" {
			continue
		}
		if token == "-h" || token == "--help" {
			flagArgs = append(flagArgs, token)
			continue
		}
		if strings.HasPrefix(token, "-") {
			flagArgs = append(flagArgs, token)
			if isFlagWithValue(token) {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
					return "", nil, fmt.Errorf("flag %s requires a value", token)
				}
				flagArgs = append(flagArgs, args[i+1])
				i++
			}
			continue
		}
		if command == "" {
			command = token
			continue
		}
		return "", nil, fmt.Errorf("unexpected argument %q", token)
	}

	return command, flagArgs, nil
}

func main() {
	var baseDir string
	var netbirdDir string
	var backupDir string
	var logDir string
	var logFile string
	var force bool
	var dryRun bool
	var cfg appConfig

	flag.StringVar(&baseDir, "base-dir", "", "diretório base para backups e logs")
	flag.StringVar(&netbirdDir, "netbird-dir", "", "caminho do diretório do NetBird")
	flag.StringVar(&backupDir, "backup-dir", "", "caminho do diretório de backups")
	flag.StringVar(&logDir, "log-dir", "", "caminho do diretório de logs")
	flag.StringVar(&logFile, "log-file", "", "caminho do arquivo de log")
	flag.BoolVar(&force, "force", false, "não pedir confirmação em operações destrutivas")
	flag.BoolVar(&dryRun, "dry-run", false, "executar em modo de simulação")
	flag.IntVar(&verboseLevel, "verbose", 0, "nível de verbosidade: 0 (erros), 1 (info), 2 (debug)")
	flag.CommandLine.SetOutput(os.Stdout)
	command, flagArgs, err := parseCommandAndFlags(os.Args[1:])
	if err != nil {
		fail("[error] %v", err)
	}
	if err := flag.CommandLine.Parse(flagArgs); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage()
			return
		}
		fail("[error] %v", err)
	}

	if command == "" {
		printUsage()
		return
	}
	loadedConfig, configPath, configFound, err := loadConfig()
	if err != nil {
		fail("[error] %v", err)
	}
	if configFound {
		cfg = loadedConfig
	}
	if command == "help" || command == "-h" || command == "--help" {
		printUsage()
		return
	}
	if command == "config" {
		baseDir := defaultBaseDir()
		cfg, configPath, err := configureInteractive(baseDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "configuration failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stdout, "Configuration saved to %s\n", configPath)
		fmt.Fprintf(os.Stdout, "base_dir=%s\n", cfg.BaseDir)
		fmt.Fprintf(os.Stdout, "netbird_dir=%s\n", cfg.NetbirdDir)
		fmt.Fprintf(os.Stdout, "backup_dir=%s\n", cfg.BackupDir)
		fmt.Fprintf(os.Stdout, "log_dir=%s\n", cfg.LogDir)
		fmt.Fprintf(os.Stdout, "log_file=%s\n", cfg.LogFile)
		fmt.Fprintf(os.Stdout, "verbose=%d\n", cfg.Verbose)
		return
	}
	if baseDir == "" {
		if cfg.BaseDir != "" {
			baseDir = cfg.BaseDir
		} else {
			baseDir = defaultBaseDir()
		}
	}
	baseDir = normalizePath(baseDir)

	if err := ensureConfig(&cfg, baseDir); err != nil {
		fail("[error] %v", err)
	}

	if netbirdDir == "" {
		if cfg.NetbirdDir != "" {
			netbirdDir = cfg.NetbirdDir
		} else {
			netbirdDir = getNetbirdDir()
		}
	}
	if backupDir == "" {
		if cfg.BackupDir != "" {
			backupDir = cfg.BackupDir
		} else {
			backupDir = getBackupDir(baseDir)
		}
	}
	backupDir = normalizePath(backupDir)

	if logDir == "" {
		if cfg.LogDir != "" {
			logDir = cfg.LogDir
		} else {
			logDir = getLogDir(baseDir)
		}
	}
	logDir = normalizePath(logDir)

	if logFile == "" {
		logFile = cfg.LogFile
	}

	if !configFound {
		if configPath == "" {
			configPath = filepath.Join(baseDir, "config.json")
		}
		if err := ensureDirExists(filepath.Dir(configPath)); err != nil {
			fail("[error] %v", err)
		}
		if err := writeConfig(configPath, cfg); err != nil {
			emit(1, "[warn] failed to write config file %s: %v", configPath, err)
		}
		emit(1, "[info] Created configuration file: %s", configPath)
	}

	if err := ensureDirExists(backupDir); err != nil {
		fail("[error] %v", err)
	}
	if err := ensureDirExists(logDir); err != nil {
		fail("[error] %v", err)
	}

	if _, err := initLogging(logDir, logFile); err != nil {
		fail("[error] %v", err)
	}

	defer func() {
		writeSessionFooter()
		if logFileHandle != nil {
			_ = logFileHandle.Close()
		}
	}()

	writeSessionHeader(command)
	emit(1, "[info] Base directory: %s", baseDir)
	emit(1, "[info] Backup directory: %s", backupDir)
	emit(1, "[info] Log directory: %s", logDir)
	emit(1, "[info] Log file: %s", logFilePath)

	if netbirdDir == "" {
		netbirdDir = getNetbirdDir()
	}
	if netbirdDir == "" {
		fail("[error] Failed to determine Netbird directory.")
	}

	if backupDir == "" {
		fail("[error] Failed to determine backup directory.")
	}

	if dryRun {
		emit(1, "[info] Dry run enabled. The command '%s' would be executed.", flag.Arg(0))
		return
	}

	switch command {
	case "start":
		emit(1, "[info] Starting Netbird services...")
		if err := startNetbird(netbirdDir); err != nil {
			fail("Error: %v", err)
		}
	case "stop":
		emit(1, "[info] Stopping Netbird services...")
		if err := stopNetbird(netbirdDir); err != nil {
			fail("Error: %v", err)
		}
	case "restart":
		emit(1, "[info] Restarting Netbird services...")
		if err := restartNetbird(netbirdDir); err != nil {
			fail("Error: %v", err)
		}
	case "backup", "bkp":
		emit(1, "[info] Starting Netbird backup process...")
		if err := backupNetbird(netbirdDir, backupDir, false); err != nil {
			fail("Error during backup: %v", err)
		}
	case "restore":
		emit(1, "[info] Start Netbird restoration process...")
		if err := restoreNetbird(netbirdDir, backupDir, force); err != nil {
			fail("Error during restoration: %v", err)
		}
		emit(1, "[info] Netbird restoration completed successfully.")
	case "upgrade", "update":
		emit(1, "[info] Starting Netbird upgrade process...")
		if err := upgradeNetbird(netbirdDir, backupDir); err != nil {
			fail("Error during upgrade: %v", err)
		}
	default:
		fail("[error] Unknown command: %s", command)
	}
}
