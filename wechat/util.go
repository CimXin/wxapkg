package wechat

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	uuidlib "github.com/google/uuid"
	"golang.org/x/crypto/pbkdf2"
)

func getPathSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		return info.Size()
	}
	var size int64
	filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	return size
}

func uuid() string {
	newUUID, _ := uuidlib.NewRandom()
	return newUUID.String()
}

// ListFilesWithExtension extension eg: .wxapkg
func ListFilesWithExtension(dir, extension string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, extension) {
			paths = append(paths, path)
		}
		return nil
	})

	return paths, err
}

const (
	wxapkgEncryptedPrefixSize = 6 + 1024
	wxapkgPlainPrefixSize     = 1023
)

func decryptWxapkgPrefix(wxid string, data []byte) []byte {
	var (
		salt = "saltiest"
		iv   = "the iv: 16 bytes"
	)

	dk := pbkdf2.Key([]byte(wxid), []byte(salt), 1000, 32, sha1.New)
	block, _ := aes.NewCipher(dk)
	blockMode := cipher.NewCBCDecrypter(block, []byte(iv))
	originData := make([]byte, 1024)
	blockMode.CryptBlocks(originData, data[6:wxapkgEncryptedPrefixSize])
	return originData[:wxapkgPlainPrefixSize]
}

func wxapkgXORKey(wxid string) byte {
	if len(wxid) < 2 {
		return 0x66
	}
	return wxid[len(wxid)-2]
}

func decryptWxapkgFile(wxid string, data []byte) ([]byte, error) {
	if len(data) < wxapkgEncryptedPrefixSize {
		return nil, errors.New("加密包头不完整")
	}
	prefix := decryptWxapkgPrefix(wxid, data)
	decoded := make([]byte, len(prefix)+len(data)-wxapkgEncryptedPrefixSize)
	copy(decoded, prefix)
	key := wxapkgXORKey(wxid)
	for i, b := range data[wxapkgEncryptedPrefixSize:] {
		decoded[len(prefix)+i] = b ^ key
	}
	return decoded, nil
}

func ScanWxapkgItem(path string, scan bool) ([]WxapkgItem, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	if !stat.IsDir() || !scan {
		return []WxapkgItem{{
			UUID:           uuid(),
			WxId:           "unknown",
			PageTitle:      scanWxapkgTitle(path, stat.IsDir(), ""),
			Location:       path,
			Size:           getPathSize(path),
			IsDir:          stat.IsDir(),
			LastModifyTime: stat.ModTime().Unix(),
		}}, nil
	}

	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var result []WxapkgItem

	for _, entry := range entries {
		if entry.IsDir() {
			dirName := entry.Name()
			if reWxId.MatchString(dirName) {
				localPath := filepath.Join(path, dirName)

				item := WxapkgItem{
					UUID:       uuid(),
					WxId:       dirName,
					PageTitle:  scanWxapkgTitle(localPath, true, dirName),
					Location:   localPath,
					EncryptKey: dirName,
					Size:       getPathSize(localPath),
					IsDir:      true,
				}
				if info, err := os.Stat(localPath); err == nil {
					item.LastModifyTime = info.ModTime().Unix()
				}

				result = append(result, item)
			}
		}
	}

	return result, nil
}
