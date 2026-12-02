// This diagnostic observes ffi's normal initialization without loading another DLL.
package main

import (
	"crypto/sha256"
	"fmt"
	"os"

	"github.com/jupiterrider/ffi"
	"golang.org/x/sys/windows"
)

func main() {
	name, err := windows.UTF16PtrFromString("libffi-8.dll")
	if err != nil {
		panic(err)
	}

	var module windows.Handle
	if err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, name, &module); err != nil {
		panic(fmt.Errorf("find already-loaded libffi: %w", err))
	}

	buffer := make([]uint16, 32768)
	n, err := windows.GetModuleFileName(module, &buffer[0], uint32(len(buffer)))
	if err != nil {
		panic(err)
	}
	path := windows.UTF16ToString(buffer[:n])
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	fmt.Printf("Loaded libffi path: %s\nSHA256: %x\nlibffi version: %s\n", path, sha256.Sum256(data), ffi.GetVersion())
}
