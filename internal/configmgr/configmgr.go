package configmgr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type HistoryEntry struct {
	Version   string    `json:"version"`
	Timestamp time.Time `json:"timestamp"`
	Path      string    `json:"path"`
	SHA256    string    `json:"sha256"`
}

func Diff(oldText, newText string) string {
	oldLines := strings.Split(strings.ReplaceAll(oldText, "\r\n", "\n"), "\n")
	newLines := strings.Split(strings.ReplaceAll(newText, "\r\n", "\n"), "\n")
	// Simple line diff (LCS-based would be better; this is basic but honest).
	var b strings.Builder
	// compute LCS table
	n, m := len(oldLines), len(newLines)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		if oldLines[i] == newLines[j] {
			fmt.Fprintf(&b, " %s\n", oldLines[i])
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			fmt.Fprintf(&b, "-%s\n", oldLines[i])
			i++
		} else {
			fmt.Fprintf(&b, "+%s\n", newLines[j])
			j++
		}
	}
	for ; i < n; i++ {
		fmt.Fprintf(&b, "-%s\n", oldLines[i])
	}
	for ; j < m; j++ {
		fmt.Fprintf(&b, "+%s\n", newLines[j])
	}
	return b.String()
}

func Plan(activePath, newPath string) (string, error) {
	oldB, err := os.ReadFile(activePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			oldB = nil
		} else {
			return "", fmt.Errorf("read active config: %w", err)
		}
	}
	newB, err := os.ReadFile(newPath)
	if err != nil {
		return "", fmt.Errorf("read new config: %w", err)
	}
	if string(oldB) == string(newB) {
		return "no changes\n", nil
	}
	return Diff(string(oldB), string(newB)), nil
}

func hashBytes(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func Apply(newPath, activePath, historyDir string) (HistoryEntry, error) {
	newB, err := os.ReadFile(newPath)
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("read new config: %w", err)
	}
	if err := os.MkdirAll(historyDir, 0o755); err != nil {
		return HistoryEntry{}, fmt.Errorf("create history dir: %w", err)
	}
	// backup current active if exists
	if oldB, err := os.ReadFile(activePath); err == nil {
		entry := HistoryEntry{
			Version:   fmt.Sprintf("%d", time.Now().UTC().UnixNano()),
			Timestamp: time.Now().UTC(),
			Path:      activePath,
			SHA256:    hashBytes(oldB),
		}
		histFile := filepath.Join(historyDir, entry.Version+".yaml")
		if err := os.WriteFile(histFile, oldB, 0o600); err != nil {
			return HistoryEntry{}, fmt.Errorf("write history backup: %w", err)
		}
		metaB, _ := json.Marshal(entry)
		_ = os.WriteFile(filepath.Join(historyDir, entry.Version+".json"), metaB, 0o600)
	} else if !errors.Is(err, os.ErrNotExist) {
		return HistoryEntry{}, fmt.Errorf("read active config: %w", err)
	}

	// atomic replace
	dir := filepath.Dir(activePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return HistoryEntry{}, fmt.Errorf("create active dir: %w", err)
	}
	tmp := filepath.Join(dir, ".tmp-config-*")
	f, err := os.CreateTemp(dir, ".tmp-config-*")
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("create temp config: %w", err)
	}
	tmp = f.Name()
	if _, err := f.Write(newB); err != nil {
		f.Close()
		os.Remove(tmp)
		return HistoryEntry{}, fmt.Errorf("write temp config: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return HistoryEntry{}, fmt.Errorf("close temp config: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		os.Remove(tmp)
		return HistoryEntry{}, fmt.Errorf("chmod temp config: %w", err)
	}
	if err := os.Rename(tmp, activePath); err != nil {
		os.Remove(tmp)
		return HistoryEntry{}, fmt.Errorf("activate config: %w", err)
	}
	return HistoryEntry{Timestamp: time.Now().UTC(), Path: activePath, SHA256: hashBytes(newB)}, nil
}

func Rollback(activePath, historyDir string) (HistoryEntry, error) {
	entries, err := listHistory(historyDir)
	if err != nil {
		return HistoryEntry{}, err
	}
	if len(entries) == 0 {
		return HistoryEntry{}, fmt.Errorf("no config history found")
	}
	latest := entries[len(entries)-1]
	b, err := os.ReadFile(latest.Path)
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("read history config: %w", err)
	}
	// apply history version as active (and backup current)
	// write current to history as well? keep simple: just restore
	dir := filepath.Dir(activePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return HistoryEntry{}, fmt.Errorf("create active dir: %w", err)
	}
	f, err := os.CreateTemp(dir, ".tmp-config-*")
	if err != nil {
		return HistoryEntry{}, fmt.Errorf("create temp config: %w", err)
	}
	tmp := f.Name()
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(tmp)
		return HistoryEntry{}, err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return HistoryEntry{}, err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		os.Remove(tmp)
		return HistoryEntry{}, err
	}
	if err := os.Rename(tmp, activePath); err != nil {
		os.Remove(tmp)
		return HistoryEntry{}, err
	}
	// remove used history entry
	_ = os.Remove(latest.Path)
	_ = os.Remove(strings.TrimSuffix(latest.Path, ".yaml") + ".json")
	return latest, nil
}

func listHistory(historyDir string) ([]HistoryEntry, error) {
	entries, err := os.ReadDir(historyDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read history dir: %w", err)
	}
	var out []HistoryEntry
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".yaml")
		out = append(out, HistoryEntry{Version: name, Path: filepath.Join(historyDir, e.Name())})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}
