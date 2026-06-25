package main

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type AdminBackupCfg struct {
	Enabled          bool     `json:"enabled"`
	Recurrence       string   `json:"recurrence"`
	Retention        int      `json:"retention"`
	LastBackupAt     string   `json:"last_backup_at"`
	LastSyncAt       string   `json:"last_sync_at"`
	OfflineQueueSize int      `json:"offline_queue_size"`
	Status           string   `json:"status"`
	DeltaPath        string   `json:"delta_path,omitempty"`
	RemoteURL        string   `json:"remote_url,omitempty"`
}

func getDataDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".abarrotes-pdv")
}

func adminCfgPath() string { return filepath.Join(getDataDir(), "admin_backup.json") }

func loadAdminBackupCfg() AdminBackupCfg {
	var cfg AdminBackupCfg
	b, err := os.ReadFile(adminCfgPath())
	if err != nil {
		cfg = AdminBackupCfg{Enabled: true, Recurrence: "0 3 * * *", Retention: 7, Status: "enabled"}
		saveAdminBackupCfg(cfg)
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	if cfg.Recurrence == "" {
		cfg.Recurrence = "0 3 * * *"
	}
	if cfg.Retention <= 0 {
		cfg.Retention = 7
	}
	schemaPath := filepath.Join(getDataDir(), "schema.sql")
	if cfg.DeltaPath == "" && fileExists(schemaPath) {
		cfg.DeltaPath = "delta"
	}
	return cfg
}

func saveAdminBackupCfg(cfg AdminBackupCfg) {
	b, _ := json.MarshalIndent(cfg, "", "  ")
	_ = os.WriteFile(adminCfgPath(), b, 0644)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func cleanupOldBackups(retention int) {
	if retention <= 0 {
		retention = 7
	}
	backupDir := filepath.Join(getDataDir(), "backups")
	entries, _ := os.ReadDir(backupDir)
	if len(entries) <= retention {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var items []item
	for _, e := range entries {
		i, _ := e.Info()
		items = append(items, item{e.Name(), i.ModTime()})
	}
	for i := 0; i < len(items)-1; i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].mod.Before(items[i].mod) {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
	for idx := 0; idx < len(items)-retention; idx++ {
		_ = os.Remove(filepath.Join(backupDir, items[idx].name))
	}
}

func performBackup() (string, error) {
	backupDir := filepath.Join(getDataDir(), "backups")
	_ = os.MkdirAll(backupDir, 0755)
	ts := time.Now().Format("20060102-150405")
	outPath := filepath.Join(backupDir, fmt.Sprintf("pdv-backup-%s.tar.gz", ts))
	f, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()
	base := getDataDir()
	_ = filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(base, p)
		if rel == "" {
			return nil
		}
		if strings.HasPrefix(rel, "backups"+string(filepath.Separator)) {
			if info.IsDir() {
				return nil
			}
			if strings.Contains(rel, "pdv-backup-") {
				return nil
			}
		}
		hdr, _ := tar.FileInfoHeader(info, "")
		hdr.Name = rel
		if info.IsDir() {
			_ = tw.WriteHeader(hdr)
			return nil
		}
		_ = tw.WriteHeader(hdr)
		in, err := os.Open(p)
		if err != nil {
			return nil
		}
		_, _ = io.Copy(tw, in)
		in.Close()
		return nil
	})
	cfg := loadAdminBackupCfg()
	cfg.LastBackupAt = time.Now().Format(time.RFC3339)
	saveAdminBackupCfg(cfg)
	return outPath, nil
}

func simulateSyncNow() (string, error) {
	cfg := loadAdminBackupCfg()
	if cfg.RemoteURL == "" {
		return "", fmt.Errorf("remote_url no configurado")
	}
	outPath, err := performBackup()
	if err != nil {
		return "", err
	}
	cfg.LastSyncAt = time.Now().Format(time.RFC3339)
	saveAdminBackupCfg(cfg)
	return outPath, nil
}

func offlineQueueSize() int {
	queueDir := filepath.Join(getDataDir(), "offline_queue")
	entries, _ := os.ReadDir(queueDir)
	return len(entries)
}

func drainOfflineQueue() (int, error) {
	queueDir := filepath.Join(getDataDir(), "offline_queue")
	entries, err := os.ReadDir(queueDir)
	if err != nil {
		return 0, err
	}
	_ = os.MkdirAll(filepath.Join(getDataDir(), "synced"), 0755)
	count := 0
	for _, e := range entries {
		count++
		src := filepath.Join(queueDir, e.Name())
		dst := filepath.Join(getDataDir(), "synced", e.Name())
		_ = os.Rename(src, dst)
	}
	cfg := loadAdminBackupCfg()
	cfg.OfflineQueueSize = 0
	saveAdminBackupCfg(cfg)
	return count, nil
}

func handleAdminBackupConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := loadAdminBackupCfg()
		cfg.OfflineQueueSize = offlineQueueSize()
		jsonResp(w, cfg)
	case http.MethodPut:
		var cfg AdminBackupCfg
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			jsonErr(w, "json invalido", 400)
			return
		}
		if cfg.Retention <= 0 {
			cfg.Retention = 7
		}
		saveAdminBackupCfg(cfg)
		jsonResp(w, map[string]string{"ok": "config guardada"})
	default:
		jsonErr(w, "method not allowed", 405)
	}
}

func handleAdminBackupRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, "method not allowed", 405)
		return
	}
	outPath, err := performBackup()
	if err != nil {
		jsonErr(w, err.Error(), 500)
		return
	}
	jsonResp(w, map[string]string{"ok": "backup creado", "path": outPath})
}

func handleAdminSyncRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, "method not allowed", 405)
		return
	}
	outPath, err := simulateSyncNow()
	if err != nil {
		jsonErr(w, err.Error(), 500)
		return
	}
	jsonResp(w, map[string]string{"ok": "sync ok", "backup": outPath})
}

func handleAdminOfflineDrain(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonErr(w, "method not allowed", 405)
		return
	}
	n, err := drainOfflineQueue()
	if err != nil {
		jsonErr(w, err.Error(), 500)
		return
	}
	jsonResp(w, map[string]string{"ok": "queue vaciada", "count": strconv.Itoa(n)})
}

func handleAdminExportFull(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonErr(w, "method not allowed", 405)
		return
	}
	outPath, err := performBackup()
	if err != nil {
		jsonErr(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", "attachment; filename=pdv-export-full.tar.gz")
	http.ServeFile(w, r, outPath)
}

func handleAdminStatus(w http.ResponseWriter, r *http.Request) {
	cfg := loadAdminBackupCfg()
	status := map[string]interface{}{
		"time":            time.Now().Format(time.RFC3339),
		"status":          cfg.Status,
		"last_backup_at":  cfg.LastBackupAt,
		"last_sync_at":    cfg.LastSyncAt,
		"offline_queue":   offlineQueueSize(),
		"retention":       cfg.Retention,
		"recurrence":      cfg.Recurrence,
		"remote_url":      cfg.RemoteURL,
		"backup_path":     filepath.Join(getDataDir(), "backups"),
		"config_path":     adminCfgPath(),
		"offline_enabled": true,
		"sync_enabled":    cfg.RemoteURL != "" && cfg.Enabled,
	}
	jsonResp(w, status)
}
