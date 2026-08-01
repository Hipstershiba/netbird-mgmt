package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteAndLoadConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	cfg := appConfig{
		BaseDir:    dir,
		NetbirdDir: filepath.Join(dir, "compose"),
		BackupDir:  filepath.Join(dir, "backups"),
		LogDir:     filepath.Join(dir, "logs"),
		LogFile:    "custom.log",
		Verbose:    2,
	}

	if err := writeConfig(configPath, cfg); err != nil {
		t.Fatalf("writeConfig failed: %v", err)
	}

	loaded, err := loadConfigFromPath(configPath)
	if err != nil {
		t.Fatalf("loadConfigFromPath failed: %v", err)
	}

	if loaded.NetbirdDir != cfg.NetbirdDir {
		t.Fatalf("expected netbird dir %q, got %q", cfg.NetbirdDir, loaded.NetbirdDir)
	}
	if loaded.Verbose != cfg.Verbose {
		t.Fatalf("expected verbose %d, got %d", cfg.Verbose, loaded.Verbose)
	}
}

func TestEnsureConfigUsesDefaultsWhenNotInteractive(t *testing.T) {
	cfg := appConfig{}
	baseDir := "/tmp/netbird-mgmt-test"

	if err := ensureConfig(&cfg, baseDir); err != nil {
		t.Fatalf("ensureConfig failed: %v", err)
	}

	if cfg.BaseDir != baseDir {
		t.Fatalf("expected base dir %q, got %q", baseDir, cfg.BaseDir)
	}
	if cfg.NetbirdDir != filepath.Join(baseDir, "compose") {
		t.Fatalf("expected netbird dir %q, got %q", filepath.Join(baseDir, "compose"), cfg.NetbirdDir)
	}
}

func TestBuildLogFilePathAddsDateToCustomName(t *testing.T) {
	path := buildLogFilePath("/tmp/logs", "custom.log")
	expectedSuffix := time.Now().Format("2006-01-02")
	if filepath.Base(path) != "custom-"+expectedSuffix+".log" {
		t.Fatalf("expected custom log name with date suffix, got %q", filepath.Base(path))
	}
}

func TestWriteSessionLineWritesPlainText(t *testing.T) {
	var buf bytes.Buffer

	if err := writeSessionLine(&buf, "=== session ==="); err != nil {
		t.Fatalf("writeSessionLine failed: %v", err)
	}

	if got := buf.String(); got != "=== session ===\n" {
		t.Fatalf("expected plain session line, got %q", got)
	}
}

func TestEmitSuccessAlwaysPrintsWhenVerboseIsZero(t *testing.T) {
	previousVerbose := verboseLevel
	verboseLevel = 0
	defer func() { verboseLevel = previousVerbose }()

	previousStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = previousStdout }()

	emitSuccess("[ok] success message")
	_ = w.Close()

	output, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("failed to read captured output: %v", err)
	}
	if !strings.Contains(string(output), "[ok] success message") {
		t.Fatalf("expected success message in output, got %q", string(output))
	}
}

func TestParseCommandAndFlagsSupportsFlagsAfterCommand(t *testing.T) {
	command, args, err := parseCommandAndFlags([]string{"start", "-base-dir", "/tmp/netbird", "-verbose", "2"})
	if err != nil {
		t.Fatalf("parseCommandAndFlags failed: %v", err)
	}
	if command != "start" {
		t.Fatalf("expected command %q, got %q", "start", command)
	}
	if len(args) != 4 {
		t.Fatalf("expected 4 flag arguments, got %d", len(args))
	}
	if args[0] != "-base-dir" || args[1] != "/tmp/netbird" || args[2] != "-verbose" || args[3] != "2" {
		t.Fatalf("unexpected parsed args: %#v", args)
	}
}

func TestParseCommandAndFlagsSupportsFlagsBeforeCommand(t *testing.T) {
	command, args, err := parseCommandAndFlags([]string{"-base-dir", "/tmp/netbird", "-verbose", "2", "start"})
	if err != nil {
		t.Fatalf("parseCommandAndFlags failed: %v", err)
	}
	if command != "start" {
		t.Fatalf("expected command %q, got %q", "start", command)
	}
	if len(args) != 4 {
		t.Fatalf("expected 4 flag arguments, got %d", len(args))
	}
	if args[0] != "-base-dir" || args[1] != "/tmp/netbird" || args[2] != "-verbose" || args[3] != "2" {
		t.Fatalf("unexpected parsed args: %#v", args)
	}
}
