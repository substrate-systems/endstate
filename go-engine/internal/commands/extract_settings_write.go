// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/bundle"
	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// refuseExtractTarget refuses a folder with content, one in the save, and a place where a program reads
// its settings: an unexpected file there can change what the program does.
func refuseExtractTarget(out, save, goos string, targets []string) *envelope.Error {
	refuse := func(code envelope.ErrorCode, message, advice string) *envelope.Error {
		return envelope.NewError(code, message).WithDetail(map[string]string{"path": out}).WithRemediation(advice)
	}
	const another = "Name a new folder of your own with --out."
	info, err := os.Lstat(out)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if parent, err := os.Stat(filepath.Dir(out)); err != nil || !parent.IsDir() {
			return refuse(envelope.ErrManifestValidationError, "The folder in which --out names a new one does not exist.", "Make that folder first, or name a new folder in one that exists.")
		}
	case err != nil:
		return refuse(envelope.ErrPermissionDenied, "Endstate could not look at the folder of --out: "+err.Error(), another)
	case !info.IsDir():
		return refuse(envelope.ErrSaveOutputExists, "--out names a file or a link. It was not changed.", another)
	default:
		content, err := os.ReadDir(out)
		if err != nil {
			return refuse(envelope.ErrPermissionDenied, "Endstate could not look into the folder of --out: "+err.Error(), another)
		}
		if len(content) > 0 {
			return refuse(envelope.ErrSaveOutputExists, "The folder of --out is not empty. It was not changed.", another)
		}
	}
	where := func(at string) string {
		rest := ""
		for folder := filepath.Clean(at); ; folder = filepath.Dir(folder) { // links count by the place that they lead to
			if place, err := safepath.PlaceOf(folder); err == nil {
				at = filepath.Join(place, rest)
				break
			}
			if folder == filepath.Dir(folder) {
				break
			}
			rest = filepath.Join(filepath.Base(folder), rest)
		}
		at = filepath.ToSlash(at)
		if goos != modules.PlatformLinux || runtime.GOOS != modules.PlatformLinux {
			at = strings.ToLower(at)
		}
		return strings.TrimSuffix(at, "/")
	}
	to := where(out)
	if save != "" && within(where(save), to) {
		return refuse(envelope.ErrManifestValidationError, "The folder of --out is in the save.", another)
	}
	settings := refuse(envelope.ErrManifestValidationError, "Programs read their settings in the folder of --out, or below it. Nothing was written.", another)
	temporary := where(os.TempDir())
	reads := func(folder string) bool { // Windows has its folder for temporary files among the settings
		return within(folder, to) && !(within(folder, temporary) && within(temporary, to))
	}
	folders := []string{os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.Getenv("PROGRAMDATA"), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("XDG_DATA_HOME"), os.Getenv("SystemRoot")}
	if runtime.GOOS != modules.PlatformWindows {
		folders = append(folders, "/etc")
	}
	for _, folder := range folders {
		if folder != "" && reads(where(folder)) {
			return settings
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	home = where(home)
	below, inHome := strings.CutPrefix(to, home+"/")
	if first, _, _ := strings.Cut(below, "/"); inHome && (strings.HasPrefix(first, ".") || strings.EqualFold(first, "AppData") || strings.EqualFold(first, "Library")) && reads(home+"/"+first) {
		return settings
	}
	for _, target := range targets {
		place := modules.TargetPlace(target)
		if rest, ok := strings.CutPrefix(place, "~/"); ok {
			place = where(filepath.Join(home, filepath.FromSlash(rest)))
			if within(place, to) || path.Dir(place) == to && to != home {
				return settings
			}
		}
	}
	return nil
}

// safeFolderName makes of the name of a program one that every system can store.
func safeFolderName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == unicode.ReplacementChar || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	if runes := []rune(name); len(runes) > 60 { // at most 240 bytes
		name = string(runes[:60])
	}
	name = strings.TrimRight(strings.TrimLeft(name, " ."), " .")
	if name == "" {
		return "Program"
	}
	if !bundle.StorableOnWindows(name) { // the name of a device
		name = "_" + name
	}
	return name
}

