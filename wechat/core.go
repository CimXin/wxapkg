package wechat

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/pkg/errors"
)

var reWxId = regexp.MustCompile(`^wx[0-9a-f]{16}$`)

type StatusType string

var (
	StatusTypeRunning  StatusType = "running"
	StatusTypeFinished StatusType = "finished"
	StatusTypeError    StatusType = "error"
)

type UnpackOptions struct {
	EnableDecrypt      bool
	EnableJsBeautify   bool
	EnableHtmlBeautify bool
	EnableJsonBeautify bool
	OutputDir          string
	SavePath           string
}

type WxapkgItem struct {
	UUID            string
	WxId            string
	PageTitle       string
	Location        string
	EncryptKey      string
	Size            int64
	IsDir           bool
	LastModifyTime  int64
	WxapkgFilePaths []string

	UnpackStatus       StatusType
	UnpackCurrent      int64
	UnpackTotal        int64
	UnpackProgress     float64
	UnpackCurrentFile  string
	UnpackSavePath     string
	UnpackErrorMessage string
}

func (u *WxapkgItem) SetErrorState(msg string) {
	u.UnpackErrorMessage = msg
	u.UnpackStatus = StatusTypeError
}

func (u *WxapkgItem) IncreaseProgress(currentFile string) {
	u.UnpackCurrent++
	u.UnpackCurrentFile = currentFile
	if u.UnpackTotal != 0 {
		u.UnpackProgress = float64(u.UnpackCurrent) / float64(u.UnpackTotal) * 100
	}
}

type WxapkgFileItemStructure struct {
	wxapkgEntry
	savePath string

	rawFileData *[]byte
	rawFilePath *string
}

// PathScanResult GetDefaultPaths 的返回类型
type PathScanResult struct {
	Paths []string // 检测到的小程序安装目录
	Logs  string   // 检测过程的日志详情
}

type platform interface {
	GetDefaultPaths() PathScanResult
}

var Platform = newPlatform()

type Unpacker struct {
	item    *WxapkgItem
	options *UnpackOptions
	locker  sync.Mutex

	files       []*WxapkgFileItemStructure
	fileNameMap map[string]bool
}

func NewUnpacker(item *WxapkgItem, options *UnpackOptions) *Unpacker {
	return &Unpacker{
		item:        item,
		options:     options,
		locker:      sync.Mutex{},
		files:       []*WxapkgFileItemStructure{},
		fileNameMap: map[string]bool{},
	}
}

func (u *Unpacker) init() error {
	var err error
	u.options.OutputDir, err = filepath.Abs(u.options.OutputDir)
	if err != nil {
		return errors.Errorf("检查输出目录 '%s' 出错，%v", u.options.OutputDir, err)
	}

	if u.item.IsDir {
		files, err := ListFilesWithExtension(u.item.Location, ".wxapkg")
		if err != nil {
			return errors.Errorf("扫描目录 '%s' 下 wxapkg 文件失败，%v", u.item.Location, err)
		}
		if len(files) == 0 {
			return errors.Errorf("目录 '%s' 下没有 wxapkg 文件", u.item.Location)
		}
		u.item.WxapkgFilePaths = files
	} else {
		u.item.WxapkgFilePaths = []string{u.item.Location}
	}

	// 直接使用前端传入的SavePath
	u.item.UnpackSavePath = u.options.SavePath

	return nil
}

func (u *Unpacker) analyzeAll() error {
	for _, wxapkgFile := range u.item.WxapkgFilePaths {
		fileData, err := os.ReadFile(wxapkgFile)
		if err != nil {
			return err
		}

		if !isPlainWxapkg(fileData) {
			if !u.options.EnableDecrypt {
				return errors.Errorf("小程序文件 '%s' 为加密文件，请在解包配置中启用解密", wxapkgFile)
			}
			if u.item.EncryptKey == "" {
				return errors.Errorf("小程序文件 '%s' 为加密文件，未设置解密密钥，秘钥为小程序的 wxid，格式：^wx[0-9a-f]{16}$", wxapkgFile)
			}

			fileData, err = decryptWxapkgFile(u.item.EncryptKey, fileData)
			if err != nil {
				return errors.Errorf("解密小程序文件 '%s' 失败, %v", wxapkgFile, err)
			}
		}

		files, err := u.analyze(fileData, wxapkgFile)
		if err != nil {
			return errors.Errorf("解析小程序文件 '%s' 失败, %v", wxapkgFile, err)
		}

		u.files = append(u.files, files...)
	}

	return nil
}

