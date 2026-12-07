package wechat

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
)

func scanWxapkgTitle(path string, isDir bool, wxid string) string {
	files := []string{path}
	if isDir {
		files, _ = ListFilesWithExtension(path, ".wxapkg")
	}
	for _, file := range files {
		if title := readWxapkgTitle(file, wxid); title != "" {
			return title
		}
	}
	return ""
}

func readWxapkgTitle(path, wxid string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()

	var header [wxapkgHeaderSize]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return ""
	}
	var data io.ReaderAt = file
	size := info.Size()
	if !isPlainWxapkg(header[:]) {
		var encrypted [wxapkgEncryptedPrefixSize]byte
		if !reWxId.MatchString(wxid) {
			return ""
		}
		if _, err := file.ReadAt(encrypted[:], 0); err != nil {
			return ""
		}
		data = &encryptedWxapkgReader{
			file: file,
			head: decryptWxapkgPrefix(wxid, encrypted[:]),
			key:  wxapkgXORKey(wxid),
		}
		size -= wxapkgEncryptedPrefixSize - wxapkgPlainPrefixSize
	}

	// Metadata scanning reads the index and small config files only.
	index := bufio.NewReader(io.NewSectionReader(data, 0, min(size, 8<<20)))
	count, err := readWxapkgFileCount(index)
	if err != nil {
		return ""
	}
	for range count {
		entry, err := readWxapkgEntry(index, size)
		if err != nil {
			return ""
		}
		name := strings.TrimPrefix(entry.name, "/")
		if (name != "app-config.json" && name != "app.json") || entry.size > 2<<20 {
			continue
		}
		config, err := io.ReadAll(io.NewSectionReader(data, int64(entry.offset), int64(entry.size)))
		if err == nil {
			if title := configPageTitle(config); title != "" {
				return title
			}
		}
	}
	return ""
}

func configPageTitle(data []byte) string {
	type window struct {
		Title string `json:"navigationBarTitleText"`
	}
	var config struct {
		Global struct {
			Window window `json:"window"`
		} `json:"global"`
		Window window `json:"window"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return ""
	}
	if title := strings.TrimSpace(config.Global.Window.Title); title != "" {
		return title
	}
	return strings.TrimSpace(config.Window.Title)
}

type encryptedWxapkgReader struct {
	file io.ReaderAt
	head []byte
	key  byte
}

func (r *encryptedWxapkgReader) ReadAt(p []byte, offset int64) (int, error) {
	var prefixBytes int
	if offset < wxapkgPlainPrefixSize {
		prefixBytes = copy(p, r.head[offset:])
		p = p[prefixBytes:]
		offset += int64(prefixBytes)
	}
	if len(p) == 0 {
		return prefixBytes, nil
	}
	// The plaintext prefix is seven bytes shorter than the encrypted header.
	n, err := r.file.ReadAt(p, offset+wxapkgEncryptedPrefixSize-wxapkgPlainPrefixSize)
	for i := range p[:n] {
		p[i] ^= r.key
	}
	return prefixBytes + n, err
}
