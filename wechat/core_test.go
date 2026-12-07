package wechat

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnpackEntrySize(t *testing.T) {
	const reportedSize = 21281375
	const name = "/logic/game.js"

	for _, tc := range []struct {
		name        string
		payloadSize int
		wantError   string
	}{
		{name: "large entry", payloadSize: reportedSize},
		{name: "truncated payload", payloadSize: 16, wantError: "数据范围超出包大小"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const headerSize = 14
			const indexSize = 4 + 4 + len(name) + 4 + 4
			const payloadOffset = headerSize + indexSize
			pkg := make([]byte, payloadOffset+tc.payloadSize)
			pkg[0], pkg[13] = 0xBE, 0xED
			binary.BigEndian.PutUint32(pkg[5:9], uint32(indexSize))
			binary.BigEndian.PutUint32(pkg[9:13], reportedSize)
			binary.BigEndian.PutUint32(pkg[14:18], 1)
			binary.BigEndian.PutUint32(pkg[18:22], uint32(len(name)))
			copy(pkg[22:], name)
			binary.BigEndian.PutUint32(pkg[payloadOffset-8:], uint32(payloadOffset))
			binary.BigEndian.PutUint32(pkg[payloadOffset-4:], reportedSize)
			payload := pkg[payloadOffset:]
			for i := range payload {
				payload[i] = ';'
			}

			dir := t.TempDir()
			input := filepath.Join(dir, "fixture.wxapkg")
			if err := os.WriteFile(input, pkg, 0600); err != nil {
				t.Fatal(err)
			}
			item := &WxapkgItem{Location: input}
			outputDir := filepath.Join(dir, "unpacked")
			options := &UnpackOptions{OutputDir: dir, SavePath: outputDir}
			NewUnpacker(item, options).UnpackWithStatusCallback(func(*WxapkgItem) {})

			output := filepath.Join(outputDir, "logic", "game.js")
			if tc.wantError != "" {
				if item.UnpackStatus != StatusTypeError || !strings.Contains(item.UnpackErrorMessage, tc.wantError) {
					t.Fatalf("status = %q, error = %q, want error containing %q", item.UnpackStatus, item.UnpackErrorMessage, tc.wantError)
				}
				if _, err := os.Stat(output); !os.IsNotExist(err) {
					t.Fatalf("output should not exist, stat error = %v", err)
				}
				return
			}
			if item.UnpackStatus != StatusTypeFinished {
				t.Fatalf("unpack status = %q, error = %q", item.UnpackStatus, item.UnpackErrorMessage)
			}
			got, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("output differs from package payload, got %d bytes, want %d", len(got), len(payload))
			}
		})
	}
}
