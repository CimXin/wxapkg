package wechat

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

func TestScanWxapkgTitles(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		id     string
		config string
		title  string
	}{
		{"wx0000000000000001", `{"global":{"window":{"navigationBarTitleText":"示例小程序"}}}`, "示例小程序"},
		{"wx0000000000000002", `{"window":{"navigationBarTitleText":"加密示例"}}`, "加密示例"},
		{"wx0000000000000003", `{"pages":["index"]}`, ""},
	} {
		dir := filepath.Join(root, tc.id)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		data := titleTestPackage(tc.config)
		if tc.id == "wx0000000000000002" {
			data = encryptTitleTestPackage(t, tc.id, data)
		}
		if err := os.WriteFile(filepath.Join(dir, "__APP__.wxapkg"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	items, err := ScanWxapkgItem(root, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"示例小程序", "加密示例", ""}
	if len(items) != len(want) {
		t.Fatalf("got %d scan results, want %d", len(items), len(want))
	}
	for i, item := range items {
		if item.PageTitle != want[i] {
			t.Errorf("%s title = %q, want %q", item.WxId, item.PageTitle, want[i])
		}
	}
}

func titleTestPackage(config string) []byte {
	const name = "/app-config.json"
	const offset = 1400 // Store the config after the encrypted prefix.
	data := make([]byte, offset+len(config))
	data[0], data[13] = 0xBE, 0xED
	binary.BigEndian.PutUint32(data[5:], uint32(4+4+len(name)+8))
	binary.BigEndian.PutUint32(data[9:], uint32(len(data)-(18+4+len(name)+8)))
	binary.BigEndian.PutUint32(data[14:], 1)
	binary.BigEndian.PutUint32(data[18:], uint32(len(name)))
	copy(data[22:], name)
	binary.BigEndian.PutUint32(data[22+len(name):], offset)
	binary.BigEndian.PutUint32(data[26+len(name):], uint32(len(config)))
	copy(data[offset:], config)
	return data
}

func encryptTitleTestPackage(t *testing.T, id string, plain []byte) []byte {
	t.Helper()
	encrypted := make([]byte, len(plain)+7)
	copy(encrypted, "V1MMWX")
	key := pbkdf2.Key([]byte(id), []byte("saltiest"), 1000, 32, sha1.New)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	prefix := make([]byte, 1024)
	copy(prefix, plain[:1023])
	cipher.NewCBCEncrypter(block, []byte("the iv: 16 bytes")).CryptBlocks(encrypted[6:1030], prefix)
	for i, b := range plain[1023:] {
		encrypted[1030+i] = b ^ id[len(id)-2]
	}
	return encrypted
}
