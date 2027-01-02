// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

const (
	validationExtractionMaxEntries = 100_000
	validationExtractionMaxBytes   = uint64(100 * 1024 * 1024)
)

type validationExtractionMember struct {
	file        *zip.File
	destination string
	directory   bool
}

type validationExtractionRemovalMember struct {
	path      string
	directory bool
}

// ExtractBundle extracts a zip bundle to a directory in the unpack folder and returns the
// path to manifest.jsonc within the extracted directory. The caller is
// responsible for cleaning up the returned directory.
func ExtractBundle(zipPath string) (string, error) {
	extractDir, err := makeUnpacked(UnpackedPrefix)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoUnpackFolder, err)
	}
	// A restore refuses a config set behind a link, and the temporary folder can lie behind one.
	if place, err := safepath.PlaceOf(extractDir); err == nil {
		extractDir = place
	}

	if err := extractZipToDir(zipPath, extractDir); err != nil {
		os.RemoveAll(extractDir)
		return "", fmt.Errorf("failed to extract zip %s: %w", zipPath, err)
	}

	manifestPath := filepath.Join(extractDir, "manifest.jsonc")
	if _, err := os.Stat(manifestPath); err != nil {
		os.RemoveAll(extractDir)
		return "", fmt.Errorf("zip does not contain manifest.jsonc")
	}

	return manifestPath, nil
}

// ExtractBundleWithValidation extracts a bundle beneath validation-owned state
// and authorizes the input and every created member at its immediate I/O
// boundary. The ordinary ExtractBundle path remains unchanged.
func ExtractBundleWithValidation(zipPath string, context *validationmode.Context) (string, error) {
	if context == nil {
		return ExtractBundle(zipPath)
	}
	zipPath = filepath.Clean(zipPath)
	if err := context.ValidateSandboxPath(zipPath); err != nil {
		return "", fmt.Errorf("authorize validation bundle input: %w", err)
	}
	extractDir, err := createValidationExtractionRoot(context)
	if err != nil {
		return "", err
	}
	cleanup := func() { _ = RemoveExtractedBundleWithValidation(extractDir, context) }
	if err := extractZipToDirWithValidation(zipPath, extractDir, context); err != nil {
		cleanup()
		return "", fmt.Errorf("failed to extract validation bundle: %w", err)
	}
	manifestPath, err := validationmode.ResolvePortablePath(extractDir, "manifest.jsonc")
	if err != nil {
		cleanup()
		return "", fmt.Errorf("resolve extracted manifest: %w", err)
	}
	if err := context.ValidateSandboxPath(manifestPath); err != nil {
		cleanup()
		return "", fmt.Errorf("authorize extracted manifest: %w", err)
	}
	if _, err := os.Stat(manifestPath); err != nil {
		cleanup()
		return "", fmt.Errorf("zip does not contain manifest.jsonc")
	}
	return manifestPath, nil
}

func createValidationExtractionRoot(context *validationmode.Context) (string, error) {
	parent := filepath.Join(context.Root(), "state", "extractions")
	if err := context.ValidateSandboxPath(parent); err != nil {
		return "", fmt.Errorf("authorize extraction parent: %w", err)
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", fmt.Errorf("create extraction parent: %w", err)
	}
	for attempt := 0; attempt < 8; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return "", fmt.Errorf("generate extraction identity: %w", err)
		}
		candidate := filepath.Join(parent, "bundle-"+hex.EncodeToString(random[:]))
		if err := context.ValidateSandboxPath(candidate); err != nil {
			return "", fmt.Errorf("authorize extraction root: %w", err)
		}
		if err := os.Mkdir(candidate, 0o700); err == nil {
			return candidate, nil
		} else if !os.IsExist(err) {
			return "", fmt.Errorf("create extraction root: %w", err)
		}
	}
	return "", fmt.Errorf("create extraction root: identity collision budget exhausted")
}