// nameClaims gives each name once, also on a disk that does not tell letter case apart, and no file the
// name of a folder.
type nameClaims struct {
	files, folders map[string]bool
	numbers        map[string]int // the last one that first gave to a name
}

func newNameClaims() *nameClaims {
	return &nameClaims{map[string]bool{}, map[string]bool{}, map[string]int{}}
}

func (c *nameClaims) take(name string) bool {
	name = strings.ToLower(name)
	if c.files[name] || c.folders[name] {
		return false
	}
	for at := path.Dir(name); at != "."; at = path.Dir(at) {
		if c.files[at] {
			return false
		}
	}
	c.files[name] = true
	for at := path.Dir(name); at != "."; at = path.Dir(at) {
		c.folders[at] = true
	}
	return true
}

// first gives the first name that is free, and after them the last one with a number.
func (c *nameClaims) first(names ...string) string {
	for _, name := range names {
		if c.take(name) {
			return name
		}
	}
	last := names[len(names)-1]
	ending := path.Ext(path.Base(last))
	for i := max(2, c.numbers[last]+1); ; i++ {
		c.numbers[last] = i
		if name := strings.TrimSuffix(last, ending) + " (" + strconv.Itoa(i) + ")" + ending; c.take(name) {
			return name
		}
	}
}

// startsByItself has the endings of files that a system runs, or takes into its settings, when somebody
// opens them with a double click. They get extractTextEnding, so that an editor opens them instead.
var startsByItself = endingsOf(`
	.reg .inf .bat .cmd .com .exe .scr .pif .msi .msp .msc .cpl .ps1 .psm1 .vbs .vbe .js .jse .ws .wsf .wsh .sct .hta .chm
	.scf .lnk .url .website .appref-ms .application .settingcontent-ms .library-ms .search-ms .gadget .xll
	.theme .themepack .deskthemepack .ahk .au3 .a3x .py .pyw .pyz .pl .rb .php .lua .jar .jnlp
	.sh .bash .zsh .fish .ksh .csh .command .tool .workflow .scpt .applescript .pkg .mpkg .dmg .mobileconfig .terminal
	.desktop .run .appimage .deb .rpm .flatpakref .flatpakrepo .snap .webloc .rdp .vsix .crx .xpi .oxt
	.cer .crt .p7b .pfx .p12`)

const extractTextEnding = ".txt"

func endingsOf(list string) map[string]bool {
	endings := map[string]bool{}
	for _, ending := range strings.Fields(list) {
		endings[ending] = true
	}
	return endings
}

// openable gives name as an editor opens it: with extractTextEnding when a double click would start the file.
// Windows leaves out points and spaces at the end of a name, and then the ending before them counts.
func openable(name string) string {
	if startsByItself[strings.ToLower(path.Ext(strings.TrimRight(name, ". ")))] {
		return name + extractTextEnding
	}
	return name
}

