// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// installerIcons are the icons that Windows Installer keeps for a product, by its packed code.
func installerIcons(code string) (icons []string) {
	if code == "" {
		return nil
	}
	for _, place := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Classes\Installer\Products\`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Installer\Products\`},
	} {
		if icon := registryText(place.root, place.path+code, "ProductIcon"); icon != "" {
			icons = append(icons, icon)
		}
	}
	return icons
}

// storeFolder is the folder that Windows gave to a package of the Store.
func storeFolder(fullName string) string {
	return registryText(registry.CURRENT_USER, `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppModel\Repository\Packages\`+fullName, "PackageRootFolder")
}

func registryText(root registry.Key, path, name string) string {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	text, _, _ := key.GetStringValue(name)
	return text
}

// mayOpen says whether folder is on a disk of this computer and no link itself.
func mayOpen(folder string) error {
	if safepath.NetworkShare(folder) != "" || !filepath.IsAbs(folder) || !localVolume(filepath.VolumeName(folder)) {
		return errPlace
	}
	info, err := os.Lstat(folder)
	if err != nil {
		return err
	}
	if mayLeaveComputer(info) || !info.IsDir() {
		return errPlace
	}
	return nil
}
