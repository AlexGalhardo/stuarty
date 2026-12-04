//go:build windows

package nativebridge

import (
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ofnAllowMultiSelect = 0x00000200
	ofnPathMustExist    = 0x00000800
	ofnFileMustExist    = 0x00001000
	ofnNoChangeDir      = 0x00000008
	ofnExplorer         = 0x00080000
	fileBufferUTF16Len  = 32768
)

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        unsafe.Pointer
	dwReserved        uint32
	flagsEx           uint32
}

var (
	comdlg32        = windows.NewLazySystemDLL("comdlg32.dll")
	getOpenFileName = comdlg32.NewProc("GetOpenFileNameW")
)

func pickFilesOS(title, filter string, multi bool) ([]string, error) {
	fileBuf := make([]uint16, fileBufferUTF16Len)
	filterUTF16 := buildFilterUTF16(filter)
	titleUTF16, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return nil, err
	}

	flags := uint32(ofnPathMustExist | ofnFileMustExist | ofnNoChangeDir | ofnExplorer)
	if multi {
		flags |= ofnAllowMultiSelect
	}

	ofn := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		lpstrFilter: &filterUTF16[0],
		lpstrFile:   &fileBuf[0],
		nMaxFile:    fileBufferUTF16Len,
		lpstrTitle:  titleUTF16,
		flags:       flags,
	}

	ret, _, _ := getOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return []string{}, nil
	}

	return parseMultiSelectUTF16(fileBuf), nil
}

func buildFilterUTF16(filter string) []uint16 {
	spec := strings.TrimSpace(filter)
	if spec == "" {
		spec = "*.*"
	}
	raw := "Files (" + spec + ")\x00" + spec + "\x00All files (*.*)\x00*.*\x00\x00"
	return utf16.Encode([]rune(raw))
}

func parseMultiSelectUTF16(buf []uint16) []string {
	var parts []string
	start := 0
	for i, ch := range buf {
		if ch != 0 {
			continue
		}
		if i == start {
			break
		}
		parts = append(parts, string(utf16.Decode(buf[start:i])))
		start = i + 1
	}
	if len(parts) <= 1 {
		return parts
	}
	dir := parts[0]
	paths := make([]string, 0, len(parts)-1)
	for _, name := range parts[1:] {
		paths = append(paths, filepath.Join(dir, name))
	}
	return paths
}