func extractZipToDirWithValidation(zipPath, destDir string, context *validationmode.Context) error {
	if err := context.ValidateSandboxPath(zipPath); err != nil {
		return err
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := validateValidationExtractionBudget(r.File); err != nil {
		return err
	}
	plan, err := planValidationExtraction(r.File, destDir, context)
	if err != nil {
		return err
	}

	var extractedBytes uint64
	for _, member := range plan {
		if err := context.ValidateSandboxPath(member.destination); err != nil {
			return err
		}
		if member.directory {
			if err := os.MkdirAll(member.destination, 0o755); err != nil {
				return err
			}
			continue
		}
		parent := filepath.Dir(member.destination)
		if err := context.ValidateSandboxPath(parent); err != nil {
			return err
		}
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
		if err := context.ValidateSandboxPath(member.destination); err != nil {
			return err
		}
		written, err := extractValidationZipFile(member.file, member.destination, validationExtractionMaxBytes-extractedBytes)
		if err != nil {
			return err
		}
		extractedBytes += written
	}
	return nil
}

// planValidationExtraction authorizes and de-duplicates the entire central
// directory before the first archive member is created. Identity comparison is
// deliberately Windows-like on every platform because validation bundles are
// portable evidence and must not become ambiguous when consumed on Windows.
func planValidationExtraction(files []*zip.File, destDir string, context *validationmode.Context) ([]validationExtractionMember, error) {
	type plannedIdentity struct {
		directory bool
		name      string
	}
	identities := make(map[string]plannedIdentity, len(files))
	plan := make([]validationExtractionMember, 0, len(files))
	for _, file := range files {
		if file == nil {
			return nil, fmt.Errorf("invalid nil entry in zip")
		}
		info := file.FileInfo()
		if info.Mode()&os.ModeType != 0 && !info.IsDir() {
			return nil, fmt.Errorf("unsupported special entry in zip")
		}
		portable := strings.TrimSuffix(strings.ReplaceAll(file.Name, `\`, "/"), "/")
		if portable == "" {
			return nil, fmt.Errorf("illegal empty path in zip")
		}
		destination, err := validationmode.ResolvePortablePath(destDir, portable)
		if err != nil {
			return nil, fmt.Errorf("illegal file path in zip: %w", err)
		}
		if err := context.ValidateSandboxPath(destination); err != nil {
			return nil, err
		}

		identity := strings.ToLower(strings.ReplaceAll(portable, `\`, "/"))
		if previous, exists := identities[identity]; exists {
			return nil, fmt.Errorf("ambiguous zip destination %q conflicts with %q", file.Name, previous.name)
		}
		for slash := strings.IndexByte(identity, '/'); slash >= 0; {
			ancestor := identity[:slash]
			if previous, exists := identities[ancestor]; exists && !previous.directory {
				return nil, fmt.Errorf("zip destination %q is beneath file %q", file.Name, previous.name)
			}
			next := strings.IndexByte(identity[slash+1:], '/')
			if next < 0 {
				break
			}
			slash += next + 1
		}
		if !info.IsDir() {
			prefix := identity + "/"
			for existing, previous := range identities {
				if strings.HasPrefix(existing, prefix) {
					return nil, fmt.Errorf("zip file %q conflicts with child %q", file.Name, previous.name)
				}
			}
		}
		identities[identity] = plannedIdentity{directory: info.IsDir(), name: file.Name}
		plan = append(plan, validationExtractionMember{file: file, destination: destination, directory: info.IsDir()})
	}
	return plan, nil
}

func validateValidationExtractionBudget(files []*zip.File) error {
	if len(files) > validationExtractionMaxEntries {
		return fmt.Errorf("%w: validation bundle has too many entries", validationmode.ErrGuardBudget)
	}
	var total uint64
	for _, file := range files {
		if file == nil || file.FileInfo().IsDir() {
			continue
		}
		if file.UncompressedSize64 > validationExtractionMaxBytes-total {
			return fmt.Errorf("%w: validation bundle exceeds expanded byte limit", validationmode.ErrGuardBudget)
		}
		total += file.UncompressedSize64
	}
	return nil
}

func extractValidationZipFile(file *zip.File, destination string, remaining uint64) (uint64, error) {
	reader, err := file.Open()
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	out, err := os.Create(destination)
	if err != nil {
		return 0, err
	}
	written, copyErr := copyValidationArchiveMember(out, reader, remaining)
	closeErr := out.Close()
	if copyErr != nil {
		return written, copyErr
	}
	return written, closeErr
}

func copyValidationArchiveMember(destination io.Writer, source io.Reader, remaining uint64) (uint64, error) {
	written, err := io.Copy(destination, io.LimitReader(source, int64(remaining)+1))
	if err != nil {
		return uint64(written), err
	}
	if uint64(written) > remaining {
		return uint64(written), fmt.Errorf("%w: validation bundle exceeds expanded byte limit", validationmode.ErrGuardBudget)
	}
	return uint64(written), nil
}

// RemoveExtractedBundleWithValidation removes only an owned extraction root.
func RemoveExtractedBundleWithValidation(extractDir string, context *validationmode.Context) error {
	if context == nil {
		return os.RemoveAll(extractDir)
	}
	extractDir = filepath.Clean(extractDir)
	parent := filepath.Clean(filepath.Join(context.Root(), "state", "extractions"))
	relative, err := filepath.Rel(parent, extractDir)
	if err != nil || relative == "." || relative == "" || filepath.IsAbs(relative) ||
		strings.ContainsRune(relative, os.PathSeparator) || !isValidationExtractionName(relative) {
		return fmt.Errorf("refuse removal outside validation extraction roots")
	}
	if err := context.ValidateSandboxPath(extractDir); err != nil {
		return err
	}
	paths, err := planValidationExtractionRemoval(extractDir, context)
	if err != nil {
		return err
	}
	return removeValidationExtractionPlan(paths, context)
}

func removeValidationExtractionPlan(plan []validationExtractionRemovalMember, context *validationmode.Context) error {
	for _, member := range plan {
		if err := context.ValidateSandboxPath(member.path); err != nil {
			return err
		}
		info, err := os.Lstat(member.path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if safepath.IsLinkOrReparse(info) {
			return fmt.Errorf("refuse linked extraction member %q", member.path)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("refuse special extraction member %q", member.path)
		}
		if info.IsDir() != member.directory {
			return fmt.Errorf("refuse extraction member type change %q", member.path)
		}
		if err := os.Remove(member.path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func isValidationExtractionName(name string) bool {
	if len(name) != len("bundle-")+32 || !strings.HasPrefix(name, "bundle-") {
		return false
	}
	for _, character := range name[len("bundle-"):] {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}

// planValidationExtractionRemoval validates the complete tree before returning
// a post-order removal plan. Cleanup never begins while an unsafe member could
// still be hiding later in the tree.
func planValidationExtractionRemoval(root string, context *validationmode.Context) ([]validationExtractionRemovalMember, error) {
	var paths []validationExtractionRemovalMember
	var visit func(string) error
	visit = func(path string) error {
		if err := context.ValidateSandboxPath(path); err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if safepath.IsLinkOrReparse(info) {
			return fmt.Errorf("refuse linked extraction member %q", path)
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("refuse special extraction member %q", path)
		}
		if info.IsDir() {
			entries, err := os.ReadDir(path)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				child, err := validationmode.ResolvePortablePath(path, entry.Name())
				if err != nil {
					return err
				}
				if err := visit(child); err != nil {
					return err
				}
			}
		}
		paths = append(paths, validationExtractionRemovalMember{path: path, directory: info.IsDir()})
		return nil
	}
	if err := visit(root); err != nil {
		return nil, err
	}
	return paths, nil
}

// IsBundle checks whether the given path names a capture bundle (.endstate, or
// the legacy .zip). Delegates to manifest.IsBundlePath so the engine has
// exactly one definition of the bundle extension set.
func IsBundle(path string) bool {
	return manifest.IsBundlePath(path)
}

// extractZipToDir extracts all entries from a zip file into destDir, except the looks: only a
// screen needs them, and a damaged one must not stop the others.
//
// It stays within manifest.BundleLimits and leaves a reserve on the disk. A manifest over its
// limits is refused before anything is written.
func extractZipToDir(zipPath, destDir string) error {
	r, err := manifest.OpenBundle(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	// What else is wrong with the manifest is for the command that reads the extracted one.
	if _, err := r.LoadManifest(); errors.Is(err, manifest.ErrBundleDamaged) {
		return err
	}

	if err := checkNames(runtime.GOOS, r.File, destDir); err != nil {
		return err
	}

	left := manifest.BundleLimits.Bytes
	space := &spaceWriter{folder: destDir}
	size := uint64(r.Objects) * objectSize // OpenBundle has limited both
	for _, f := range r.File {
		if !IsLookEntry(f.Name) {
			size += f.UncompressedSize64
		}
	}
	err = space.check(size)
	for _, f := range r.File {
		if err != nil {
			break
		}
		if !IsLookEntry(f.Name) {
			err = extractEntry(f, destDir, &left, space)
		}
	}
	if isDiskFull(err) {
		return fmt.Errorf("%w: %w", ErrNoSpace, err)
	}
	if err != nil {
		return err
	}
	return r.CheckExtracted(destDir)
}

func extractEntry(f *zip.File, destDir string, left *uint64, space *spaceWriter) error {
	name, err := manifest.BundleEntryPath(f.Name)
	if err != nil {
		return err
	}
	destPath := filepath.Join(destDir, name)

	// Security: prevent zip slip by ensuring the resolved path stays within destDir.
	if !strings.HasPrefix(filepath.Clean(destPath)+string(os.PathSeparator), filepath.Clean(destDir)+string(os.PathSeparator)) {
		return fmt.Errorf("illegal file path in zip: %s", f.Name)
	}
	if f.FileInfo().IsDir() {
		return space.makeFolders(destPath, 0755)
	}
	if err := space.makeFolders(filepath.Dir(destPath), 0755); err != nil {
		return err
	}
	if err := space.use(objectSize); err != nil {
		return err
	}
	return extractZipFile(f, destPath, left, space)
}

// extractZipFile extracts a single zip file entry to destPath and takes its size from left.
func extractZipFile(f *zip.File, destPath string, left *uint64, space *spaceWriter) error {
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()

	space.out = out
	if err := manifest.CopyBundleEntry(space, f, left); err != nil {
		return err
	}

	return out.Close()
}

// NameError is the error of a save with a name that cannot be stored where the save is unpacked. Another
// computer can store it: file systems count characters or bytes, and Windows has names of its own.
type NameError struct{ Name, Reason string }

const (
	NameTooLong      = "name_too_long"
	NameNotOnWindows = "name_not_on_windows"
)

func (e *NameError) Error() string {
	why := "its name is too long"
	if e.Reason == NameNotOnWindows {
		why = "Windows does not allow its name"
	}
	return fmt.Sprintf("This computer cannot store a file of this save, because %s: %q.", why, e.Name)
}

// everyNameFits is a number of bytes that every file system in use has room for.
const everyNameFits = 140

// checkNames looks for a name that folder cannot hold, before anything is written. It asks the file
// system about a long one, because its rule depends on more than the operating system. On Windows a name
// can also stand for a device or for a part of another file, and to write there is no error.
func checkNames(goos string, files []*zip.File, folder string) error {
	for _, f := range files {
		if goos != "windows" && len(f.Name) <= everyNameFits || IsLookEntry(f.Name) {
			continue
		}
		entry, err := manifest.BundleEntryPath(f.Name)
		if err != nil {
			return err
		}
		if goos == "windows" {
			for _, name := range strings.Split(filepath.ToSlash(entry), "/") {
				if !IsWindowsName(name) {
					return &NameError{Name: name, Reason: NameNotOnWindows}
				}
			}
		}
		for _, name := range append(strings.Split(entry, string(os.PathSeparator)), entry) { // the whole path has a limit too
			if len(name) <= everyNameFits {
				continue
			}
			if _, err := os.Lstat(filepath.Join(folder, name)); errors.Is(err, syscall.ENAMETOOLONG) {
				return &NameError{Name: name, Reason: NameTooLong}
			}
		}
	}
	return nil
}

// IsWindowsName says that a file of Windows can have name. IsLocal knows the devices of this Windows, and
// elsewhere it knows none.
func IsWindowsName(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, `<>:"|?*`) &&
		!strings.ContainsFunc(name, func(r rune) bool { return r < ' ' })
}

// ErrNoUnpackFolder is the error when nothing can be written in the unpack folder.
var ErrNoUnpackFolder = errors.New("the folder for the files of a save cannot be made")

// ErrNoSpace is the error of a save that does not fit on the disk where it is unpacked.
var ErrNoSpace = errors.New("there is not enough free space to unpack the save")

const (
	spaceReserve = 100 << 20 // stays free, because a system with a full disk stops working
	spaceStep    = 64 << 20  // is used between two looks at the free space
	objectSize   = 4 << 10   // is what a file or a folder needs on the disk beside its content
)

// spaceWriter writes the files of an extraction and stops before the disk is full, also when
// another program fills it.
type spaceWriter struct {
	folder string
	out    io.Writer
	left   uint64 // can be written before the next look
	// A file system can tell of a write only much later. So what the first look found, less what was
	// written since, is a limit too.
	first, written uint64
	looked         bool
}

func (s *spaceWriter) Write(data []byte) (int, error) {
	if err := s.use(uint64(len(data))); err != nil {
		return 0, err
	}
	return s.out.Write(data)
}

// use counts size bytes that are about to be written. It looks at the disk after each step, and more
// often when less than a step is left above the reserve, which is a tenth of a small disk. Without an
// answer of the system it lets the writer go on.
func (s *spaceWriter) use(size uint64) error {
	if size <= s.left {
		s.left -= size
	} else if err := s.check(size); err != nil {
		return err
	}
	s.written += size
	return nil
}

// makeFolders is os.MkdirAll that counts the folders that it makes.
func (s *spaceWriter) makeFolders(path string, mode os.FileMode) error {
	made := uint64(0)
	for at := path; at != filepath.Dir(at); at = filepath.Dir(at) {
		if _, err := os.Lstat(at); err == nil {
			break
		}
		made++
	}
	if made > 0 {
		if err := s.use(made * objectSize); err != nil {
			return err
		}
	}
	return os.MkdirAll(path, mode)
}

// check looks at the disk and gives ErrNoSpace when size more bytes would use the reserve.
func (s *spaceWriter) check(size uint64) error {
	s.left = 0        // after an error the next file looks again
	place := s.folder // which can be new, so its disk is the one of the nearest folder that is there
	for {
		if _, err := os.Stat(place); err == nil || place == filepath.Dir(place) {
			break
		}
		place = filepath.Dir(place)
	}
	free, total, err := freeSpaceFn(place)
	if err != nil || total == 0 {
		s.left = spaceStep
		return nil
	}
	if !s.looked {
		s.first, s.looked = free+s.written, true
	}
	free = min(free, s.first-min(s.first, s.written))
	needed := size + min(total/10, spaceReserve)
	if free < needed {
		return fmt.Errorf("%w: %d bytes are free, and %d are needed with the reserve", ErrNoSpace, free, needed)
	}
	s.left = min(free-needed, spaceStep)
	return nil
}

// FreeSpace gives the bytes that this user can still write in folder.
func FreeSpace(folder string) (uint64, error) {
	free, _, err := freeSpace(folder)
	return free, err
}

// Space keeps the reserve of a disk free for all files and folders that are copied to it together.
type Space struct{ disk spaceWriter }

// KeepSpace gives the Space for the disk of folder.
func KeepSpace(folder string) *Space { return &Space{spaceWriter{folder: folder}} }

// MakeFolders is os.MkdirAll, but it gives ErrNoSpace when the folders do not fit.
func (s *Space) MakeFolders(path string, mode os.FileMode) error {
	return s.disk.makeFolders(path, mode)
}

// Replace lets write put the content of file at path, in the place of what is there. The reader that write
// gets gives ErrNoSpace before the copy fills the disk. After an error write leaves nothing of the copy.
func (s *Space) Replace(path string, file io.Reader, write func(io.Reader) error) error {
	before, freed := s.disk.written, uint64(0)
	if old, err := os.Lstat(path); err == nil && old.Mode().IsRegular() {
		freed = uint64(old.Size()) + objectSize
	}
	if err := write(&spaceReader{&s.disk, file, objectSize}); err != nil {
		s.disk.written = before
		return err
	}
	fromWritten := min(s.disk.written, freed)
	s.disk.written -= fromWritten
	s.disk.first += freed - fromWritten
	return nil
}

type spaceReader struct {
	space *spaceWriter
	in    io.Reader
	own   uint64 // what the file needs beside its content, until it is counted
}

func (r *spaceReader) Read(data []byte) (int, error) {
	n, err := r.in.Read(data)
	if full := r.space.use(uint64(n) + r.own); full != nil {
		return 0, full
	}
	r.own = 0
	return n, err
}

// freeSpaceFn is a seam for tests.
var freeSpaceFn = freeSpace
