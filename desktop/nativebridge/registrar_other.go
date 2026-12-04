//go:build !windows

package nativebridge

import desktopservice "github.com/AlexGalhardo/stuarty/desktop/service"

func defaultServiceRegistrar() desktopservice.Registrar {
	if reg := desktopservice.SystemRegistrar(); reg != nil {
		return reg
	}
	return &desktopservice.MemoryRegistrar{}
}