// nameFiles gives each file of p its name in the folder and its line in the guide.
func (d *extractDecision) nameFiles(p *extractProgram) {
	taken := newNameClaims()
	for i := range p.files {
		file := &p.files[i]
		_, folder, _ := d.ownerOf(file.name)
		inSave := strings.TrimPrefix(strings.TrimPrefix(file.name, folder), "/")
		name := inSave
		place, below, known := d.placeOf(file.name)
		old := ""
		if known {
			old = oldPlace(place.target, d.sourceOS)
			name = path.Base(place.root)
			if base := path.Base(strings.ReplaceAll(place.target, `\`, "/")); !place.registry && !strings.ContainsAny(base, "%$*?~") && base != "." && base != ".." && base != "/" {
				name = base
			}
			name = path.Join(name, below)
		}
		text := func(name string) string {
			if name = openable(name); place.registry && !strings.HasSuffix(name, extractTextEnding) {
				name += extractTextEnding
			}
			return name
		}
		file.to = taken.first(text(name), text(inSave))
		before, original := "", name
		if file.to != text(name) {
			original = inSave
		}
		if text(original) != original {
			before = path.Base(original)
		}
		switch {
		case known && below != "" && file.to == name && before == "":
			top := strings.TrimSuffix(name, "/"+below)
			file.row = extractRow{name: top + "/", place: old}
		default:
			if below != "" {
				old = oldPlace(place.target+"/"+below, d.sourceOS)
			}
			file.row = extractRow{name: file.to, before: before, place: old, kind: fileKind(file.name, place.registry)}
			if known && below != "" && !place.registry && file.to == openable(name) { // one line for each kind of script
				file.alone = file.row
				file.row = extractRow{name: strings.TrimSuffix(name, below), place: oldPlace(place.target, d.sourceOS), kind: file.row.kind, ended: path.Ext(name)}
			}
		}
	}
	if len(p.values) > 0 {
		name := taken.first(extractValuesName)
		content := valuesText(p.name, p.values)
		p.files = append(p.files, extractFile{
			extractSource: extractSource{name: name, open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(content)), nil }},
			to:            name, row: extractRow{name: name}, values: p.values,
		})
	}
}

// valuesText writes single settings for a person.
func valuesText(program string, values []extractValue) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Settings of %s on the old computer that are in no file of their own\n", oneLine(program))
	for _, value := range values {
		fmt.Fprintf(&out, "\nName:  %s\nValue: %s\n", oneLine(value.name), strings.ReplaceAll(escaped(strings.ReplaceAll(value.value, "\r\n", "\n")), "\n", "\n       "))
		if value.kind != "" {
			fmt.Fprintf(&out, "Type:  %s\n", oneLine(value.kind))
		}
		if value.place != "" {
			fmt.Fprintf(&out, "Place: %s in the registry of Windows\n", oneLine(value.place))
		}
		fmt.Fprintf(&out, "Why it is here: %s\n", oneLine(value.message))
	}
	return out.String()
}

// oneLine keeps a text of the save from looking like a line of Endstate.
func oneLine(text string) string { return strings.ReplaceAll(escaped(text), "\n", `\n`) }

// escaped writes each character that an editor or a terminal does not show as one, such as an escape code or a
// second kind of line break, in the form \u2028. Line feeds and tabs stay.
func escaped(text string) string {
	var out strings.Builder
	for _, character := range text {
		switch {
		case character == '\n' || character == '\t' || character == '\u200c' || character == '\u200d': // the last two join letters and emoji
			out.WriteRune(character)
		case unicode.IsControl(character) || unicode.In(character, unicode.Zl, unicode.Zp, unicode.Cf):
			out.WriteString(strings.Trim(strconv.QuoteRuneToASCII(character), "'"))
		default:
			out.WriteRune(character)
		}
	}
	return out.String()
}

// The errors of a single file, which leave out only that file.
var (
	errExtractRead = errors.New("the file could not be read")
	errExtractName = errors.New("the disk cannot store this name")
)

// fileReader marks an error of the save, so that it does not count as one of the disk.
type fileReader struct {
	in  io.Reader
	run *lockedsave.Run
	err error
}

func (r *fileReader) Read(data []byte) (int, error) {
	if r.run.Stopped() {
		return 0, lockedsave.ErrStopped
	}
	n, err := r.in.Read(data)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

// firstBytes keeps what is written to it up to a limit.
type firstBytes struct {
	bytes.Buffer
	over bool
}

func (f *firstBytes) Write(data []byte) (int, error) {
	if f.over = f.over || f.Len()+len(data) > bundle.MaxLoginSearch; !f.over {
		_, _ = f.Buffer.Write(data)
	}
	return len(data), nil
}

// extractCopyFn is a seam for a disk that refuses a write.
var extractCopyFn = safepath.Copy

// extractPrivateFn is a seam for the disk of a test.
var extractPrivateFn = lockedsave.CanKeepPrivate

// extractPrivate refuses a folder that others can read, by the rule of unlock. It leaves nothing there.
func extractPrivate(out string) *envelope.Error {
	destination := out
	if _, err := os.Lstat(out); err == nil { // it is empty
		destination = filepath.Join(out, extractGuideName)
	}
	if err := extractPrivateFn(destination); err != nil {
		return lockedSaveError(err, "")
	}
	return nil
}

// cloudFolders has the names, or their beginnings, of folders that a service copies to its servers.
var cloudFolders = []struct{ start, service string }{
	{"onedrive", "OneDrive"}, {"dropbox", "Dropbox"}, {"google drive", "Google Drive"}, {"googledrive", "Google Drive"}, {"my drive", "Google Drive"},
	{"icloud", "iCloud"}, {"mobile documents", "iCloud"}, {"cloudstorage", "a cloud service"}, {"nextcloud", "Nextcloud"}, {"owncloud", "ownCloud"},
	{"pcloud", "pCloud"}, {"megasync", "MEGA"}, {"proton drive", "Proton Drive"}, {"syncthing", "Syncthing"},
}

// cloudService names the service that seems to copy folder, by its path alone.
func cloudService(folder string) string {
	if place, err := safepath.PlaceOf(filepath.Dir(folder)); err == nil { // a link can lead there
		folder = filepath.Join(place, filepath.Base(folder))
	}
	for _, name := range strings.Split(strings.ToLower(filepath.ToSlash(folder)), "/") {
		for _, cloud := range cloudFolders {
			if strings.HasPrefix(name, cloud.start) {
				return cloud.service
			}
		}
	}
	return ""
}

// extractFolder is the folder that the command writes. Without root it is a dry run.
type extractFolder struct {
	path    string
	root    *os.Root
	run     *lockedsave.Run // hears a signal
	made    bool            // by this run
	restore func()          // the rights that an existing one had
	space   *bundle.Space
	content []string // the names in it that this run made
}

func openExtractFolder(out string, run *lockedsave.Run) (*extractFolder, error) {
	folder := &extractFolder{path: out, run: run, space: bundle.KeepSpace(out)}
	err := os.Mkdir(out, 0o700)
	if folder.made = err == nil; err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(out)
	if err != nil || !info.IsDir() || safepath.IsLinkOrReparse(info) {
		return nil, errors.Join(errors.New("another file came in the place of the folder"), err)
	}
	if folder.root, err = os.OpenRoot(out); err == nil {
		if folder.restore, err = lockedsave.KeepFolder(out, folder.made); err != nil {
			_ = folder.root.Close()
		}
	}
	if err != nil {
		if folder.made {
			_ = os.Remove(out)
		}
		return nil, err
	}
	return folder, nil
}

// undo removes what this run made, and gives what could not be removed.
func (f *extractFolder) undo() (left []string) {
	if f.root == nil {
		return nil
	}
	for _, name := range f.content {
		if err := f.root.RemoveAll(name); err != nil {
			left = append(left, filepath.Join(f.path, name))
		}
	}
	_ = f.root.Close()
	if !f.made {
		f.restore()
	} else if err := os.Remove(f.path); err != nil && len(left) == 0 {
		left = append(left, f.path)
	}
	return left
}

// drop removes the folder top with what is in it, when this run made it. Another name can be the same one on a
// disk that does not tell them apart, and its folder stays.
func (f *extractFolder) drop(top string) error {
	at := slices.Index(f.content, top)
	if f.root == nil || at < 0 {
		return nil
	}
	err := f.root.RemoveAll(top)
	if err == nil {
		f.content = slices.Delete(f.content, at, at+1)
	}
	return err
}

// put copies a file to the new name to, and says whether it has an address with a login. Every file of the
// folder is made here.
func (f *extractFolder) put(to string, open func() (io.ReadCloser, error)) (login bool, err error) {
	if openable(to) != to {
		return false, fmt.Errorf("%w: a double click would start it", errExtractName)
	}
	in, err := open()
	if err != nil {
		return false, fmt.Errorf("%w: %w", errExtractRead, err)
	}
	defer in.Close()
	from, head := &fileReader{in: in, run: f.run}, &firstBytes{}
	if f.root == nil {
		if _, err := io.Copy(head, from); from.err == nil && err != nil {
			return false, err
		}
		if from.err != nil {
			return false, fmt.Errorf("%w: %w", errExtractRead, from.err)
		}
		return !head.over && bundle.HoldsLogin(head.Bytes()), nil
	}
	top, _, nested := strings.Cut(to, "/")
	if !slices.Contains(f.content, top) {
		if nested {
			if err := f.root.Mkdir(top, 0o700); err != nil {
				return false, ofName(err)
			}
		}
		f.content = append(f.content, top)
	}
	name := filepath.FromSlash(to)
	if nested {
		if err := f.root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return false, ofName(err)
		}
	}
	err = f.space.Replace(filepath.Join(f.path, name), from, func(content io.Reader) error {
		file, err := f.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if !nested {
				f.content = f.content[:len(f.content)-1] // it is not of this run
			}
			return ofName(err)
		}
		_, err = extractCopyFn(io.MultiWriter(file, head), content)
		if err = errors.Join(err, file.Close()); err != nil {
			_ = f.root.Remove(name)
		}
		return err
	})
	if from.err != nil {
		return false, fmt.Errorf("%w: %w", errExtractRead, from.err)
	}
	return err == nil && !head.over && bundle.HoldsLogin(head.Bytes()), err
}

// ofName marks the error of a name that this disk does not store: a stick can refuse more than the system.
func ofName(err error) error {
	refused := errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.EINVAL)
	if runtime.GOOS == modules.PlatformWindows {
		const invalidName, tooLong = syscall.Errno(123), syscall.Errno(206)
		refused = errors.Is(err, invalidName) || errors.Is(err, tooLong)
	}
	if refused {
		return fmt.Errorf("%w: %w", errExtractName, err)
	}
	return err
}

// writeExtract writes the files of programs and the guide, and completes result. A file that cannot be read
// or named is left out; any other error ends the run and takes back the folder. A dry run only reads.
func writeExtract(out string, programs []*extractProgram, d *extractDecision, result *ExtractSettingsResult) *envelope.Error {
	leftOut := func(p *extractProgram, file, reason string) {
		message := map[string]string{
			leftOutLink:       "This is a link and no file of its own. Endstate does not follow it.",
			leftOutUnreadable: "The save has this, but it could not be read.",
			leftOutName:       fmt.Sprintf("The disk on %s cannot store this name.", systemName(d.goos)),
			leftOutNameTaken:  "The disk does not tell this name apart from the one of another file.",
			leftOutSecret:     "It can hold a password, so Endstate does not write it as an ordinary file. It is still in the save.",
		}[reason]
		result.NotWritten = append(result.NotWritten, ExtractLeftOut{ModuleID: p.id, DisplayName: p.name, Path: file, Reason: reason, Message: message})
	}
	writes := false
	for _, p := range programs {
		if p.restored.Files+p.restored.Values > 0 {
			p.restored.ModuleID, p.restored.DisplayName, p.restored.WaitsForProgram = p.id, p.name, d.absent[modules.CurrentID(p.id)]
			result.Restorable = append(result.Restorable, p.restored)
		}
		if p.leftOut.Files+p.leftOut.Values > 0 {
			p.leftOut.ModuleID, p.leftOut.DisplayName, p.leftOut.LeftOut = p.id, p.name, true
			result.Restorable = append(result.Restorable, p.leftOut)
		}
		for _, file := range p.left {
			leftOut(p, file.name, file.why)
		}
		writes = writes || len(p.files)+len(p.values) > 0
	}
	if !writes {
		return nil
	}
	if failure := extractPrivate(out); failure != nil {
		return failure
	}
	run := lockedsave.StartRun()
	defer run.End()
	folder := &extractFolder{path: out, run: run}
	if !result.DryRun {
		var err error
		if folder, err = openExtractFolder(out, run); errors.Is(err, lockedsave.ErrNotPrivate) {
			return lockedSaveError(err, "")
		} else if err != nil {
			return extractFailed(out, err, nil)
		}
	}
	taken := newNameClaims()
	taken.take(extractGuideName)
	var chapters []guideChapter
	for _, p := range programs {
		d.nameFiles(p)
		if len(p.files) == 0 {
			continue
		}
		name := safeFolderName(p.name)
		names := []string{name}
		if p.id != "" {
			names = append(names, safeFolderName(name+" ("+p.id+")"))
		}
		program := ExtractedProgram{ModuleID: p.id, DisplayName: p.name, Folder: taken.first(names...), Login: loginUnknown, Reasons: []ExtractedReason{}}
		if d.canHoldPrivate(p.id) {
			program.Login = privatePossible
		}
		chapter := guideChapter{}
		for _, file := range p.files {
			to := program.Folder + "/" + file.to
			if !filepath.IsLocal(filepath.FromSlash(to)) || notStorableOn(d.goos, to) {
				leftOut(p, file.name, leftOutName)
				continue
			}
			login, err := folder.put(to, file.open)
			checkpoint.Reached("put", to)
			switch {
			case errors.Is(err, errExtractRead):
				leftOut(p, file.name, leftOutUnreadable)
			case errors.Is(err, errExtractName):
				leftOut(p, file.name, leftOutName)
			case errors.Is(err, fs.ErrExist):
				leftOut(p, file.name, leftOutNameTaken)
			case err != nil:
				return extractFailed(out, err, folder.undo())
			default:
				if login {
					program.Login = privateFound
				}
				program.add(file)
				chapter.add(file)
			}
		}
		if program.Files+program.Values == 0 { // each of its files is in notWritten
			if err := folder.drop(program.Folder); err != nil {
				return extractFailed(out, err, folder.undo())
			}
			continue
		}
		chapter.program = program
		chapters = append(chapters, chapter)
		result.Programs = append(result.Programs, program)
	}
	if len(chapters) == 0 {
		if left := folder.undo(); len(left) > 0 {
			return extractFailed(out, errors.New("the empty folder could not be removed"), left)
		}
		return nil
	}
	guide := d.guideText(result, chapters)
	if _, err := folder.put(extractGuideName, func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(guide)), nil }); err != nil {
		return extractFailed(out, err, folder.undo())
	}
	checkpoint.Reached("put", extractGuideName)
	if !run.Complete() {
		return extractFailed(out, lockedsave.ErrStopped, folder.undo())
	}
	if folder.root != nil {
		_ = folder.root.Close()
	}
	result.Folder, result.Guide = out, filepath.Join(out, extractGuideName)
	if service := cloudService(out); service != "" {
		result.Warnings = append(result.Warnings, CommandWarning{Code: warnCloudFolder, Path: out,
			Message: "By its path, this folder belongs to " + service + ", which can copy what is in it to other computers. Choose another folder if the settings must stay on this one."})
	}
	return nil
}

func (p *ExtractedProgram) add(file extractFile) {
	count := func(reason, message string) *ExtractedReason {
		at := slices.IndexFunc(p.Reasons, func(known ExtractedReason) bool { return known.Reason == reason && known.Message == message })
		if at < 0 {
			at, p.Reasons = len(p.Reasons), append(p.Reasons, ExtractedReason{Reason: reason, Message: message})
		}
		return &p.Reasons[at]
	}
	for _, value := range file.values {
		p.Values++
		count(value.reason, value.message).Values++
	}
	if len(file.values) == 0 {
		p.Files++
		count(file.reason, file.message).Files++
	}
}

// extractFailed is the error of a run that wrote nothing that stays, apart from left.
func extractFailed(out string, err error, left []string) *envelope.Error {
	if errors.Is(err, lockedsave.ErrStopped) && len(left) == 0 {
		return envelope.NewError(envelope.ErrSaveStopped, "This run was stopped before the settings were complete, and nothing of them is left in the folder.").
			WithDetail(map[string]string{"path": out}).WithRemediation("Start it again when you want the settings.")
	}
	message, advice := "The settings could not be written, and nothing of them is left in the folder.", "Name another folder with --out, then try again."
	if errors.Is(err, bundle.ErrNoSpace) {
		message, advice = "The disk has no room for the settings, and nothing of them is left in the folder.", "Make room, or name a folder on another disk with --out."
	}
	if len(left) > 0 {
		message = "The settings could not be written, and a part of them could not be removed: " + strings.Join(left, ", ")
		advice = "Delete this part, then name another folder with --out."
	}
	return envelope.NewError(envelope.ErrManifestWriteFailed, message).
		WithDetail(map[string]string{"path": out, "error": err.Error()}).WithRemediation(advice)
}
