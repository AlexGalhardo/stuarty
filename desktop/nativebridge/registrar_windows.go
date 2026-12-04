//go:build windows

package nativebridge

import (
	"os"
	"path/filepath"

	desktopservice "github.com/AlexGalhardo/stuarty/desktop/service"
)

func defaultServiceRegistrar() desktopservice.Registrar {
	exe, err := os.Executable()
	if err != nil {
		return &desktopservice.MemoryRegistrar{}
	}
	target := filepath.Join(filepath.Dir(exe), "stuarty-desktop.exe")
	if _, statErr := os.Stat(target); statErr != nil {
		target = exe
	}
	return desktopservice.NewRegistryRegistrar(
		desktopservice.RunSubKey,
		desktopservice.RunValueName,
		target,
	)
}
