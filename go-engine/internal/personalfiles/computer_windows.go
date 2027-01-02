// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const systemName = "windows"

func accountName() string {
	current, err := user.Current()
	if err != nil {
		return ""
	}
	if current.Name != "" {
		return current.Name
	}
	_, name, found := strings.Cut(current.Username, `\`)
	if !found {
		return current.Username
	}
	return name
}

func describe(c *Computer) {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	c.SystemFolder = drive + `\`
	c.SystemOwn = []string{"$Recycle.Bin", "$WinREAgent", "$Windows.~BT", "$Windows.~WS", "$SysReset", "Boot", "Config.Msi",
		"Documents and Settings", "EFI", "Intel", "AMD", "NVIDIA", "inetpub", "MSOCache", "PerfLogs", "Program Files",
		"Program Files (x86)", "Program Files (Arm)", "ProgramData", "Recovery", "System Volume Information", "Users", "Windows", "Windows.old"}
	c.Shared, _ = windows.KnownFolderPath(windows.FOLDERID_Public, windows.KF_FLAG_DONT_VERIFY)
	roaming, local := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")
	c.Mail = []MailStore{
		{Program: "Thunderbird", Path: filepath.Join(roaming, "Thunderbird", "Profiles"), Step: "thunderbird_export"},
		{Program: "Outlook", Path: filepath.Join(local, "Microsoft", "Outlook"), Step: "outlook_export"},
		{Program: "Windows Mail", Path: filepath.Join(local, "Comms"), Step: "windows_mail_export"},
	}
	for _, name := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if path := os.Getenv(name); filepath.IsAbs(path) {
			c.Clouds = append(c.Clouds, CloudFolder{Service: "OneDrive", Path: filepath.Clean(path)})
		}
	}
	const accounts = `Software\Microsoft\OneDrive\Accounts`
	if key, err := registry.OpenKey(registry.CURRENT_USER, accounts, registry.ENUMERATE_SUB_KEYS); err == nil {
		names, _ := key.ReadSubKeyNames(100)
		_ = key.Close()
		for _, name := range names {
			account, err := registry.OpenKey(registry.CURRENT_USER, accounts+`\`+name, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			if path, _, err := account.GetStringValue("UserFolder"); err == nil && filepath.IsAbs(path) {
				c.Clouds = append(c.Clouds, CloudFolder{Service: "OneDrive", Path: filepath.Clean(path)})
			}
			_ = account.Close()
		}
	}
	c.Clouds = append(c.Clouds, dropboxFolders(filepath.Join(roaming, "Dropbox", "info.json"))...)
	c.Clouds = append(c.Clouds, dropboxFolders(filepath.Join(local, "Dropbox", "info.json"))...)
	c.Clouds = append(c.Clouds, CloudFolder{Service: "iCloud Drive", Path: filepath.Join(c.Home, "iCloudDrive")})
}

func reportedPlace(_ *Computer, id string) string {
	folder := map[string]*windows.KNOWNFOLDERID{"desktop": windows.FOLDERID_Desktop, "documents": windows.FOLDERID_Documents,
		"pictures": windows.FOLDERID_Pictures, "music": windows.FOLDERID_Music, "videos": windows.FOLDERID_Videos, "downloads": windows.FOLDERID_Downloads}[id]
	path, _ := windows.KnownFolderPath(folder, windows.KF_FLAG_DONT_VERIFY)
	return path
}

func listDisks() ([]Disk, error) {
	letters, err := windows.GetLogicalDrives()
	if err != nil {
		return nil, err
	}
	system := strings.ToUpper(os.Getenv("SystemDrive"))
	var disks []Disk
	for i := range 26 {
		if letters&(1<<i) == 0 {
			continue
		}
		letter := string(rune('A'+i)) + ":"
		root, _ := windows.UTF16PtrFromString(letter + `\`)
		disk := Disk{Path: letter + `\`, Name: letter, system: letter == system, ReadableBy: []string{}}
		kind := windows.GetDriveType(root)
		if kind == driveRemote {
			disk.Connection = ConnectionNetwork // it can be away, and a question would wait for it
			disks = append(disks, disk)
			continue
		}
		if kind != driveFixed && kind != driveRemovable {
			continue
		}
		label, name := make([]uint16, 261), make([]uint16, 261)
		var serial, flags uint32
		if windows.GetVolumeInformation(root, &label[0], uint32(len(label)), &serial, nil, &flags, &name[0], uint32(len(name))) != nil {
			continue // a card reader without a card
		}
		if text := windows.UTF16ToString(label); text != "" {
			disk.Name = text
		}
		disk.FileSystem, disk.ReadableBy = fileSystemNamed(windows.UTF16ToString(name))
		var free, total uint64
		if windows.GetDiskFreeSpaceEx(root, &free, &total, nil) == nil {
			disk.FreeBytes, disk.TotalBytes = int64(free), int64(total)
		}
		if serial != 0 {
			disk.ID = fmt.Sprintf("%08X", serial)
		}
		disk.block = clusterSize(root)
		disk.Writable = flags&windows.FILE_READ_ONLY_VOLUME == 0
		bus, number := busOf(letter)
		disk.Connection, disk.physical = windowsConnection(kind, bus, disk.Name), windowsPhysical(bus, number)
		disks = append(disks, disk)
	}
	return disks, nil
}

var diskFreeSpace = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetDiskFreeSpaceW")

func clusterSize(root *uint16) int64 {
	var sectors, bytes, free, total uint32
	if ok, _, _ := diskFreeSpace.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&sectors)), uintptr(unsafe.Pointer(&bytes)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total))); ok == 0 {
		return 0
	}
	return int64(sectors) * int64(bytes)
}

// busOf asks the disk under a drive letter how it is connected and which number it has. This needs no rights.
func busOf(letter string) (bus int, number []byte) {
	name, _ := windows.UTF16PtrFromString(`\\.\` + letter)
	handle, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return noBus, nil
	}
	defer windows.CloseHandle(handle)
	const (
		ioctlStorageQueryProperty   = 0x2D1400
		ioctlStorageGetDeviceNumber = 0x2D1080
	)
	var size uint32
	number = make([]byte, 12)
	if windows.DeviceIoControl(handle, ioctlStorageGetDeviceNumber, nil, 0, &number[0], uint32(len(number)), &size, nil) != nil || size < 8 {
		number = nil // a volume over several disks has no number
	}
	var query [12]byte // StorageDeviceProperty, PropertyStandardQuery
	answer := make([]byte, 1024)
	if windows.DeviceIoControl(handle, ioctlStorageQueryProperty, &query[0], uint32(len(query)), &answer[0], uint32(len(answer)), &size, nil) != nil || size < 32 {
		return noBus, number
	}
	return int(binary.LittleEndian.Uint32(answer[28:])), number
}

// volumeOf gives a value that two paths share when they are on one volume.
func volumeOf(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(safepath.LiteralPath(filepath.Clean(path)))
	if err != nil {
		return "", err
	}
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	if err := windows.GetVolumePathName(name, &buffer[0], uint32(len(buffer))); err != nil {
		return "", err
	}
	return strings.ToLower(windows.UTF16ToString(buffer)), nil
}

// volumeOfInfo gives nothing: another volume below a folder is a reparse point here.
func volumeOfInfo(string, os.FileInfo) string { return "" }

func hasInternetMark(path string) bool {
	stream, err := os.Open(path + ":Zone.Identifier")
	if err != nil {
		return false
	}
	defer stream.Close()
	data, _ := io.ReadAll(io.LimitReader(stream, 4096))
	text := strings.ReplaceAll(string(data), " ", "")
	return strings.Contains(text, "ZoneId=3") || strings.Contains(text, "ZoneId=4")
}

func setInternetMark(path string) error {
	return os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600)
}

func withoutMemory(*os.File) {}

// tellsPastMemory says that Windows itself reads the file system of folder. One that another
// program provides can answer from a memory of its own.
func tellsPastMemory(folder string) bool {
	name, err := windows.UTF16PtrFromString(safepath.LiteralPath(filepath.Clean(folder)))
	if err != nil {
		return false
	}
	handle, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	system := make([]uint16, 261)
	if windows.GetVolumeInformationByHandle(handle, nil, 0, nil, nil, nil, &system[0], uint32(len(system))) != nil {
		return false
	}
	switch strings.ToUpper(windows.UTF16ToString(system)) {
	case "NTFS", "REFS", "EXFAT", "FAT32", "FAT":
		return true
	}
	return false
}

func openPastMemory(path string) (io.ReadCloser, bool, error) {
	name, err := windows.UTF16PtrFromString(safepath.LiteralPath(filepath.Clean(path)))
	if err != nil {
		return nil, false, err
	}
	const share = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_NO_BUFFERING|windows.FILE_FLAG_SEQUENTIAL_SCAN|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		if file, failed := os.Open(path); failed == nil {
			return file, false, nil
		}
		return nil, false, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return newAlignedReader(handleReader(handle)), tellsPastMemory(filepath.Dir(path)), nil
}

type handleReader windows.Handle

func (h handleReader) Read(into []byte) (int, error) {
	var n uint32
	err := windows.ReadFile(windows.Handle(h), into, &n, nil)
	if err == nil && n == 0 || errors.Is(err, windows.ERROR_HANDLE_EOF) {
		return 0, io.EOF
	}
	return int(n), err
}

func (h handleReader) Close() error { return windows.CloseHandle(windows.Handle(h)) }

func usedByAnother(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func noRoom(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}

func tooLarge(err error) bool { return errors.Is(err, syscall.Errno(223)) } // ERROR_FILE_TOO_LARGE

func otherVolume(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }

func noHardLinks(error) bool { return false }

func hiddenByAttribute(entry os.DirEntry) bool {
	info, err := entry.Info()
	if err != nil {
		return false
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&windows.FILE_ATTRIBUTE_HIDDEN != 0
}

func nameTooLong(err error) bool {
	return errors.Is(err, windows.ERROR_FILENAME_EXCED_RANGE) || errors.Is(err, windows.ERROR_BUFFER_OVERFLOW)
}
