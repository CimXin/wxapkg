package wechat

import (
	"encoding/binary"
	"io"

	"github.com/pkg/errors"
)

const wxapkgHeaderSize = 14

type wxapkgEntry struct {
	name   string
	offset uint32
	size   uint32
}

func isPlainWxapkg(data []byte) bool {
	return len(data) >= wxapkgHeaderSize && data[0] == 0xBE && data[wxapkgHeaderSize-1] == 0xED
}

func readWxapkgFileCount(r io.Reader) (uint32, error) {
	var header [wxapkgHeaderSize + 4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil || !isPlainWxapkg(header[:]) {
		return 0, errors.New("wxapkg 文件结构不合法")
	}
	count := binary.BigEndian.Uint32(header[wxapkgHeaderSize:])
	if count > 102400 {
		return 0, errors.Errorf("文件总数量 %d 超出上限 102400", count)
	}
	return count, nil
}

func readWxapkgEntry(r io.Reader, packageSize int64) (wxapkgEntry, error) {
	var entry wxapkgEntry
	var nameLen uint32
	if err := binary.Read(r, binary.BigEndian, &nameLen); err != nil {
		return entry, errors.Wrap(err, "读取文件名长度失败")
	}
	if nameLen > 1024 {
		return entry, errors.Errorf("文件名长度 %d 超出上限 1024 字节", nameLen)
	}
	name := make([]byte, nameLen)
	if _, err := io.ReadFull(r, name); err != nil {
		return entry, errors.Wrap(err, "读取文件名失败")
	}
	entry.name = string(name)
	if err := binary.Read(r, binary.BigEndian, &entry.offset); err != nil {
		return entry, errors.Wrapf(err, "读取文件 %s 的偏移失败", entry.name)
	}
	if err := binary.Read(r, binary.BigEndian, &entry.size); err != nil {
		return entry, errors.Wrapf(err, "读取文件 %s 的长度失败", entry.name)
	}
	if int64(entry.offset)+int64(entry.size) > packageSize {
		return entry, errors.Errorf("文件 %s 的数据范围超出包大小（偏移 %d，长度 %d，包大小 %d 字节）", entry.name, entry.offset, entry.size, packageSize)
	}
	return entry, nil
}