func (u *Unpacker) analyze(data []byte, wxapkgFilePath string) ([]*WxapkgFileItemStructure, error) {
	f := bytes.NewReader(data)
	fileCount, err := readWxapkgFileCount(f)
	if err != nil {
		return nil, err
	}

	result := make([]*WxapkgFileItemStructure, fileCount)
	for i := range result {
		entry, err := readWxapkgEntry(f, int64(len(data)))
		if err != nil {
			return nil, err
		}
		item := &WxapkgFileItemStructure{
			wxapkgEntry: entry,
			rawFileData: &data,
			rawFilePath: &wxapkgFilePath,
		}

		// check if a file path exists, use a.txt -> a-1.txt -> a-2.txt
		var j = 1
		name := entry.name
		for u.fileNameMap[item.name] {
			dot := strings.LastIndex(name, ".")
			if dot == -1 { // no extension
				item.name = fmt.Sprintf("%s-%d", item.name, j)
			} else {
				item.name = fmt.Sprintf("%s-%d%s", item.name[:dot], j, item.name[dot:])
			}
			j++
		}
		u.fileNameMap[item.name] = true

		// combine paths and check
		item.savePath, err = filepath.Abs(filepath.Join(u.item.UnpackSavePath, item.name))
		if err != nil {
			return nil, errors.Errorf("文件名拼接出错，%v", err)
		}
		if !strings.HasPrefix(item.savePath, u.item.UnpackSavePath) {
			return nil, errors.Errorf("文件名 %s 会导致目录穿越", item.name)
		}
		result[i] = item
	}

	return result, nil
}

func (u *Unpacker) UnpackWithStatusCallback(callback func(item *WxapkgItem)) {
	if err := u.init(); err != nil {
		u.item.SetErrorState(err.Error())
		callback(u.item)
		return
	}

	if err := u.analyzeAll(); err != nil {
		u.item.SetErrorState(err.Error())
		callback(u.item)
		return
	}

	u.item.UnpackTotal += int64(len(u.files))
	u.item.UnpackStatus = StatusTypeRunning
	callback(u.item)

	var hasError = u.unpack(20, callback)

	if !hasError {
		u.item.UnpackStatus = StatusTypeFinished
		callback(u.item)
	}
}

func (u *Unpacker) lock(f func()) {
	u.locker.Lock()
	defer u.locker.Unlock()
	f()
}

func (u *Unpacker) unpack(thread int, callback func(item *WxapkgItem)) bool {
	// Save files
	var chFiles = make(chan *WxapkgFileItemStructure)
	var wg = sync.WaitGroup{}
	wg.Add(1)
	go func() {
		defer wg.Done()

		for _, d := range u.files {
			chFiles <- d
		}

		close(chFiles)
	}()

	var hasError = false

	wg.Add(thread)
	for i := 0; i < thread; i++ {
		go func() {
			defer wg.Done()

			for d := range chFiles {
				u.locker.Lock()
				if hasError {
					return
				}
				u.locker.Unlock()

				dir := filepath.Dir(d.savePath)
				err := os.MkdirAll(dir, os.ModePerm)
				if err != nil {
					u.lock(func() {
						u.item.SetErrorState(fmt.Sprintf("解包小程序文件 %s 时出错，创建目录 %s 失败，%v", *d.rawFilePath, dir, err))
						if !hasError {
							callback(u.item)
						}
						hasError = true
					})
					return
				}

				data := (*d.rawFileData)[d.offset : uint64(d.offset)+uint64(d.size)]

				var ext = filepath.Ext(d.name)
				if ext == ".json" && u.options.EnableJsonBeautify {
					data = PrettyJson(data)
				} else if ext == ".html" && u.options.EnableHtmlBeautify {
					data = PrettyHtml(data)
				} else if ext == ".js" && u.options.EnableJsBeautify {
					data = PrettyJavaScript(data)
				}

				err = os.WriteFile(d.savePath, data, 0600)
				if err != nil {
					u.lock(func() {
						u.item.SetErrorState(fmt.Sprintf("解包小程序文件 %s 时出错，写入文件 %s 失败，%v", *d.rawFilePath, d.savePath, err))
						if !hasError {
							callback(u.item)
						}
						hasError = true
					})
					return
				}

				u.lock(func() {
					u.item.IncreaseProgress(d.name)
					if !hasError {
						callback(u.item)
					}
				})
			}
		}()
	}

	wg.Wait()

	return hasError
}
