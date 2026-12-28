package updater

import (
	"archive/zip"
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ParseDGST extracts checksums from an Xray .dgst file.
func ParseDGST(data []byte) (map[string]string, error) {
	result := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		key, value, found := strings.Cut(scanner.Text(), "=")
		if !found {
			continue
		}
		key = strings.ToUpper(strings.TrimSpace(key))
		value = strings.ToLower(strings.TrimSpace(value))
		if key != "" && value != "" {
			result[key] = value
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("файл .dgst не содержит контрольных сумм")
	}
	return result, nil
}

// ParseChecksums parses sha256sum-compatible lines.
func ParseChecksums(data []byte) map[string]string {
	result := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		fields := strings.Fields(strings.TrimSpace(scanner.Text()))
		if len(fields) < 2 || len(fields[0]) != 64 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = filepath.Base(name)
		result[name] = strings.ToLower(fields[0])
	}
	return result
}

func sha256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// verifySHA256 compares the file hash with the expected value.
func verifySHA256(path, expected string) error {
	actual, err := sha256File(path)
	if err != nil {
		return err
	}
	expected = strings.ToLower(strings.TrimSpace(expected))
	if len(expected) != 64 {
		return fmt.Errorf("некорректная ожидаемая SHA-256: %q", expected)
	}
	if actual != expected {
		return fmt.Errorf("SHA-256 не совпадает: получено %s, ожидалось %s", actual, expected)
	}
	return nil
}

// extractFile extracts the first zip entry with the requested base name.
func extractFile(zipPath, baseName, destDir string) (string, error) {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("открытие архива: %w", err)
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || filepath.Base(entry.Name) != baseName {
			continue
		}
		source, err := entry.Open()
		if err != nil {
			return "", err
		}
		destPath := filepath.Join(destDir, baseName)
		dest, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			source.Close()
			return "", err
		}
		_, copyErr := io.Copy(dest, source)
		source.Close()
		syncErr := dest.Sync()
		closeErr := dest.Close()
		if copyErr != nil {
			return "", copyErr
		}
		if syncErr != nil {
			return "", syncErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if err := os.Chmod(destPath, 0o755); err != nil {
			return "", err
		}
		return destPath, nil
	}
	return "", fmt.Errorf("в архиве нет файла %s", baseName)
}

// replaceFile atomically installs src as dst and keeps dst+".bak".
func replaceFile(dst, src string, mode os.FileMode) error {
	if dst == "" {
		return fmt.Errorf("не задан целевой путь")
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		if err := copyFile(dst, dst+".bak", mode); err != nil {
			return fmt.Errorf("резервная копия %s: %w", dst, err)
		}
	}
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	tmp, err := os.CreateTemp(dir, ".solopanel-install-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, input); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}

func copyFile(src, dst string, mode os.FileMode) error {
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".solopanel-copy-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, input); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, dst)
}
